// Package native 是后端原生回归：把 tests/native/fixtures 里的 NIR 编成
// 原生程序，运行并核对输出，同时检查反汇编与重复构建的一致性。
//
// 它需要 01.01 准备的工具链和 01.05 构建的修改版编译器；缺任何一个都直接
// 失败，而不是跳过——跳过会让「零断言」看起来像通过。
package native

import (
	"context"
	"crypto/sha256"
	"debug/elf"
	"encoding/hex"
	"encoding/json"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Mahoo12138/tynel/internal/build"
	"github.com/Mahoo12138/tynel/internal/toolchain"
)

func repoRoot(t *testing.T) string {
	t.Helper()
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatalf("无法定位仓库根：%v", err)
	}
	if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(toolchain.LockPath))); err != nil {
		t.Fatalf("仓库根 %s 缺少锁文件：%v", root, err)
	}
	return root
}

func sdkGo(t *testing.T, root string) string {
	t.Helper()
	report, err := toolchain.LoadReport(filepath.Join(root, filepath.FromSlash(toolchain.ReportPath)))
	if err != nil {
		t.Fatalf("工具链尚未准备：%v", err)
	}
	sdk, ok := report.SDK()
	if !ok {
		t.Fatal("准备报告里没有 SDK 记录")
	}
	return filepath.Join(sdk.Dir, "bin", toolchain.HostBinaryRelPath("go"))
}

// buildAndRun 编译一份 NIR 并运行，返回标准输出。
func buildAndRun(t *testing.T, root, fixture, output string) string {
	t.Helper()
	output = toolchain.HostBinaryRelPath(output)
	if _, err := build.Run(build.Options{Root: root, Input: fixture, Output: output}, toolchain.Exec{}); err != nil {
		t.Fatalf("构建 %s 失败：%v", fixture, err)
	}
	result, err := (toolchain.Exec{}).Run(output)
	if err != nil {
		t.Fatalf("运行 %s 失败：%v", output, err)
	}
	if result.ExitCode != 0 {
		t.Fatalf("运行 %s 退出 %d：%s", output, result.ExitCode, result.Stderr)
	}
	return result.Stdout
}

func TestFixtureOutputs(t *testing.T) {
	root := repoRoot(t)
	outDir := t.TempDir()

	cases := []struct {
		name    string
		fixture string
		want    string
	}{
		{"加法 40+2", filepath.Join("examples", "ir", "add.nir.json"), "42\n"},
		{"加法 41+2", filepath.Join("tests", "native", "fixtures", "add-41.nir.json"), "43\n"},
		{"特殊值与小数", filepath.Join("tests", "native", "fixtures", "specials.nir.json"), "-0\nNaN\n+Inf\n-Inf\n0.30000000000000004\n"},
		{"字符串最小闭环", filepath.Join("tests", "native", "fixtures", "string.nir.json"), "hello, 世界\n2\ntrue\ntrue\n\n"},
		{"v2 迁移后构建", filepath.Join("tests", "native", "fixtures", "v2-migrate.nir.json"), "42\n"},
		{"对象字段与身份", filepath.Join("tests", "native", "fixtures", "object.nir.json"), "42\ntrue\nfalse\n"},
		{"数组、嵌套数组与元组", filepath.Join("tests", "native", "fixtures", "array.nir.json"), "6\n3\n2\n1\n7\ntrue\n"},
		{"可空联合与缩窄", filepath.Join("tests", "native", "fixtures", "union.nir.json"), "5\n0\ntrue\n"},
		{"函数值与间接调用", filepath.Join("tests", "native", "fixtures", "function.nir.json"), "5\n42\n6\n"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := buildAndRun(t, root, filepath.Join(root, c.fixture), filepath.Join(outDir, strings.ReplaceAll(c.name, " ", "-")))
			if got != c.want {
				t.Fatalf("输出为 %q，期望 %q", got, c.want)
			}
		})
	}
}

