package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Mahoo12138/tynel/compiler/diagnostic"
	"github.com/Mahoo12138/tynel/internal/build"
	"github.com/Mahoo12138/tynel/internal/profile"
	"github.com/Mahoo12138/tynel/internal/toolchain"
)

func TestProfileCPUAndMemoryEndToEnd(t *testing.T) {
	root := realRepoRoot(t)
	project := filepath.Join(t.TempDir(), "prof-proj")

	// CPU + 内存分配混合样例：用 monotonicMs 运行约 150ms 计算以保证 CPU pprof 捕获真实样本，
	// 同时持续构造对象/数组/字符串产生可观测堆分配。
	mainSrc := `import { monotonicMs } from "@tynel/time";

interface Box {
  label: string;
  score: number;
}

function computeHot(limitMs: number): number {
  const start = monotonicMs();
  let acc = 0;
  let i = 1;
  while (monotonicMs() - start < limitMs) {
    acc = acc + (i * 1.25) / (i + 1);
    i = i + 1;
    if (i > 100000) {
      i = 1;
    }
  }
  return acc;
}

function allocHot(rounds: number): number {
  let total = 0;
  let i = 0;
  while (i < rounds) {
    const b: Box = { label: "item-" + "中文😀", score: i };
    const arr: number[] = [b.score, b.label.length];
    total = total + arr[1];
    i = i + 1;
  }
  return total;
}

const c = computeHot(150);
const a = allocHot(3000);
console.log(c > 0 && a > 0);
`
	writeSource(t, filepath.Join(project, "src", "main.ts"), mainSrc)
	writeSource(t, filepath.Join(project, "tynel.json"), `{
  "schemaVersion": 1,
  "name": "prof-proj",
  "version": "0.1.0",
  "entry": "src/main.ts"
}
`)

	runApp := func(args ...string) (string, string, error) {
		var stdout, stderr bytes.Buffer
		a := &app{stdout: &stdout, stderr: &stderr, diag: &stderr, runner: toolchain.Exec{}, root: root, hasRoot: true}
		err := a.dispatch(args[0], args[1:])
		return stdout.String(), stderr.String(), err
	}

	// 1. CPU profile：tynel run --profile=cpu --profile-out ...
	cpuPprof := filepath.Join(project, "out", "cpu.pprof")
	runOut, runErr, err := runApp("run", "--root", project, "--profile=cpu", "--profile-out", cpuPprof)
	if err != nil {
		t.Fatalf("run --profile=cpu 失败：%v\nstderr=%s", err, runErr)
	}
	if strings.TrimSpace(runOut) != "true" {
		t.Fatalf("run --profile=cpu 程序输出为 %q，期望 true", runOut)
	}

	profJSON, profErr, err := runApp("profile", cpuPprof, "--top", "15", "--json")
	if err != nil {
		t.Fatalf("tynel profile cpu.pprof 失败：%v\n%s", err, profErr)
	}
	var cpuRep profile.Report
	if err := json.Unmarshal([]byte(profJSON), &cpuRep); err != nil {
		t.Fatalf("CPU profile JSON 解析失败：%v", err)
	}
	if cpuRep.TotalValue <= 0 || cpuRep.SampleCount == 0 {
		t.Fatalf("CPU profile 应采集非空样本：%+v", cpuRep)
	}
	foundCompute := false
	for _, fn := range cpuRep.Functions {
		if fn.TynelName == "computeHot" {
			foundCompute = true
			break
		}
	}
	if !foundCompute {
		t.Errorf("CPU profile 热点函数未包含 computeHot：%+v", cpuRep.Functions)
	}
	foundCPULine := false
	for _, ln := range cpuRep.Lines {
		if strings.HasSuffix(ln.File, "main.ts") && ln.Line > 0 {
			foundCPULine = true
			break
		}
	}
	if !foundCPULine {
		t.Errorf("CPU profile 行热点未映射回 main.ts：%+v", cpuRep.Lines)
	}

	// 2. Mem profile + build --profile=mem：验证默认产物与 mem 产物身份不同且不含 pprof 符号。
	memBin := filepath.Join(project, "out", "app-mem")
	defBin := filepath.Join(project, "out", "app-default")
	if _, stderr, err := runApp("build", "--root", project, "--profile=mem", "-o", memBin); err != nil {
		t.Fatalf("build --profile=mem 失败：%v\n%s", err, stderr)
	}
	if _, stderr, err := runApp("build", "--root", project, "-o", defBin); err != nil {
		t.Fatalf("默认 build 失败：%v\n%s", err, stderr)
	}
	memPprof := filepath.Join(project, "out", "mem.pprof")
	// 通过子进程注入 TYNEL_PROFILE_OUT 执行 build --profile=mem 生成的二进制。
	outCode, err := (execProgram{}).RunWithEnv(memBin, nil, []string{"TYNEL_PROFILE_OUT=" + memPprof}, &bytes.Buffer{}, &bytes.Buffer{})
	if err != nil || outCode != 0 {
		t.Fatalf("运行 --profile=mem 产物失败：code=%d err=%v", outCode, err)
	}

	memJSON, _, err := runApp("profile", memPprof, "--binary", memBin, "--sample", "alloc_space", "--json")
	if err != nil {
		t.Fatalf("tynel profile mem.pprof 失败：%v", err)
	}
	var memRep profile.Report
	if err := json.Unmarshal([]byte(memJSON), &memRep); err != nil {
		t.Fatal(err)
	}
	if memRep.SampleType != "alloc_space" || memRep.TotalValue <= 0 {
		t.Fatalf("Mem profile 应包含正数 alloc_space 样本：%+v", memRep)
	}
	foundAlloc := false
	for _, fn := range memRep.Functions {
		if fn.TynelName == "allocHot" {
			foundAlloc = true
			break
		}
	}
	if !foundAlloc {
		t.Errorf("Mem profile 热点函数未包含 allocHot：%+v", memRep.Functions)
	}

	// 确认默认产物不含 runtime/pprof 符号，而 --profile=mem 产物含采样符号且 BuildRecord 隔离。
	insDef, _, err := runApp("debug", "inspect", defBin, "--json")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(insDef, `"hasPprofSymbols": true`) {
		t.Errorf("默认构建产物不应包含 runtime/pprof 符号：%s", insDef)
	}
	insMem, _, err := runApp("debug", "inspect", memBin, "--json")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(insMem, `"hasPprofSymbols": true`) || !strings.Contains(insMem, `"profileMode": "mem"`) {
		t.Errorf("--profile=mem 产物应标明 hasPprofSymbols 与 profileMode=mem：%s", insMem)
	}

	var defRec, memRec build.Record
	rawDef, _ := os.ReadFile(build.RecordPath(defBin))
	rawMem, _ := os.ReadFile(build.RecordPath(memBin))
	_ = json.Unmarshal(rawDef, &defRec)
	_ = json.Unmarshal(rawMem, &memRec)
	if defRec.Identity.Hash == memRec.Identity.Hash || memRec.Identity.Config.Profile != "mem" {
		t.Errorf("--profile=mem 构建身份应独立于默认构建：def=%+v mem=%+v", defRec.Identity.Config, memRec.Identity.Config)
	}

	// 3. 人类可读文本模式与负向检查（损坏 .pprof / 未知样本 / 缺失文件）。
	humanTxt, _, err := runApp("profile", cpuPprof, "--user-only", "--lines")
	if err != nil || !strings.Contains(humanTxt, "源码行热点") || !strings.Contains(humanTxt, "main.ts") {
		t.Fatalf("人类可读 --lines 报告异常：err=%v\n%s", err, humanTxt)
	}

	badPprof := filepath.Join(project, "out", "corrupt.pprof")
	writeSource(t, badPprof, "not a pprof archive")
	_, _, err = runApp("profile", badPprof)
	var dErr *diagnostic.Diagnostic
	if !errors.As(err, &dErr) || dErr.Code != "profile.invalid" || diagnostic.ExitCode(err) != diagnostic.ExitSource {
		t.Fatalf("损坏 pprof 应报 profile.invalid，实际：%v", err)
	}
	_, _, err = runApp("profile", cpuPprof, "--sample", "unknown_metric")
	if !errors.As(err, &dErr) || dErr.Code != "profile.unknown-sample" || diagnostic.ExitCode(err) != diagnostic.ExitSource {
		t.Fatalf("未知样本应报 profile.unknown-sample，实际：%v", err)
	}
	_, _, err = runApp("profile", filepath.Join(project, "out", "missing.pprof"))
	if !errors.As(err, &dErr) || dErr.Code != "profile.file-unreadable" || diagnostic.ExitCode(err) != diagnostic.ExitEnvironment {
		t.Fatalf("缺失 pprof 应报 profile.file-unreadable，实际：%v", err)
	}
}
