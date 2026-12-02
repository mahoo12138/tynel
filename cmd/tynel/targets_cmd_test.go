package main

import (
	"bytes"
	"debug/elf"
	"debug/macho"
	"debug/pe"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Mahoo12138/tynel/compiler/diagnostic"
	"github.com/Mahoo12138/tynel/compiler/nir"
	"github.com/Mahoo12138/tynel/internal/build"
	"github.com/Mahoo12138/tynel/internal/debuginfo"
	"github.com/Mahoo12138/tynel/internal/lsp"
	"github.com/Mahoo12138/tynel/internal/profile"
	"github.com/Mahoo12138/tynel/internal/toolchain"
)

func TestDumpTargetsCLI(t *testing.T) {
	_ = realRepoRoot(t)

	var out1, err1 bytes.Buffer
	if code := run([]string{"dump", "targets"}, &out1, &err1); code != diagnostic.ExitOK {
		t.Fatalf("dump targets 退出 %d，期望 0；stderr=%s", code, err1.String())
	}
	if err1.Len() != 0 {
		t.Fatalf("dump targets 不应写 stderr：%q", err1.String())
	}
	var out2, err2 bytes.Buffer
	if code := run([]string{"dump", "targets"}, &out2, &err2); code != diagnostic.ExitOK {
		t.Fatalf("二次 dump targets 退出 %d；stderr=%s", code, err2.String())
	}
	if !bytes.Equal(out1.Bytes(), out2.Bytes()) {
		t.Fatal("tynel dump targets 输出非确定性")
	}

	var snap toolchain.TargetsSnapshot
	if err := json.Unmarshal(out1.Bytes(), &snap); err != nil {
		t.Fatalf("dump targets 输出不是合法 JSON：%v\n%s", err, out1.String())
	}
	if snap.Host != "darwin/arm64" || snap.Primary != "darwin/arm64" || len(snap.Targets) != 4 || len(snap.Deferred) != 0 {
		t.Fatalf("目标矩阵顶层字段异常：%+v", snap)
	}
	runnableCount := 0
	for _, tgt := range snap.Targets {
		if tgt.HostRunnable {
			runnableCount++
			if tgt.Name != "darwin/arm64" || tgt.Tier != 1 {
				t.Fatalf("只有 Tier 1 darwin/arm64 允许 hostRunnable=true，实际：%+v", tgt)
			}
		} else if tgt.Tier != 2 || tgt.Status != "cross-compile-verified" {
			t.Fatalf("非宿主运行目标必须标记为 Tier 2 cross-compile-verified：%+v", tgt)
		}
	}
	if runnableCount != 1 {
		t.Fatalf("hostRunnable 目标数量应为 1，实际 %d", runnableCount)
	}

	var badOut, badErr bytes.Buffer
	if code := run([]string{"dump", "targets", "extra.ts"}, &badOut, &badErr); code != diagnostic.ExitUsage {
		t.Fatalf("dump targets 多余参数应退出 2，实际 %d；stderr=%s", code, badErr.String())
	}
	a := &app{stdout: &bytes.Buffer{}, stderr: &bytes.Buffer{}, runner: fakeRunner{}}
	if err := a.dump([]string{"targets"}); diagnostic.ExitCode(err) != diagnostic.ExitEnvironment {
		t.Fatalf("非项目目录执行 dump targets 应退出 4，实际 %d（%v）", diagnostic.ExitCode(err), err)
	}
}

func TestRuntimeAllPackagesCrossCompile(t *testing.T) {
	root := realRepoRoot(t)
	goBin, err := toolchain.ResolveGoBin(root)
	if err != nil {
		t.Fatalf("定位隔离 Go 失败：%v", err)
	}

	listCmd := exec.Command(goBin, "list", "./runtime/...")
	listCmd.Dir = root
	listOut, err := listCmd.Output()
	if err != nil {
		t.Fatalf("go list ./runtime/... 失败：%v", err)
	}
	pkgs := strings.Fields(strings.TrimSpace(string(listOut)))
	if len(pkgs) < 11 {
		t.Fatalf("runtime/... 包数为 %d，期望至少 11 个：%v", len(pkgs), pkgs)
	}

	for _, tc := range []struct {
		goos   string
		goarch string
	}{
		{"darwin", "arm64"},
		{"linux", "arm64"},
		{"linux", "amd64"},
		{"windows", "amd64"},
	} {
		t.Run(tc.goos+"/"+tc.goarch, func(t *testing.T) {
			cmd := exec.Command(goBin, "build", "./runtime/...")
			cmd.Dir = root
			cmd.Env = controlledCrossEnv(os.Environ(), root, tc.goos, tc.goarch)
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("交叉编译 ./runtime/...（%s/%s）失败：%v\n%s", tc.goos, tc.goarch, err, string(out))
			}
		})
	}
}