// TestArrayBoundsExitsWithDataError 验证数组越界是 Tynel 运行时数据错误，
// 不是 Go panic，也不是 JavaScript 的 undefined。退出状态单独使用 6。
func TestArrayBoundsExitsWithDataError(t *testing.T) {
	root := repoRoot(t)
	output := filepath.Join(t.TempDir(), toolchain.HostBinaryRelPath("array-bounds"))
	if _, err := build.Run(build.Options{
		Root:   root,
		Input:  filepath.Join(root, "tests", "native", "fixtures", "array-bounds.nir.json"),
		Output: output,
	}, toolchain.Exec{}); err != nil {
		t.Fatalf("构建越界夹具失败：%v", err)
	}
	result, err := (toolchain.Exec{}).Run(output)
	if err != nil {
		t.Fatalf("运行越界夹具失败：%v", err)
	}
	if result.ExitCode != 6 {
		t.Fatalf("越界应退出 6，实际 %d：%s", result.ExitCode, result.Stderr)
	}
	if result.Stdout != "" {
		t.Fatalf("越界前不应有输出，实际 %q", result.Stdout)
	}
	if !strings.Contains(result.Stderr, "数组索引 2 越界") {
		t.Fatalf("越界错误信息不符：%q", result.Stderr)
	}
}

