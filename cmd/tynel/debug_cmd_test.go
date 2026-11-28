package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Mahoo12138/tynel/compiler/diagnostic"
	"github.com/Mahoo12138/tynel/internal/build"
	"github.com/Mahoo12138/tynel/internal/debuginfo"
	"github.com/Mahoo12138/tynel/internal/toolchain"
)

func TestDebugBuildInspectLinesStackAndDAPEndToEnd(t *testing.T) {
	root := realRepoRoot(t)
	project := filepath.Join(t.TempDir(), "dbg-proj")
	mathSrc := "export function computeSum(a: number, b: number): number {\n" +
		"  const doubled = a * 2;\n" +
		"  return doubled + b;\n" +
		"}\n"
	mainSrc := "import { computeSum } from \"./math.ts\";\n\n" +
		"const out = computeSum(12, 18);\n" +
		"console.log(out);\n"
	mathPath := filepath.Join(project, "src", "math.ts")
	mainPath := filepath.Join(project, "src", "main.ts")
	writeSource(t, mathPath, mathSrc)
	writeSource(t, mainPath, mainSrc)
	writeSource(t, filepath.Join(project, "tynel.json"), `{
  "schemaVersion": 1,
  "name": "dbg-proj",
  "version": "0.1.0",
  "entry": "src/main.ts"
}
`)

	outDir := filepath.Join(project, "out")
	defBin := filepath.Join(outDir, "app-default")
	dbgBin := filepath.Join(outDir, "app-debug")

	runApp := func(args ...string) (string, string, error) {
		var stdout, stderr bytes.Buffer
		a := &app{stdout: &stdout, stderr: &stderr, diag: &stderr, runner: toolchain.Exec{}, root: root, hasRoot: true}
		err := a.dispatch(args[0], args[1:])
		return stdout.String(), stderr.String(), err
	}

	// 1. 构建默认产物与 --debug 产物，核对构建身份与二进制哈希严格隔离。
	if _, stderr, err := runApp("build", "--root", project, "-o", defBin); err != nil {
		t.Fatalf("默认 build 失败：%v\n%s", err, stderr)
	}
	dbgOut, stderr, err := runApp("build", "--root", project, "--debug", "-o", dbgBin)
	if err != nil {
		t.Fatalf("--debug build 失败：%v\n%s", err, stderr)
	}
	if !strings.Contains(dbgOut, "模式     debug") {
		t.Errorf("--debug 构建摘要应标明模式：%s", dbgOut)
	}
	if got := runBuilt(t, dbgBin); got != "42\n" {
		t.Fatalf("--debug 产物运行输出为 %q，期望 42", got)
	}
	if hashOf(t, defBin) == hashOf(t, dbgBin) {
		t.Fatal("--debug 产物与默认产物二进制哈希不应相同")
	}
	var defRec, dbgRec build.Record
	if raw, err := os.ReadFile(build.RecordPath(defBin)); err != nil || json.Unmarshal(raw, &defRec) != nil {
		t.Fatalf("读取默认构建记录失败：%v", err)
	}
	if raw, err := os.ReadFile(build.RecordPath(dbgBin)); err != nil || json.Unmarshal(raw, &dbgRec) != nil {
		t.Fatalf("读取 debug 构建记录失败：%v", err)
	}
	if defRec.Identity.Hash == dbgRec.Identity.Hash || defRec.Identity.ArtifactSHA256 == dbgRec.Identity.ArtifactSHA256 || !dbgRec.Identity.Config.Debug {
		t.Fatalf("debug 构建身份应独立于默认构建：def=%+v dbg=%+v", defRec.Identity.Config, dbgRec.Identity.Config)
	}

	// 2. debug inspect --require-debug 接受 --debug 产物并检查参数名与局部变量。
	insJSON, stderr, err := runApp("debug", "inspect", dbgBin, "--require-debug", "--json")
	if err != nil {
		t.Fatalf("debug inspect --require-debug 失败：%v\n%s", err, stderr)
	}
	var rep debuginfo.InspectReport
	if err := json.Unmarshal([]byte(insJSON), &rep); err != nil {
		t.Fatalf("debug inspect JSON 解析失败：%v\n%s", err, insJSON)
	}
	if !rep.DebugBuild || !rep.HasDWARF || rep.HasPprofSymbols {
		t.Fatalf("debug inspect 元信息异常：%+v", rep)
	}
	if len(rep.TSSourceFiles) < 2 {
		t.Fatalf("tsSourceFiles 应至少包含 2 个 .ts 文件，实际：%+v", rep.TSSourceFiles)
	}
	for _, srcFile := range rep.TSSourceFiles {
		if strings.Contains(srcFile, project) || filepath.IsAbs(srcFile) {
			t.Errorf("tsSourceFiles 不应泄漏宿主绝对目录 %s：%q", project, srcFile)
		}
	}
	var computeFn *debuginfo.FunctionInfo
	for i := range rep.Functions {
		if rep.Functions[i].TynelName == "computeSum" {
			computeFn = &rep.Functions[i]
			break
		}
	}
	if computeFn == nil {
		t.Fatalf("debug inspect 未找到用户函数 computeSum：%+v", rep.Functions)
	}
	if !strings.HasSuffix(computeFn.File, "math.ts") {
		t.Errorf("computeSum 应映射到 math.ts，实际 %q", computeFn.File)
	}
	hasParamA, hasParamB, hasLocalDoubled := false, false, false
	for _, p := range computeFn.Params {
		if p.Name == "a" {
			hasParamA = true
		}
		if p.Name == "b" {
			hasParamB = true
		}
	}
	for _, l := range computeFn.Locals {
		if l.Name == "doubled" {
			hasLocalDoubled = true
		}
	}
	if !hasParamA || !hasParamB || !hasLocalDoubled {
		t.Errorf("computeSum DWARF 应保留参数 a/b 与局部变量 doubled，实际 params=%+v locals=%+v",
			computeFn.Params, computeFn.Locals)
	}

	// 默认产物不带 --require-debug 时给出告警；带 --require-debug 时报 debug.not-debug-build 退出 1。
	warnJSON, _, err := runApp("debug", "inspect", defBin, "--json")
	if err != nil {
		t.Fatalf("默认产物 debug inspect 不应失败：%v", err)
	}
	var warnRep debuginfo.InspectReport
	_ = json.Unmarshal([]byte(warnJSON), &warnRep)
	if warnRep.DebugBuild || len(warnRep.Warnings) == 0 {
		t.Fatalf("默认产物 inspect 应标明 debugBuild=false 并含告警：%+v", warnRep)
	}
	_, _, err = runApp("debug", "inspect", defBin, "--require-debug")
	var dErr *diagnostic.Diagnostic
	if !errors.As(err, &dErr) || dErr.Code != "debug.not-debug-build" || diagnostic.ExitCode(err) != diagnostic.ExitSource {
		t.Fatalf("默认产物配 --require-debug 应报 debug.not-debug-build，实际：%v", err)
	}

	// 3. debug lines 包含 math.ts 与 main.ts 行号映射，并通过 debug stack 还原真实 PC 与 symbol+0 偏移。
	linesJSON, _, err := runApp("debug", "lines", dbgBin, "--file", "src/math.ts", "--json")
	if err != nil {
		t.Fatalf("debug lines 失败：%v", err)
	}
	var linesRep debuginfo.LinesReport
	if err := json.Unmarshal([]byte(linesJSON), &linesRep); err != nil {
		t.Fatal(err)
	}
	if len(linesRep.Lines) == 0 {
		t.Fatalf("debug lines 应返回 src/math.ts 的行号条目")
	}
	targetLine := linesRep.Lines[0]
	stackJSON, _, err := runApp("debug", "stack", dbgBin, targetLine.Address, computeFn.Symbol+"+0x0", "--json")
	if err != nil {
		t.Fatalf("debug stack 失败：%v", err)
	}
	var stackRep debuginfo.StackReport
	if err := json.Unmarshal([]byte(stackJSON), &stackRep); err != nil {
		t.Fatal(err)
	}
	if len(stackRep.Frames) != 2 || !stackRep.Frames[0].Resolved || !stackRep.Frames[1].Resolved {
		t.Fatalf("debug stack 应解析全部 2 帧：%+v", stackRep.Frames)
	}
	if !strings.HasSuffix(stackRep.Frames[0].File, "math.ts") || stackRep.Frames[0].TynelName != "computeSum" {
		t.Errorf("PC 栈帧应还原至 math.ts/computeSum，实际：%+v", stackRep.Frames[0])
	}
	if !strings.HasSuffix(stackRep.Frames[1].File, "math.ts") || stackRep.Frames[1].TynelName != "computeSum" {
		t.Errorf("符号偏移栈帧应还原至 math.ts/computeSum，实际：%+v", stackRep.Frames[1])
	}

	// 4. 负向检查：无 DWARF 二进制（go build -ldflags=-w）退出 1（debug.no-dwarf）；缺失调试器退出 4。
	goBin, err := toolchain.ResolveGoBin(root)
	if err != nil {
		t.Fatal(err)
	}
	goNoDwarf := filepath.Join(outDir, "stripped-go")
	noDwarfSrc := filepath.Join(t.TempDir(), "main.go")
	writeSource(t, noDwarfSrc, "package main\nfunc main() {}\n")
	cmd := exec.Command(goBin, "build", "-ldflags=-w", "-o", goNoDwarf, noDwarfSrc)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("构造 -ldflags=-w 测试二进制失败：%v\n%s", err, out)
	}
	_, _, err = runApp("debug", "inspect", goNoDwarf)
	if !errors.As(err, &dErr) || dErr.Code != "debug.no-dwarf" || diagnostic.ExitCode(err) != diagnostic.ExitSource {
		t.Fatalf("无 DWARF 二进制应报 debug.no-dwarf，实际：%v", err)
	}
	_, _, err = runApp("debug", "dap", "--debugger", "/nonexistent/tynel-lldb-missing")
	if !errors.As(err, &dErr) || dErr.Code != "debug.debugger-missing" || diagnostic.ExitCode(err) != diagnostic.ExitEnvironment {
		t.Fatalf("缺失调试器应报 debug.debugger-missing，实际：%v", err)
	}

	// 5. 端到端 DAP 会话：launch 拒绝默认产物，接受 --debug 产物，断点/查栈/查变量/continue 运行并收到 42。
	var dapIn, dapOut bytes.Buffer
	writeDAP := func(seq int, command string, args any) {
		msg := map[string]any{"seq": seq, "type": "request", "command": command}
		if args != nil {
			msg["arguments"] = args
		}
		raw, _ := json.Marshal(msg)
		fmt.Fprintf(&dapIn, "Content-Length: %d\r\n\r\n%s", len(raw), raw)
	}
	writeDAP(1, "initialize", map[string]any{"adapterID": "tynel"})
	writeDAP(2, "launch", map[string]any{"program": defBin}) // 拒绝优化产物
	writeDAP(3, "launch", map[string]any{"program": dbgBin}) // 接受 --debug 产物
	writeDAP(4, "setBreakpoints", map[string]any{
		"source":      map[string]any{"path": "src/math.ts"},
		"breakpoints": []map[string]any{{"line": targetLine.Line}},
	})
	writeDAP(5, "configurationDone", nil)
	writeDAP(6, "threads", nil)
	writeDAP(7, "stackTrace", map[string]any{"threadId": 1})
	writeDAP(8, "scopes", map[string]any{"frameId": 1})
	writeDAP(9, "variables", map[string]any{"variablesReference": 12}) // Arguments
	writeDAP(10, "continue", map[string]any{"threadId": 1})
	writeDAP(11, "disconnect", nil)

	dapApp := &app{stdin: &dapIn, stdout: &dapOut, stderr: &bytes.Buffer{}, runner: toolchain.Exec{}, root: root, hasRoot: true}
	if err := dapApp.dispatch("debug", []string{"dap"}); err != nil {
		t.Fatalf("debug dap 失败：%v", err)
	}

	dapText := dapOut.String()
	br := bufio.NewReader(strings.NewReader(dapText))
	sawStdout42 := false
	sawExited0 := false
	sawVerifiedBP := false
	sawParamVar := false
	for {
		line, err := br.ReadString('\n')
		if err != nil {
			break
		}
		line = strings.TrimRight(line, "\r\n")
		if !strings.HasPrefix(line, "Content-Length:") {
			continue
		}
		nStr := strings.TrimSpace(strings.TrimPrefix(line, "Content-Length:"))
		var n int
		fmt.Sscanf(nStr, "%d", &n)
		_, _ = br.ReadString('\n')
		buf := make([]byte, n)
		_, _ = br.Read(buf)
		s := string(buf)
		if strings.Contains(s, `"command":"setBreakpoints"`) && strings.Contains(s, `"verified":true`) {
			sawVerifiedBP = true
		}
		if strings.Contains(s, `"command":"variables"`) && strings.Contains(s, `"name":"a"`) {
			sawParamVar = true
		}
		if strings.Contains(s, `"event":"output"`) && strings.Contains(s, `"42\n"`) {
			sawStdout42 = true
		}
		if strings.Contains(s, `"event":"exited"`) && strings.Contains(s, `"exitCode":0`) {
			sawExited0 = true
		}
	}
	if !sawVerifiedBP || !sawParamVar || !sawStdout42 || !sawExited0 {
		t.Fatalf("DAP 会话断言未全部命中：verifiedBP=%v paramVar=%v stdout42=%v exited0=%v\n原始输出：\n%s",
			sawVerifiedBP, sawParamVar, sawStdout42, sawExited0, dapText)
	}
}

func TestDebugUsageErrors(t *testing.T) {
	cases := [][]string{
		{"debug"},
		{"debug", "unknown"},
		{"debug", "inspect"},
		{"debug", "inspect", "bin", "-x"},
		{"debug", "lines"},
		{"debug", "stack"},
		{"debug", "stack", "bin", "--base", "nothex"},
		{"debug", "dap", "extra"},
		{"check", "examples/add.ts", "--debug"},
		{"check", "examples/add.ts", "--profile=cpu"},
		{"run", "examples/add.ts", "--profile-out", "cpu.pprof"},
		{"build", "examples/add.ts", "-o", "app", "--profile=gpu"},
		{"build", "examples/add.ts", "-o", "app", "--profile-out", "cpu.pprof"},
		{"profile"},
		{"profile", "cpu.pprof", "--top", "0"},
		{"profile", "cpu.pprof", "extra"},
	}
	for _, args := range cases {
		var out, errOut bytes.Buffer
		if code := run(args, &out, &errOut); code != diagnostic.ExitUsage {
			t.Errorf("tynel %v：退出状态为 %d，期望 %d（stderr=%s）", args, code, diagnostic.ExitUsage, errOut.String())
		}
	}
}