func controlledCrossEnv(base []string, root, goos, goarch string) []string {
	env := make([]string, 0, len(base)+5)
	for _, kv := range base {
		k, _, _ := strings.Cut(kv, "=")
		if strings.HasPrefix(k, "GO") || strings.HasPrefix(k, "CGO") || k == "CC" || k == "CXX" || k == "GCFLAGS" {
			continue
		}
		env = append(env, kv)
	}
	return append(env,
		"GOOS="+goos,
		"GOARCH="+goarch,
		"CGO_ENABLED=0",
		"GOFLAGS=",
		"GOTOOLCHAIN=local",
		"GOCACHE="+filepath.Join(root, ".work", "cache", "test-go-build"),
	)
}

func TestCrossTargetBuildMatrixAndBinaryVerification(t *testing.T) {
	root := realRepoRoot(t)
	project := filepath.Join(t.TempDir(), "cross-proj")

	src := `import { sqrt, PI } from "@tynel/math";
import { slice, trim } from "@tynel/text";
import { listNew, listPush, listLen } from "@tynel/collections";
import type { List } from "@tynel/collections";
import { basename, join } from "@tynel/path";
import { exists } from "@tynel/fs";
import { formatUtcIso } from "@tynel/time";
import { writeStdoutLine } from "@tynel/io";

export function buildSummary(): string {
  const nums: List<number> = listNew<number>();
  listPush(nums, sqrt(144));
  listPush(nums, listLen(nums));
  const title = trim("  cross-target  ");
  const joined = join("/tynel/out", basename("/a/b/report.txt"));
  const ts = formatUtcIso(0);
  const dotExists = exists(".");
  let tag = "false";
  if (listLen(nums) === 2) {
    tag = "true";
  }
  if (PI > 3 && slice(title, 0, 5) === "cross" && ts.ok && dotExists.ok) {
    return joined + ":" + ts.value + ":" + tag;
  }
  return "fail";
}

writeStdoutLine(buildSummary());
`
	writeSource(t, filepath.Join(project, "src", "main.ts"), src)
	writeSource(t, filepath.Join(project, "tynel.json"), `{
  "schemaVersion": 1,
  "name": "cross-proj",
  "version": "0.1.0",
  "entry": "src/main.ts"
}
`)

	type targetExpect struct {
		target string
		ext    string
		format string
		arch   string
		goos   string
		goarch string
	}
	targets := []targetExpect{
		{"darwin/arm64", "", "macho", "arm64", "darwin", "arm64"},
		{"linux/arm64", "", "elf", "arm64", "linux", "arm64"},
		{"linux/amd64", "", "elf", "amd64", "linux", "amd64"},
		{"windows/amd64", ".exe", "pe", "amd64", "windows", "amd64"},
	}

	outDir := filepath.Join(project, "out")
	seenIdentityHash := make(map[string]string)
	seenArtifactHash := make(map[string]string)
	seenBuildTag := make(map[string]string)

	runCLI := func(args ...string) (string, string, int) {
		var stdout, stderr bytes.Buffer
		code := run(args, &stdout, &stderr)
		return stdout.String(), stderr.String(), code
	}

	for _, tc := range targets {
		binPath := filepath.Join(outDir, "app-"+strings.ReplaceAll(tc.target, "/", "-")+tc.ext)
		stdout, stderr, code := runCLI("build", "--root", project, "--target", tc.target, "-o", binPath)
		if code != diagnostic.ExitOK {
			t.Fatalf("build --target=%s 退出 %d：stdout=%s stderr=%s", tc.target, code, stdout, stderr)
		}
		if !strings.Contains(stdout, tc.target) {
			t.Errorf("build 输出应标注目标 %s：\n%s", tc.target, stdout)
		}

		// 1. 校验 build.json 与构建身份隔离。
		rawRec, err := os.ReadFile(build.RecordPath(binPath))
		if err != nil {
			t.Fatalf("读取 %s 构建记录失败：%v", tc.target, err)
		}
		var rec build.Record
		if err := json.Unmarshal(rawRec, &rec); err != nil {
			t.Fatalf("解析 %s 构建记录失败：%v", tc.target, err)
		}
		if rec.Toolchain.Target != tc.target || rec.Identity.Config.Target != tc.target || rec.Identity.Config.CGOEnabled != "0" {
			t.Fatalf("%s 构建记录配置不符：toolchain.target=%q config=%+v", tc.target, rec.Toolchain.Target, rec.Identity.Config)
		}
		if prev, dup := seenIdentityHash[rec.Identity.Hash]; dup {
			t.Fatalf("%s 与 %s 的 Identity.Hash 冲突：%s", tc.target, prev, rec.Identity.Hash)
		}
		seenIdentityHash[rec.Identity.Hash] = tc.target
		if prev, dup := seenArtifactHash[rec.Identity.ArtifactSHA256]; dup {
			t.Fatalf("%s 与 %s 的 ArtifactSHA256 冲突：%s", tc.target, prev, rec.Identity.ArtifactSHA256)
		}
		seenArtifactHash[rec.Identity.ArtifactSHA256] = tc.target
		if prev, dup := seenBuildTag[rec.Tools.BuildTag]; dup {
			t.Fatalf("%s 与 %s 的 BuildTag 冲突：%s", tc.target, prev, rec.Tools.BuildTag)
		}
		seenBuildTag[rec.Tools.BuildTag] = tc.target

		// 2. 使用 internal/debuginfo 与 Go stdlib 核对可执行格式、架构、CGO_ENABLED=0、零 pprof 与 DWARF。
		opened, err := debuginfo.OpenBinary(binPath)
		if err != nil {
			t.Fatalf("OpenBinary(%s) 失败：%v", tc.target, err)
		}
		if opened.Format != tc.format || opened.Arch != tc.arch || opened.GOOS != tc.goos || opened.GOARCH != tc.goarch {
			t.Fatalf("%s 二进制元信息不符：format=%q arch=%q goos=%q goarch=%q",
				tc.target, opened.Format, opened.Arch, opened.GOOS, opened.GOARCH)
		}
		if opened.CGOEnabled != "0" || opened.HasPprofSymbols {
			t.Fatalf("%s 应为 CGO_ENABLED=0 且不含 pprof 符号：cgo=%q hasPprof=%v",
				tc.target, opened.CGOEnabled, opened.HasPprofSymbols)
		}
		if !opened.HasDWARF {
			t.Fatalf("%s 产物缺少 DWARF 调试段", tc.target)
		}
		rep, err := debuginfo.Inspect(binPath, debuginfo.InspectOptions{})
		if err != nil {
			t.Fatalf("debuginfo.Inspect(%s) 失败：%v", tc.target, err)
		}
		foundMainTS := false
		for _, f := range rep.TSSourceFiles {
			if strings.HasSuffix(f, "src/main.ts") {
				foundMainTS = true
				break
			}
		}
		if !foundMainTS {
			t.Fatalf("%s DWARF 应包含 src/main.ts，实际 %v", tc.target, rep.TSSourceFiles)
		}

		switch tc.target {
		case "darwin/arm64":
			mf, err := macho.Open(binPath)
			if err != nil {
				t.Fatalf("macho.Open 失败：%v", err)
			}
			if mf.Cpu != macho.CpuArm64 {
				t.Fatalf("Mach-O CPU 为 %v，期望 CpuArm64", mf.Cpu)
			}
			libs, _ := mf.ImportedLibraries()
			for _, lib := range libs {
				switch lib {
				case "/usr/lib/libSystem.B.dylib",
					"/usr/lib/libresolv.9.dylib",
					"/System/Library/Frameworks/CoreFoundation.framework/Versions/A/CoreFoundation",
					"/System/Library/Frameworks/Security.framework/Versions/A/Security":
				default:
					t.Errorf("Mach-O 发现白名单外动态库 %q", lib)
				}
			}
			_ = mf.Close()

			// 仅 Tier 1 darwin/arm64 在本机实机运行并核对 stdout。
			got := runBuilt(t, binPath)
			want := "/tynel/out/report.txt:1970-01-01T00:00:00.000Z:true\n"
			if got != want {
				t.Fatalf("darwin/arm64 运行输出为 %q，期望 %q", got, want)
			}
		case "linux/arm64":
			ef, err := elf.Open(binPath)
			if err != nil {
				t.Fatalf("elf.Open(%s) 失败：%v", tc.target, err)
			}
			if ef.Class != elf.ELFCLASS64 || ef.Machine != elf.EM_AARCH64 {
				t.Fatalf("linux/arm64 ELF 头异常：class=%v machine=%v", ef.Class, ef.Machine)
			}
			if libs, err := ef.ImportedLibraries(); err != nil || len(libs) != 0 {
				t.Fatalf("linux/arm64 应零动态库依赖，实际 %v（err=%v）", libs, err)
			}
			_ = ef.Close()
		case "linux/amd64":
			ef, err := elf.Open(binPath)
			if err != nil {
				t.Fatalf("elf.Open(%s) 失败：%v", tc.target, err)
			}
			if ef.Class != elf.ELFCLASS64 || ef.Machine != elf.EM_X86_64 {
				t.Fatalf("linux/amd64 ELF 头异常：class=%v machine=%v", ef.Class, ef.Machine)
			}
			if libs, err := ef.ImportedLibraries(); err != nil || len(libs) != 0 {
				t.Fatalf("linux/amd64 应零动态库依赖，实际 %v（err=%v）", libs, err)
			}
			_ = ef.Close()
		case "windows/amd64":
			pf, err := pe.Open(binPath)
			if err != nil {
				t.Fatalf("pe.Open(%s) 失败：%v", tc.target, err)
			}
			if pf.Machine != pe.IMAGE_FILE_MACHINE_AMD64 {
				t.Fatalf("windows/amd64 PE Machine=%#x，期望 %#x", pf.Machine, pe.IMAGE_FILE_MACHINE_AMD64)
			}
			opt64, ok := pf.OptionalHeader.(*pe.OptionalHeader64)
			if !ok || opt64.Magic != 0x20b {
				t.Fatalf("windows/amd64 应为 PE32+（Magic 0x20b），实际 %T", pf.OptionalHeader)
			}
			_ = pf.Close()
		}
	}

	// 3. 验证 build-ir 也支持 --target 交叉编译。
	nirOut, _, code := runCLI("dump", "nir", "--root", project, "src/main.ts")
	if code != diagnostic.ExitOK {
		t.Fatalf("dump nir 失败（退出 %d）", code)
	}
	nirFile := filepath.Join(outDir, "main.nir.json")
	if err := os.WriteFile(nirFile, []byte(nirOut), 0o644); err != nil {
		t.Fatal(err)
	}
	var decoded nir.Module
	if err := json.Unmarshal([]byte(nirOut), &decoded); err != nil {
		t.Fatalf("NIR 输出不合法：%v", err)
	}
	irLinux := filepath.Join(outDir, "ir-linux-amd64")
	if _, irErr, irCode := runCLI("build-ir", nirFile, "--target=linux/amd64", "-o", irLinux); irCode != diagnostic.ExitOK {
		t.Fatalf("build-ir --target=linux/amd64 失败（退出 %d）：%s", irCode, irErr)
	}
	openedIR, err := debuginfo.OpenBinary(irLinux)
	if err != nil || openedIR.Format != "elf" || openedIR.Arch != "amd64" || openedIR.CGOEnabled != "0" {
		t.Fatalf("build-ir 交叉产物校验失败：opened=%+v err=%v", openedIR, err)
	}

	// 4. 负向验证：Tier 2 目标禁止 tynel run；未登记目标禁止一切构建与运行。
	for _, tier2 := range []string{"linux/arm64", "linux/amd64", "windows/amd64"} {
		_, runErr, runCode := runCLI("run", "--root", project, "--target", tier2)
		if runCode != diagnostic.ExitCapability || !strings.Contains(runErr, "target.not-host-runnable") {
			t.Fatalf("run --target=%s 应以 target.not-host-runnable 退出 3，实际 %d：\n%s", tier2, runCode, runErr)
		}
	}
	_, badErr, badCode := runCLI("build", "--root", project, "--target=freebsd/amd64", "-o", filepath.Join(outDir, "bad"))
	if badCode != diagnostic.ExitCapability || !strings.Contains(badErr, "target.unsupported") {
		t.Fatalf("build --target=freebsd/amd64 应以 target.unsupported 退出 3，实际 %d：\n%s", badCode, badErr)
	}
	_ = root
}