// TestLoopTerminates 用独立进程和超时运行 while 累加。条件或回边写错时，
// 程序可能永远不退出；没有超时的测试会挂住整个包，而不是给出一条失败。
func TestLoopTerminates(t *testing.T) {
	root := repoRoot(t)
	output := filepath.Join(t.TempDir(), toolchain.HostBinaryRelPath("sum"))
	if _, err := build.Run(build.Options{
		Root:   root,
		Input:  filepath.Join(root, "tests", "native", "fixtures", "sum.nir.json"),
		Output: output,
	}, toolchain.Exec{}); err != nil {
		t.Fatalf("构建循环夹具失败：%v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, output)
	out, err := cmd.CombinedOutput()
	if ctx.Err() == context.DeadlineExceeded {
		t.Fatal("循环夹具在 5 秒内没有结束；检查条件求值与回边")
	}
	if err != nil {
		t.Fatalf("运行循环夹具失败：%v\n%s", err, out)
	}
	if got := string(out); got != "55\n" {
		t.Fatalf("循环夹具输出 %q，期望 %q", got, "55\n")
	}
}

// TestRecursionTerminates 用独立进程和超时运行递归阶乘，确认调用层正常返回。
func TestRecursionTerminates(t *testing.T) {
	root := repoRoot(t)
	output := filepath.Join(t.TempDir(), toolchain.HostBinaryRelPath("fact"))
	if _, err := build.Run(build.Options{
		Root:   root,
		Input:  filepath.Join(root, "tests", "native", "fixtures", "recursion.nir.json"),
		Output: output,
	}, toolchain.Exec{}); err != nil {
		t.Fatalf("构建递归夹具失败：%v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, output)
	out, err := cmd.CombinedOutput()
	if ctx.Err() == context.DeadlineExceeded {
		t.Fatal("递归夹具在 5 秒内没有结束")
	}
	if err != nil {
		t.Fatalf("运行递归夹具失败：%v\n%s", err, out)
	}
	if got := string(out); got != "120\n" {
		t.Fatalf("递归夹具输出 %q，期望 %q", got, "120\n")
	}
}

// TestUnboundedRecursionBuildsWithoutRunning 只构建没有终止条件的递归函数，
// 不执行产物。编译器必须在有限时间内结束，不能尝试在编译期算出调用结果。
func TestUnboundedRecursionBuildsWithoutRunning(t *testing.T) {
	root := repoRoot(t)
	done := make(chan error, 1)
	go func() {
		_, err := build.Run(build.Options{
			Root:   root,
			Input:  filepath.Join(root, "tests", "native", "fixtures", "recursion-unbounded.nir.json"),
			Output: filepath.Join(t.TempDir(), "unbounded"),
		}, toolchain.Exec{})
		done <- err
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("构建无终止递归失败：%v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("编译器在 5 秒内没有完成构建；它不应在编译期执行递归")
	}
}

// TestCombinationTerminates 在同一个模块里同时运行循环与递归，确认组合后
// 仍在有限时间内结束。
func TestCombinationTerminates(t *testing.T) {
	root := repoRoot(t)
	output := filepath.Join(t.TempDir(), toolchain.HostBinaryRelPath("combination"))
	if _, err := build.Run(build.Options{
		Root:   root,
		Input:  filepath.Join(root, "tests", "native", "fixtures", "combination.nir.json"),
		Output: output,
	}, toolchain.Exec{}); err != nil {
		t.Fatalf("构建组合夹具失败：%v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, output)
	out, err := cmd.CombinedOutput()
	if ctx.Err() == context.DeadlineExceeded {
		t.Fatal("组合夹具在 5 秒内没有结束")
	}
	if err != nil {
		t.Fatalf("运行组合夹具失败：%v\n%s", err, out)
	}
	if got := string(out); got != "55\n120\n" {
		t.Fatalf("组合夹具输出 %q，期望 %q", got, "55\n120\n")
	}
}

// TestPrintedNumbersReadBack 把输出逐行读回成 binary64，再按位比较。
//
// 只比字符串不够：`-0` 与 `0` 是两行不同的文本，但格式化器完全可能把它们写成
// 一样。反过来，`0.30000000000000004` 只有解析回 binary64 才能确认它就是
// 0.1 + 0.2 的那个值，而不是被四舍五入过的近似。
func TestPrintedNumbersReadBack(t *testing.T) {
	root := repoRoot(t)
	output := filepath.Join(t.TempDir(), "specials")
	text := buildAndRun(t, root, filepath.Join(root, "tests", "native", "fixtures", "specials.nir.json"), output)

	lines := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	if len(lines) != 5 {
		t.Fatalf("期望 5 行输出，实际 %d 行：%q", len(lines), text)
	}
	type want struct {
		text  string
		check func(float64) bool
	}
	cases := []want{
		{"-0", func(v float64) bool { return v == 0 && math.Signbit(v) }},
		{"NaN", math.IsNaN},
		{"+Inf", func(v float64) bool { return math.IsInf(v, 1) }},
		{"-Inf", func(v float64) bool { return math.IsInf(v, -1) }},
		// 用变量相加，而不是常量表达式 0.1+0.2：Go 的常量算术是精确的，
		// 0.3 会取到最近的 binary64，与运行时 0.1 加 0.2 的结果不是同一个数。
		{"0.30000000000000004", func(v float64) bool {
			a, b := 0.1, 0.2
			return v == a+b
		}},
	}
	for i, c := range cases {
		if lines[i] != c.text {
			t.Errorf("第 %d 行是 %q，期望 %q", i+1, lines[i], c.text)
		}
		v, err := strconv.ParseFloat(lines[i], 64)
		if err != nil {
			t.Errorf("第 %d 行 %q 读不回来：%v", i+1, lines[i], err)
			continue
		}
		if !c.check(v) {
			t.Errorf("第 %d 行 %q 读回的值不对", i+1, lines[i])
		}
	}
}

func TestAddDisassemblyShowsRealArithmetic(t *testing.T) {
	root := repoRoot(t)
	output := filepath.Join(t.TempDir(), toolchain.HostBinaryRelPath("add"))
	buildAndRun(t, root, filepath.Join(root, "examples", "ir", "add.nir.json"), output)

	goTool := sdkGo(t, root)
	result, err := (toolchain.Exec{}).Run(goTool, "tool", "objdump", "-s", `^main\.add$`, output)
	if err != nil {
		t.Fatalf("反汇编失败：%v", err)
	}
	if result.ExitCode != 0 {
		t.Fatalf("objdump 退出 %d：%s", result.ExitCode, result.Stderr)
	}
	hasFloatAdd := strings.Contains(result.Stdout, "FADDD") || strings.Contains(result.Stdout, "ADDSD")
	if !hasFloatAdd {
		t.Fatalf("main.add 里没有浮点加法指令（FADDD/ADDSD）：\n%s", result.Stdout)
	}
	if !strings.Contains(result.Stdout, "RET") {
		t.Fatalf("main.add 里没有返回指令：\n%s", result.Stdout)
	}
}

func TestSupportFileIsNotRewritten(t *testing.T) {
	root := repoRoot(t)
	support := filepath.Join(root, "bridge", "go", "support", "support.go")
	before, err := os.ReadFile(support)
	if err != nil {
		t.Fatal(err)
	}
	outDir := t.TempDir()
	buildAndRun(t, root, filepath.Join(root, "examples", "ir", "add.nir.json"), filepath.Join(outDir, "a"))
	buildAndRun(t, root, filepath.Join(root, "tests", "native", "fixtures", "add-41.nir.json"), filepath.Join(outDir, "b"))
	after, err := os.ReadFile(support)
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Fatal("构建过程改写了固定支持文件")
	}
}

func TestReplayFromSnapshotMatchesOutput(t *testing.T) {
	root := repoRoot(t)
	outDir := t.TempDir()
	firstOut := filepath.Join(outDir, toolchain.HostBinaryRelPath("first"))
	first := buildAndRun(t, root, filepath.Join(root, "examples", "ir", "add.nir.json"), firstOut)
	if first != "42\n" {
		t.Fatalf("首次构建输出 %q", first)
	}

	// 用记录里的快照再构建一次：回放不依赖用户手里的原文件。
	report := firstOut + ".build.json"
	data, err := os.ReadFile(report)
	if err != nil {
		t.Fatalf("读取构建记录失败：%v", err)
	}
	var record struct {
		Tools struct {
			Snapshot string `json:"snapshot"`
		} `json:"tools"`
	}
	if err := json.Unmarshal(data, &record); err != nil {
		t.Fatalf("构建记录无法解析：%v", err)
	}
	snapshot := record.Tools.Snapshot
	if _, err := os.Stat(snapshot); err != nil {
		t.Fatalf("快照不存在：%v", err)
	}
	second := buildAndRun(t, root, snapshot, filepath.Join(outDir, "second"))
	if second != first {
		t.Fatalf("回放输出 %q，与首次 %q 不同", second, first)
	}
}

func sha256File(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读取 %s 失败：%v", path, err)
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func TestSourcePosMappingAndDeterminism(t *testing.T) {
	root := repoRoot(t)
	tmp := t.TempDir()

	// 1. 携带宿主绝对路径 Pos 的 NIR 应剥离公共前缀写入行号表，且两次构建逐字节一致。
	nirWithPos := `{
  "schemaVersion": 3,
  "entry": "main",
  "functions": [
    {
      "name": "add",
      "params": [
        {"name": "a", "type": 1, "pos": {"file": "/tmp/tynel-fake-host/sub/calc.ts", "line": 2, "column": 14}},
        {"name": "b", "type": 1, "pos": {"file": "/tmp/tynel-fake-host/sub/calc.ts", "line": 2, "column": 25}}
      ],
      "result": 1,
      "pos": {"file": "/tmp/tynel-fake-host/sub/calc.ts", "line": 2, "column": 1},
      "body": [
        {
          "op": "return",
          "pos": {"file": "/tmp/tynel-fake-host/sub/calc.ts", "line": 3, "column": 3},
          "value": {
            "op": "binary",
            "operator": "+",
            "pos": {"file": "/tmp/tynel-fake-host/sub/calc.ts", "line": 3, "column": 10},
            "left": {"op": "param", "name": "a", "pos": {"file": "/tmp/tynel-fake-host/sub/calc.ts", "line": 3, "column": 10}},
            "right": {"op": "param", "name": "b", "pos": {"file": "/tmp/tynel-fake-host/sub/calc.ts", "line": 3, "column": 14}}
          }
        }
      ]
    },
    {
      "name": "main",
      "params": [],
      "result": 3,
      "pos": {"file": "/tmp/tynel-fake-host/main.ts", "line": 5, "column": 1},
      "body": [
        {
          "op": "print",
          "pos": {"file": "/tmp/tynel-fake-host/main.ts", "line": 6, "column": 1},
          "value": {
            "op": "call",
            "function": "add",
            "pos": {"file": "/tmp/tynel-fake-host/main.ts", "line": 6, "column": 13},
            "args": [
              {"op": "number", "bits": "0x4044000000000000", "pos": {"file": "/tmp/tynel-fake-host/main.ts", "line": 6, "column": 17}},
              {"op": "number", "bits": "0x4000000000000000", "pos": {"file": "/tmp/tynel-fake-host/main.ts", "line": 6, "column": 21}}
            ]
          }
        },
        {"op": "return"}
      ]
    }
  ]
}
`
	nirPath := filepath.Join(tmp, "pos.nir.json")
	if err := os.WriteFile(nirPath, []byte(nirWithPos), 0o644); err != nil {
		t.Fatal(err)
	}

	out1 := filepath.Join(tmp, toolchain.HostBinaryRelPath("out1"))
	out2 := filepath.Join(tmp, toolchain.HostBinaryRelPath("out2"))
	if got := buildAndRun(t, root, nirPath, out1); got != "42\n" {
		t.Fatalf("out1 输出 %q，期望 42", got)
	}
	if got := buildAndRun(t, root, nirPath, out2); got != "42\n" {
		t.Fatalf("out2 输出 %q，期望 42", got)
	}
	if h1, h2 := sha256File(t, out1), sha256File(t, out2); h1 != h2 {
		t.Fatalf("同一份带 Pos 的 NIR 两次构建哈希不一致：%s != %s", h1, h2)
	}

	goTool := sdkGo(t, root)
	dump, err := (toolchain.Exec{}).Run(goTool, "tool", "objdump", "-s", `^main\.(add|main)$`, out1)
	if err != nil || dump.ExitCode != 0 {
		t.Fatalf("objdump 失败：%v (code=%d)\n%s", err, dump.ExitCode, dump.Stderr)
	}
	for _, want := range []string{"TEXT main.add(SB) sub/calc.ts", "calc.ts:3", "TEXT main.main(SB) main.ts", "main.ts:6"} {
		if !strings.Contains(dump.Stdout, want) {
			t.Errorf("objdump 缺少 %q：\n%s", want, dump.Stdout)
		}
	}
	for _, forbidden := range []string{"<autogenerated>", "/tmp/tynel-fake-host"} {
		if strings.Contains(dump.Stdout, forbidden) {
			t.Errorf("objdump 不应包含 %q：\n%s", forbidden, dump.Stdout)
		}
	}

	// 2. 非法/负行列或缺失 Pos 的手写 NIR 不崩溃且正常输出 42。
	tolOut := filepath.Join(tmp, "tol")
	if got := buildAndRun(t, root, filepath.Join(root, "bridge", "go", "testdata", "pos-tolerance.nir.json"), tolOut); got != "42\n" {
		t.Fatalf("pos-tolerance 输出 %q，期望 42", got)
	}
}

func runBinaryWithEnv(t *testing.T, bin string, extraEnv []string, timeout time.Duration) (stdout, stderr string, exitCode int) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin)
	if len(extraEnv) > 0 {
		cmd.Env = append(os.Environ(), extraEnv...)
	}
	var outBuf, errBuf strings.Builder
	cmd.Stdout = &outBuf
	cmd.Stderr = &errBuf
	err := cmd.Run()
	if ctx.Err() == context.DeadlineExceeded {
		t.Fatalf("程序 %s 运行超时（>%v）", bin, timeout)
	}
	if err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok {
			return outBuf.String(), errBuf.String(), exitErr.ExitCode()
		}
		t.Fatalf("运行 %s 失败：%v", bin, err)
	}
	return outBuf.String(), errBuf.String(), 0
}

func TestRuntimeBoundaries(t *testing.T) {
	root := repoRoot(t)
	tmp := t.TempDir()

	buildNIR := func(name, content string) string {
		t.Helper()
		nirPath := filepath.Join(tmp, name+".nir.json")
		if err := os.WriteFile(nirPath, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		bin := filepath.Join(tmp, toolchain.HostBinaryRelPath(name))
		if _, err := build.Run(build.Options{Root: root, Input: nirPath, Output: bin}, toolchain.Exec{}); err != nil {
			t.Fatalf("构建 %s 失败：%v", name, err)
		}
		return bin
	}

	// 1. GOGC=1 压力回归：反复分配对象、数组、字符串、List<string>（含 push/pop/clear）与可空联合。
	gcStressNIR := `{
  "schemaVersion": 3,
  "types": [
    {"id": 8, "kind": "object", "properties": [{"name": "label", "type": 4}, {"name": "count", "type": 1}]},
    {"id": 9, "kind": "array", "element": 8},
    {"id": 10, "kind": "list", "element": 4},
    {"id": 11, "kind": "union", "members": [8, 5]}
  ],
  "entry": "main",
  "functions": [
    {
      "name": "main",
      "params": [],
      "result": 3,
      "body": [
        {"op": "let", "name": "i", "mutable": true, "value": {"op": "number", "bits": "0x0000000000000000"}},
        {"op": "let", "name": "total", "mutable": true, "value": {"op": "number", "bits": "0x0000000000000000"}},
        {"op": "let", "name": "xs", "value": {"op": "native", "function": "tynel.collections.list_new", "typeArgs": [4], "type": 10}},
        {
          "op": "while",
          "id": 1,
          "cond": {"op": "compare", "operator": "<", "left": {"op": "local", "name": "i"}, "right": {"op": "number", "bits": "0x4079000000000000"}},
          "body": [
            {"op": "let", "name": "s", "value": {"op": "concat", "left": {"op": "string", "value": "item-"}, "right": {"op": "string", "value": "中文😀"}}},
            {"op": "discard", "value": {"op": "native", "function": "tynel.collections.list_push", "typeArgs": [4], "type": 1, "args": [{"op": "local", "name": "xs"}, {"op": "local", "name": "s"}]}},
            {"op": "let", "name": "popped", "value": {"op": "native", "function": "tynel.collections.list_pop", "typeArgs": [4], "type": 4, "args": [{"op": "local", "name": "xs"}]}},
            {"op": "object", "name": "obj", "type": 8, "fields": [{"name": "label", "value": {"op": "local", "name": "popped"}}, {"name": "count", "value": {"op": "strlen", "operand": {"op": "local", "name": "popped"}}}]},
            {"op": "array", "name": "arr", "type": 9, "items": [{"op": "local", "name": "obj"}]},
            {"op": "index", "name": "got", "type": 8, "value": {"op": "local", "name": "arr"}, "index": {"op": "number", "bits": "0x0000000000000000"}},
            {"op": "wrap", "name": "wrapped", "type": 11, "value": {"op": "local", "name": "got"}},
            {"op": "unwrap", "name": "unwrapped", "type": 8, "value": {"op": "local", "name": "wrapped"}},
            {"op": "set", "name": "total", "value": {"op": "binary", "operator": "+", "left": {"op": "local", "name": "total"}, "right": {"op": "field", "name": "count", "operand": {"op": "local", "name": "unwrapped"}}}},
            {"op": "set", "name": "i", "value": {"op": "binary", "operator": "+", "left": {"op": "local", "name": "i"}, "right": {"op": "number", "bits": "0x3ff0000000000000"}}}
          ]
        },
        {"op": "discard", "value": {"op": "native", "function": "tynel.collections.list_clear", "typeArgs": [4], "type": 3, "args": [{"op": "local", "name": "xs"}]}},
        {"op": "print", "value": {"op": "local", "name": "total"}},
        {"op": "return"}
      ]
    }
  ]
}`
	gcBin := buildNIR("gc-stress", gcStressNIR)
	// 400 次迭代，每次 "item-中文😀" 长度为 5 + 2 + 2 = 9，总和 3600。
	gcOut, gcErr, gcCode := runBinaryWithEnv(t, gcBin, []string{"GOGC=1"}, 15*time.Second)
	if gcCode != 0 || gcOut != "3600\n" || gcErr != "" {
		t.Fatalf("GOGC=1 压力回归异常：code=%d stdout=%q stderr=%q", gcCode, gcOut, gcErr)
	}

	// 2. 深递归栈增长：sum(20000) == 200010000，远超初始 2 KiB goroutine 栈。
	deepRecNIR := `{
  "schemaVersion": 3,
  "entry": "main",
  "functions": [
    {
      "name": "sum",
      "params": [{"name": "n", "type": 1}],
      "result": 1,
      "body": [
        {
          "op": "if",
          "cond": {"op": "compare", "operator": "<=", "left": {"op": "param", "name": "n"}, "right": {"op": "number", "bits": "0x0000000000000000"}},
          "then": [{"op": "return", "value": {"op": "number", "bits": "0x0000000000000000"}}],
          "else": [{
            "op": "return",
            "value": {
              "op": "binary",
              "operator": "+",
              "left": {"op": "param", "name": "n"},
              "right": {
                "op": "call",
                "function": "sum",
                "args": [{"op": "binary", "operator": "-", "left": {"op": "param", "name": "n"}, "right": {"op": "number", "bits": "0x3ff0000000000000"}}]
              }
            }
          }]
        }
      ]
    },
    {
      "name": "main",
      "params": [],
      "result": 3,
      "body": [
        {"op": "print", "value": {"op": "call", "function": "sum", "args": [{"op": "number", "bits": "0x40d3880000000000"}]}},
        {"op": "return"}
      ]
    }
  ]
}`
	deepBin := buildNIR("deep-rec", deepRecNIR)
	deepOut, deepErr, deepCode := runBinaryWithEnv(t, deepBin, nil, 10*time.Second)
	if deepCode != 0 || deepOut != "2.0001e+08\n" || deepErr != "" {
		t.Fatalf("深递归栈增长异常：code=%d stdout=%q stderr=%q", deepCode, deepOut, deepErr)
	}

	// 3. 数据错误边界：数组越界与联合标签不符严格退出 6，且绝不泄漏 Go panic 栈。
	oobNIR := `{
  "schemaVersion": 3,
  "types": [{"id": 8, "kind": "array", "element": 1}],
  "entry": "main",
  "functions": [{
    "name": "main",
    "params": [],
    "result": 3,
    "body": [
      {"op": "array", "name": "a", "type": 8, "items": [{"op": "number", "bits": "0x3ff0000000000000"}]},
      {"op": "index", "name": "x", "type": 1, "value": {"op": "local", "name": "a"}, "index": {"op": "number", "bits": "0x4014000000000000"}},
      {"op": "print", "value": {"op": "local", "name": "x"}},
      {"op": "return"}
    ]
  }]
}`
	oobBin := buildNIR("data-err-oob", oobNIR)
	_, oobErr, oobCode := runBinaryWithEnv(t, oobBin, nil, 5*time.Second)
	if oobCode != 6 || !strings.Contains(oobErr, "tynel: 数据错误：") || strings.Contains(oobErr, "panic:") || strings.Contains(oobErr, "goroutine ") {
		t.Fatalf("数组越界数据错误边界异常：code=%d stderr=%q", oobCode, oobErr)
	}

	badTagNIR := `{
  "schemaVersion": 3,
  "types": [{"id": 8, "kind": "union", "members": [1, 5]}],
  "entry": "main",
  "functions": [{
    "name": "main",
    "params": [],
    "result": 3,
    "body": [
      {"op": "wrap", "name": "u", "type": 8, "value": {"op": "null"}},
      {"op": "unwrap", "name": "n", "type": 1, "value": {"op": "local", "name": "u"}},
      {"op": "print", "value": {"op": "local", "name": "n"}},
      {"op": "return"}
    ]
  }]
}`
	tagBin := buildNIR("data-err-tag", badTagNIR)
	_, tagErr, tagCode := runBinaryWithEnv(t, tagBin, nil, 5*time.Second)
	if tagCode != 6 || !strings.Contains(tagErr, "tynel: 数据错误：") || strings.Contains(tagErr, "panic:") || strings.Contains(tagErr, "goroutine ") {
		t.Fatalf("联合标签数据错误边界异常：code=%d stderr=%q", tagCode, tagErr)
	}

	// 4. 非预期 Go 运行时致命故障（无限递归栈溢出）：与退出 6 严格区分，不伪装成数据错误。
	overflowNIR := `{
  "schemaVersion": 3,
  "entry": "main",
  "functions": [
    {
      "name": "boom",
      "params": [{"name": "n", "type": 1}],
      "result": 1,
      "body": [{
        "op": "return",
        "value": {
          "op": "binary",
          "operator": "+",
          "left": {"op": "param", "name": "n"},
          "right": {
            "op": "call",
            "function": "boom",
            "args": [{"op": "binary", "operator": "+", "left": {"op": "param", "name": "n"}, "right": {"op": "number", "bits": "0x3ff0000000000000"}}]
          }
        }
      }]
    },
    {
      "name": "main",
      "params": [],
      "result": 3,
      "body": [
        {"op": "print", "value": {"op": "call", "function": "boom", "args": [{"op": "number", "bits": "0x3ff0000000000000"}]}},
        {"op": "return"}
      ]
    }
  ]
}`
	overflowBin := buildNIR("stack-overflow", overflowNIR)
	_, ovErr, ovCode := runBinaryWithEnv(t, overflowBin, []string{"GOTRACEBACK=none"}, 15*time.Second)
	if ovCode == 0 || ovCode == 6 || !strings.Contains(ovErr, "stack overflow") || strings.Contains(ovErr, "tynel: 数据错误：") {
		t.Fatalf("栈溢出非预期故障边界异常：code=%d stderr=%q", ovCode, ovErr)
	}

	// 5. 原生产物动态库边界：CGO_ENABLED=0 下 macOS 仅允许基础系统库，Linux 必须零动态库依赖。
	switch runtime.GOOS {
	case "darwin":
		otoolRes, err := (toolchain.Exec{}).Run("otool", "-L", gcBin)
		if err != nil || otoolRes.ExitCode != 0 {
			t.Fatalf("otool -L 失败：%v code=%d stderr=%s", err, otoolRes.ExitCode, otoolRes.Stderr)
		}
		allowedLibs := map[string]bool{
			"/usr/lib/libSystem.B.dylib": true,
			"/usr/lib/libresolv.9.dylib": true,
			// @tynel/net 引入 Go crypto/tls 与 crypto/x509 后，darwin/arm64 在 CGO_ENABLED=0 下
			// 通过 Apple 系统框架读取钥匙串根证书，不含任何第三方动态库或 cgo 依赖。
			"/System/Library/Frameworks/CoreFoundation.framework/Versions/A/CoreFoundation": true,
			"/System/Library/Frameworks/Security.framework/Versions/A/Security":             true,
		}
		lines := strings.Split(strings.TrimSpace(otoolRes.Stdout), "\n")
		if len(lines) < 2 {
			t.Fatalf("otool -L 输出过短：%q", otoolRes.Stdout)
		}
		for _, line := range lines[1:] {
			fields := strings.Fields(line)
			if len(fields) == 0 {
				continue
			}
			if !allowedLibs[fields[0]] {
				t.Errorf("原生产物链接了白名单之外的动态库：%s\n完整输出：\n%s", fields[0], otoolRes.Stdout)
			}
		}
	case "linux":
		ef, err := elf.Open(gcBin)
		if err != nil {
			t.Fatalf("解析 Linux ELF 产物失败：%v", err)
		}
		defer ef.Close()
		libs, err := ef.ImportedLibraries()
		if err != nil {
			t.Fatalf("读取 ELF 动态库依赖失败：%v", err)
		}
		if len(libs) != 0 {
			t.Errorf("Linux CGO_ENABLED=0 原生产物不应依赖动态库，实际：%v", libs)
		}
	}

	// 6. 默认构建零性能分析开销：go tool nm 符号表不得包含 runtime/pprof 或 tynel/runtime/prof。
	nmRes, err := (toolchain.Exec{}).Run(sdkGo(t, root), "tool", "nm", gcBin)
	if err != nil || nmRes.ExitCode != 0 {
		t.Fatalf("go tool nm 失败：%v code=%d stderr=%s", err, nmRes.ExitCode, nmRes.Stderr)
	}
	for _, forbiddenSym := range []string{"runtime/pprof.", "github.com/Mahoo12138/tynel/runtime/prof."} {
		if strings.Contains(nmRes.Stdout, forbiddenSym) {
			t.Errorf("默认原生产物符号表不应包含 %s", forbiddenSym)
		}
	}
}

// TestSetIndexBoundsExitsWithDataError 验证 OpSetIndex 对越界、负数、小数与 NaN 下标
// 严格以运行时数据错误退出状态 6，且不泄漏 Go panic 栈。
func TestSetIndexBoundsExitsWithDataError(t *testing.T) {
	root := repoRoot(t)
	tmp := t.TempDir()

	cases := []struct {
		name    string
		idxBits string
	}{
		{"上越界", "0x4000000000000000"},   // 2
		{"负下标", "0xbff0000000000000"},   // -1
		{"小数下标", "0x3ff8000000000000"},  // 1.5
		{"NaN下标", "0x7ff8000000000000"}, // NaN
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			content := `{
  "schemaVersion": 4,
  "types": [{"id": 8, "kind": "array", "element": 1}],
  "entry": "main",
  "functions": [{
    "name": "main",
    "params": [],
    "result": 3,
    "body": [
      {"op": "array", "name": "a", "type": 8, "items": [{"op": "number", "bits": "0x3ff0000000000000"}]},
      {"op": "setIndex", "object": {"op": "local", "name": "a"}, "index": {"op": "number", "bits": "` + c.idxBits + `"}, "value": {"op": "number", "bits": "0x4045000000000000"}},
      {"op": "print", "value": {"op": "number", "bits": "0x3ff0000000000000"}},
      {"op": "return"}
    ]
  }]
}`
			nirPath := filepath.Join(tmp, "setidx-"+c.name+".nir.json")
			if err := os.WriteFile(nirPath, []byte(content), 0o644); err != nil {
				t.Fatal(err)
			}
			bin := filepath.Join(tmp, toolchain.HostBinaryRelPath("setidx-"+c.name))
			if _, err := build.Run(build.Options{Root: root, Input: nirPath, Output: bin}, toolchain.Exec{}); err != nil {
				t.Fatalf("构建失败：%v", err)
			}
			stdout, stderr, code := runBinaryWithEnv(t, bin, nil, 5*time.Second)
			if code != 6 {
				t.Fatalf("期望退出 6，实际 %d (stderr=%q)", code, stderr)
			}
			if stdout != "" {
				t.Fatalf("越界写入不应继续执行打印，实际 stdout=%q", stdout)
			}
			if !strings.Contains(stderr, "tynel: 数据错误：") || strings.Contains(stderr, "panic:") || strings.Contains(stderr, "goroutine ") {
				t.Fatalf("数据错误输出格式异常：%q", stderr)
			}
		})
	}
}