func TestStage6NewUserEndToEndWorkflow(t *testing.T) {
	root := realRepoRoot(t)
	work := t.TempDir()
	libDir := filepath.Join(work, "calc-pkg")
	appDir := filepath.Join(work, "user-app")

	// 1. 构建本地包 + tynel init 用户项目。
	writeSource(t, filepath.Join(libDir, "tynel.json"), `{
  "schemaVersion": 1,
  "name": "@demo/calc",
  "version": "1.0.0",
  "exports": {
    ".": "src/index.ts"
  }
}
`)
	writeSource(t, filepath.Join(libDir, "src", "index.ts"), `/** 计算两个非负整数的加权和 */
export function weightedSum(a: number, b: number): number {
  return a * 2 + b;
}
`)

	var out, errBuf bytes.Buffer
	if code := run([]string{"init", appDir, "--name", "user-app"}, &out, &errBuf); code != diagnostic.ExitOK {
		t.Fatalf("tynel init 失败（退出 %d）：%s", code, errBuf.String())
	}

	// 更新 tynel.json 声明本地依赖，并生成未格式化源码（含约 150ms CPU 工作循环便于 profile 采样）。
	writeSource(t, filepath.Join(appDir, "tynel.json"), `{
  "schemaVersion": 1,
  "name": "user-app",
  "version": "0.1.0",
  "entry": "src/main.ts",
  "dependencies": {
    "@demo/calc": {
      "version": "^1.0.0",
      "path": "../calc-pkg"
    }
  }
}
`)
	// 刻意保留多余缩进与空格以触发 fmt --check。
	unformattedMain := `/** @module 用户示例主模块 */
import { weightedSum } from "@demo/calc";
import { monotonicMs } from "@tynel/time";

/** 执行计算与热点采样 */
export function computeAnswer(a: number, b: number): number {
    const start=monotonicMs();
    let acc=weightedSum(a,b);
    let i=0;
    while (monotonicMs()-start<140) {
      acc=acc+(i*0.0001);
      i=i+1;
    }
    return weightedSum(a, b) + (acc > 0 ? 0 : 1);
}

console.log(computeAnswer(15, 12));
`
	mainPath := filepath.Join(appDir, "src", "main.ts")
	writeSource(t, mainPath, unformattedMain)
	writeSource(t, filepath.Join(appDir, "tests", "app.test.ts"), `import { assertEqualNumber } from "@tynel/test";
import { computeAnswer } from "../src/main.ts";

export function testComputeAnswer(): void {
  assertEqualNumber(computeAnswer(15, 12), 42);
}
`)

	// 2. tynel pkg lock / verify / list。
	for _, sub := range [][]string{
		{"pkg", "lock", "--root", appDir},
		{"pkg", "verify", "--root", appDir},
		{"pkg", "list", "--root", appDir, "--json"},
	} {
		out.Reset()
		errBuf.Reset()
		if code := run(sub, &out, &errBuf); code != diagnostic.ExitOK {
			t.Fatalf("tynel %v 失败（退出 %d）：%s", sub, code, errBuf.String())
		}
	}

	// 3. tynel fmt --check（未规范退出 1）-> fmt -> fmt --check（通过）。
	out.Reset()
	errBuf.Reset()
	if code := run([]string{"fmt", "--check", appDir}, &out, &errBuf); code != diagnostic.ExitSource {
		t.Fatalf("未格式化代码 fmt --check 应退出 1，实际 %d", code)
	}
	out.Reset()
	errBuf.Reset()
	if code := run([]string{"fmt", appDir}, &out, &errBuf); code != diagnostic.ExitOK {
		t.Fatalf("tynel fmt 失败（退出 %d）：%s", code, errBuf.String())
	}
	out.Reset()
	errBuf.Reset()
	if code := run([]string{"fmt", "--check", appDir}, &out, &errBuf); code != diagnostic.ExitOK {
		t.Fatalf("格式化后 fmt --check 应退出 0，实际 %d：%s", code, errBuf.String())
	}

	// 4. tynel check。
	out.Reset()
	errBuf.Reset()
	if code := run([]string{"check", "--root", appDir}, &out, &errBuf); code != diagnostic.ExitOK {
		t.Fatalf("tynel check 失败（退出 %d）：%s", code, errBuf.String())
	}

	// 5. tynel test --json。
	out.Reset()
	errBuf.Reset()
	if code := run([]string{"test", "--root", appDir, "--json"}, &out, &errBuf); code != diagnostic.ExitOK {
		t.Fatalf("tynel test 失败（退出 %d）：stdout=%s stderr=%s", code, out.String(), errBuf.String())
	}
	if !strings.Contains(out.String(), `"passed": 1`) {
		t.Fatalf("tynel test JSON 结果应含 1 条通过用例：\n%s", out.String())
	}

	// 6. tynel doc（项目文档 + 标准库文档）。
	out.Reset()
	errBuf.Reset()
	if code := run([]string{"doc", "--root", appDir}, &out, &errBuf); code != diagnostic.ExitOK {
		t.Fatalf("tynel doc 项目失败（退出 %d）：%s", code, errBuf.String())
	}
	if !strings.Contains(out.String(), "computeAnswer") || !strings.Contains(out.String(), "用户示例主模块") {
		t.Fatalf("tynel doc 项目输出缺少符号或模块摘要：\n%s", out.String())
	}

	// 7. tynel lsp 端到端交互。
	h := startLSPHarness(t, appDir)
	_, initResp := h.requestRaw("initialize", map[string]any{"rootUri": lsp.FilePathToURI(appDir)})
	if initResp.Error != nil {
		t.Fatalf("LSP initialize 失败：%+v", initResp.Error)
	}
	h.notify("initialized", map[string]any{})
	formattedBytes, err := os.ReadFile(mainPath)
	if err != nil {
		t.Fatal(err)
	}
	mainURI := lsp.FilePathToURI(mainPath)
	h.notify("textDocument/didOpen", map[string]any{
		"textDocument": map[string]any{
			"uri": mainURI, "languageId": "typescript", "version": 1, "text": string(formattedBytes),
		},
	})
	diagParams := h.waitPublishDiagnostics()
	if len(diagParams.Diagnostics) != 0 {
		t.Fatalf("规范格式化后的源码不应产生 LSP 诊断，实际：%+v", diagParams.Diagnostics)
	}
	lines := strings.Split(string(formattedBytes), "\n")
	callLine, callCol := -1, -1
	for idx, line := range lines {
		if c := strings.Index(line, "weightedSum("); c >= 0 {
			callLine = idx
			callCol = c + 2
			break
		}
	}
	if callLine < 0 {
		t.Fatal("未找到 weightedSum 调用位置")
	}
	_, hoverResp := h.requestRaw("textDocument/hover", map[string]any{
		"textDocument": map[string]any{"uri": mainURI},
		"position":     map[string]any{"line": callLine, "character": callCol},
	})
	if hoverResp.Error != nil || len(hoverResp.Result) == 0 || string(hoverResp.Result) == "null" {
		t.Fatalf("LSP hover 返回异常：resp=%+v", hoverResp)
	}
	_, defResp := h.requestRaw("textDocument/definition", map[string]any{
		"textDocument": map[string]any{"uri": mainURI},
		"position":     map[string]any{"line": callLine, "character": callCol},
	})
	if defResp.Error != nil || !strings.Contains(string(defResp.Result), "calc-pkg/src/index.ts") {
		t.Fatalf("LSP definition 应跨包跳转到 calc-pkg/src/index.ts，实际：%s (err=%+v)", string(defResp.Result), defResp.Error)
	}
	_, fmtResp := h.requestRaw("textDocument/formatting", map[string]any{
		"textDocument": map[string]any{"uri": mainURI},
		"options":      map[string]any{"tabSize": 2, "insertSpaces": true},
	})
	if fmtResp.Error != nil {
		t.Fatalf("LSP formatting 失败：%+v", fmtResp.Error)
	}
	_, shutResp := h.requestRaw("shutdown", nil)
	if shutResp.Error != nil {
		t.Fatalf("LSP shutdown 失败：%+v", shutResp.Error)
	}
	h.notify("exit", nil)
	if serveErr := <-h.done; serveErr != nil {
		t.Fatalf("LSP exit 异常：%v", serveErr)
	}

	// 8. --debug 构建 + debug inspect / lines。
	dbgBin := filepath.Join(work, "out", "user-app-debug")
	out.Reset()
	errBuf.Reset()
	if code := run([]string{"build", "--root", appDir, "--debug", "-o", dbgBin}, &out, &errBuf); code != diagnostic.ExitOK {
		t.Fatalf("build --debug 失败（退出 %d）：%s", code, errBuf.String())
	}
	if got := runBuilt(t, dbgBin); got != "42\n" {
		t.Fatalf("user-app-debug 运行输出为 %q，期望 42", got)
	}
	out.Reset()
	errBuf.Reset()
	if code := run([]string{"debug", "inspect", dbgBin, "--require-debug", "--json"}, &out, &errBuf); code != diagnostic.ExitOK {
		t.Fatalf("debug inspect 失败（退出 %d）：%s", code, errBuf.String())
	}
	out.Reset()
	errBuf.Reset()
	if code := run([]string{"debug", "lines", dbgBin, "--json"}, &out, &errBuf); code != diagnostic.ExitOK {
		t.Fatalf("debug lines 失败（退出 %d）：%s", code, errBuf.String())
	}

	// 9. run --profile=cpu + profile --json。
	cpuPprof := filepath.Join(work, "out", "user-cpu.pprof")
	out.Reset()
	errBuf.Reset()
	if code := run([]string{"run", "--root", appDir, "--profile=cpu", "--profile-out", cpuPprof}, &out, &errBuf); code != diagnostic.ExitOK {
		t.Fatalf("run --profile=cpu 失败（退出 %d）：%s", code, errBuf.String())
	}
	out.Reset()
	errBuf.Reset()
	if code := run([]string{"profile", cpuPprof, "--json"}, &out, &errBuf); code != diagnostic.ExitOK {
		t.Fatalf("tynel profile 失败（退出 %d）：%s", code, errBuf.String())
	}
	var profRep profile.Report
	if err := json.Unmarshal(out.Bytes(), &profRep); err != nil {
		t.Fatalf("profile JSON 不可解析：%v\n%s", err, out.String())
	}
	if profRep.TotalValue == 0 || len(profRep.Functions) == 0 {
		t.Fatalf("profile 应采集到非空样本：%+v", profRep)
	}

	// 10. 交叉构建 linux/amd64 与 windows/amd64，以及拒绝 run --target=linux/amd64。
	out.Reset()
	errBuf.Reset()
	if code := run([]string{"build", "--root", appDir, "--target=linux/amd64", "-o", filepath.Join(work, "out", "user-linux")}, &out, &errBuf); code != diagnostic.ExitOK {
		t.Fatalf("build --target=linux/amd64 失败（退出 %d）：%s", code, errBuf.String())
	}
	out.Reset()
	errBuf.Reset()
	if code := run([]string{"build", "--root", appDir, "--target=windows/amd64", "-o", filepath.Join(work, "out", "user-win.exe")}, &out, &errBuf); code != diagnostic.ExitOK {
		t.Fatalf("build --target=windows/amd64 失败（退出 %d）：%s", code, errBuf.String())
	}
	out.Reset()
	errBuf.Reset()
	if code := run([]string{"run", "--root", appDir, "--target=linux/amd64"}, &out, &errBuf); code != diagnostic.ExitCapability || !strings.Contains(errBuf.String(), "target.not-host-runnable") {
		t.Fatalf("run --target=linux/amd64 应报 target.not-host-runnable 退出 3，实际 %d：%s", code, errBuf.String())
	}
	_ = root
}
