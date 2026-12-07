package sourcetest

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Mahoo12138/tynel/compiler/nir"
	"github.com/Mahoo12138/tynel/internal/build"
	"github.com/Mahoo12138/tynel/internal/host"
	"github.com/Mahoo12138/tynel/internal/toolchain"
)

func buildInlineSource(t *testing.T, root string, h *host.Host, name, src string) string {
	t.Helper()
	dir := t.TempDir()
	srcPath := filepath.Join(dir, name+".ts")
	if err := os.WriteFile(srcPath, []byte(src), 0o600); err != nil {
		t.Fatalf("写入源码失败：%v", err)
	}
	res, err := h.Analyze(srcPath, "build", toolchain.Exec{})
	if err != nil {
		t.Fatalf("%s：前端失败：%v", name, err)
	}
	if code := res.ExitCode(); code != 0 {
		t.Fatalf("%s：应编译通过，实际退出 %d：diag=%+v cap=%+v", name, code, res.Diagnostics, res.Capability)
	}
	data, err := nir.EncodeBytes(res.NIR)
	if err != nil {
		t.Fatalf("%s：NIR 编码失败：%v", name, err)
	}
	outPath := filepath.Join(dir, toolchain.HostBinaryRelPath(name))
	_, err = build.Run(build.Options{
		Root:      root,
		InputData: data,
		Output:    outPath,
		Source:    &build.Source{Path: name + ".ts", SHA256: res.SourceSHA256, Bytes: res.SourceBytes},
	}, toolchain.Exec{})
	if err != nil {
		t.Fatalf("%s：原生构建失败：%v", name, err)
	}
	return outPath
}

func runBinaryFull(t *testing.T, path string, env []string) (stdout, stderr string, code int) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), runTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, path)
	if env != nil {
		cmd.Env = env
	}
	var outBuf, errBuf bytes.Buffer
	cmd.Stdout = &outBuf
	cmd.Stderr = &errBuf
	err := cmd.Run()
	if ctx.Err() == context.DeadlineExceeded {
		t.Fatalf("程序 %s 超时", path)
	}
	if err != nil {
		var exitErr *exec.ExitError
		if !errors.As(err, &exitErr) {
			t.Fatalf("运行 %s 失败：%v", path, err)
		}
		return outBuf.String(), errBuf.String(), exitErr.ExitCode()
	}
	return outBuf.String(), errBuf.String(), 0
}

// TestS71ErrorsAndUnwinding 验证 S7.1 内置 Error、throw、try/catch/finally、
// 跨栈展开、嵌套与跨 finally 的 return/break/continue 语义，并与 Node.js 做差分对照。
func TestS71ErrorsAndUnwinding(t *testing.T) {
	root := repoRoot(t)
	h := ensureHost(t, root)

	src := `
function makeBoom(msg: string): Error {
  return new Error(msg);
}

function deepThrow(n: number): number {
  if (n === 0) {
    throw makeBoom("depth-zero");
  }
  return deepThrow(n - 1) + 1;
}

function testBasic(): void {
  const e1 = new Error("hello");
  const e2 = new Error("hello");
  const e3 = new Error();
  console.log(e1.name);
  console.log(e1.message);
  console.log(e3.message === "");
  console.log(e1 === e1);
  console.log(e1 === e2);
  console.log(e1 !== e2);
}

function testTryCatchFinally(): void {
  let log = "";
  try {
    log = log + "A";
    deepThrow(8);
    log = log + "X";
  } catch (e) {
    log = log + "B:" + e.name + ":" + e.message;
  } finally {
    log = log + ":C";
  }
  console.log(log);
}

function testBindinglessCatch(): void {
  let caught = false;
  try {
    throw new Error("ignored");
  } catch {
    caught = true;
  }
  console.log(caught);
}

function testNestedRethrow(): void {
  let trace = "";
  try {
    try {
      trace = trace + "1";
      throw new Error("inner");
    } catch (e) {
      trace = trace + "2:" + e.message;
      throw e;
    } finally {
      trace = trace + ":3";
    }
  } catch (outer) {
    trace = trace + ":4:" + outer.message;
  } finally {
    trace = trace + ":5";
  }
  console.log(trace);
}

function returnWithFinally(): number {
  let x = 10;
  try {
    return x + 5;
  } finally {
    x = 99;
    console.log("fin-after-return");
  }
}

function finallyOverridesReturn(): number {
  try {
    return 1;
  } finally {
    return 2;
  }
}

function finallyOverridesThrow(): number {
  try {
    throw new Error("suppressed");
  } finally {
    return 42;
  }
}

function finallyThrowOverridesReturn(): number {
  try {
    return 7;
  } finally {
    throw new Error("from-finally");
  }
}

function loopControlAcrossTry(): void {
  let sum = 0;
  for (let i = 0; i < 6; i = i + 1) {
    try {
      if (i === 2) {
        continue;
      }
      if (i === 5) {
        break;
      }
      sum = sum + i;
    } finally {
      sum = sum + 100;
    }
  }
  console.log(sum);

  let outerHits = 0;
  outer: for (let i = 0; i < 3; i = i + 1) {
    for (let j = 0; j < 3; j = j + 1) {
      try {
        if (i === 1 && j === 1) {
          break outer;
        }
        outerHits = outerHits + 1;
      } finally {
        outerHits = outerHits + 10;
      }
    }
  }
  console.log(outerHits);
}

function run(): void {
  testBasic();
  testTryCatchFinally();
  testBindinglessCatch();
  testNestedRethrow();
  console.log(returnWithFinally());
  console.log(finallyOverridesReturn());
  console.log(finallyOverridesThrow());
  try {
    console.log(finallyThrowOverridesReturn());
  } catch (e) {
    console.log("caught:" + e.message);
  }
  loopControlAcrossTry();
}

run();
`
	bin := buildInlineSource(t, root, h, "s71-errors", src)
	stdout, stderr, code := runBinaryFull(t, bin, nil)
	if code != 0 {
		t.Fatalf("s71-errors 退出状态 %d，stderr=%s", code, stderr)
	}
	want := strings.Join([]string{
		"Error",
		"hello",
		"true",
		"true",
		"false",
		"true",
		"AB:Error:depth-zero:C",
		"true",
		"12:inner:3:4:inner:5",
		"fin-after-return",
		"15",
		"2",
		"42",
		"caught:from-finally",
		"608",
		"54",
	}, "\n") + "\n"
	if stdout != want {
		t.Fatalf("输出不符：\ngot:\n%s\nwant:\n%s", stdout, want)
	}

	// 若本机安装了 Node.js，再做一次实时差分对照。
	if node, err := exec.LookPath("node"); err == nil {
		dir := t.TempDir()
		f := filepath.Join(dir, "diff.ts")
		if err := os.WriteFile(f, []byte(src), 0o600); err != nil {
			t.Fatalf("写入差分文件失败：%v", err)
		}
		nodeOut := runNode(t, node, f)
		if nodeOut != stdout {
			t.Fatalf("与 Node.js 输出不一致：\ntynel:\n%s\nnode:\n%s", stdout, nodeOut)
		}
	}
}

// TestS71ErrorStackAndUncaughtExit8 验证 Error.stack 包含调用帧且未捕获异常
// 打印格式化堆栈至 stderr 并严格以退出码 8 终止。
func TestS71ErrorStackAndUncaughtExit8(t *testing.T) {
	root := repoRoot(t)
	h := ensureHost(t, root)

	stackSrc := `
function innerBoom(): Error {
  return new Error("stack-check");
}
function run(): void {
  const e = innerBoom();
  console.log(e.stack);
}
run();
`
	stackBin := buildInlineSource(t, root, h, "s71-stack", stackSrc)
	stdout, stderr, code := runBinaryFull(t, stackBin, nil)
	if code != 0 {
		t.Fatalf("s71-stack 退出 %d，stderr=%s", code, stderr)
	}
	if !strings.HasPrefix(stdout, "Error: stack-check\n") || !strings.Contains(stdout, "innerBoom") {
		t.Fatalf("Error.stack 格式不符：\n%s", stdout)
	}

	uncaughtSrc := `
function triggerFailure(): void {
  throw new Error("fatal-uncaught");
}
function run(): void {
  triggerFailure();
}
run();
`
	uncaughtBin := buildInlineSource(t, root, h, "s71-uncaught", uncaughtSrc)
	stdout, stderr, code = runBinaryFull(t, uncaughtBin, nil)
	if code != 8 {
		t.Fatalf("未捕获 Error 退出码为 %d，期望 8；stdout=%q stderr=%q", code, stdout, stderr)
	}
	if stdout != "" {
		t.Fatalf("未捕获 Error 不应污染 stdout，实际 %q", stdout)
	}
	if !strings.Contains(stderr, "Uncaught Error: fatal-uncaught") || !strings.Contains(stderr, "triggerFailure") {
		t.Fatalf("未捕获 Error 的 stderr 缺少关键信息：\n%s", stderr)
	}
}

// TestS71DataErrorNotCaughtByTryCatch 验证数据错误（数组越界，退出码 6）
// 不会被语言级 try/catch 捕获，保持退出码 6 与 8 的严格隔离。
func TestS71DataErrorNotCaughtByTryCatch(t *testing.T) {
	root := repoRoot(t)
	h := ensureHost(t, root)

	src := `
function run(): void {
  const arr: number[] = [1, 2, 3];
  try {
    console.log(arr[10]);
  } catch (e) {
    console.log("SHOULD_NOT_CATCH:" + e.message);
  }
}
run();
`
	bin := buildInlineSource(t, root, h, "s71-data-error-isolation", src)
	stdout, stderr, code := runBinaryFull(t, bin, nil)
	if code != 6 {
		t.Fatalf("数组越界在 try/catch 内退出码为 %d，期望 6；stdout=%q stderr=%q", code, stdout, stderr)
	}
	if strings.Contains(stdout, "SHOULD_NOT_CATCH") {
		t.Fatalf("try/catch 错误地吞没了数据错误：stdout=%q", stdout)
	}
}

// TestS71CapabilityRejectsNonErrorThrow 验证 S7.1 负向边界：throw 非 Error 值报 cap.throw-non-error。
func TestS71CapabilityRejectsNonErrorThrow(t *testing.T) {
	root := repoRoot(t)
	h := ensureHost(t, root)

	cases := []struct {
		name string
		src  string
		want string
	}{
		{"throw-string", `function run(): void { throw "bad"; } run();`, "cap.throw-non-error"},
		{"throw-number", `function run(): void { throw 123; } run();`, "cap.throw-non-error"},
		{"throw-object", `function run(): void { throw { message: "x" }; } run();`, "cap.throw-non-error"},
		{"catch-any", `function run(): void { try { throw new Error("a"); } catch (e: any) { console.log(1); } } run();`, "cap.any"},
		{"catch-unknown", `function run(): void { try { throw new Error("a"); } catch (e: unknown) { console.log(1); } } run();`, "cap.bad-type"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			f := filepath.Join(dir, tc.name+".ts")
			if err := os.WriteFile(f, []byte(tc.src), 0o600); err != nil {
				t.Fatalf("写入源码失败：%v", err)
			}
			res, err := h.Analyze(f, "check", toolchain.Exec{})
			if err != nil {
				t.Fatalf("前端失败：%v", err)
			}
			if res.ExitCode() != 3 {
				t.Fatalf("期望能力拒绝退出 3，实际 %d：diag=%+v cap=%+v", res.ExitCode(), res.Diagnostics, res.Capability)
			}
			found := false
			for _, item := range res.Capability {
				if item.Code == tc.want {
					found = true
					break
				}
			}
			if !found {
				t.Fatalf("期望能力码 %s，实际 %+v", tc.want, res.Capability)
			}
		})
	}
}

// TestS71GCVisibleErrors 在激进 GC（GOGC=1 GOMAXPROCS=1）下反复抛出与捕获 Error，
// 验证 *tynelError、UTF-16 字符串与闭包捕获槽位均对 Go GC 完全可见。
func TestS71GCVisibleErrors(t *testing.T) {
	root := repoRoot(t)
	h := ensureHost(t, root)

	src := `
function step(i: number): number {
  if (i % 2 === 0) {
    throw new Error(` + "`err-${i}`" + `);
  }
  return i;
}

function run(): void {
  let total = 0;
  for (let i = 0; i < 200; i = i + 1) {
    try {
      total = total + step(i);
    } catch (e) {
      total = total + e.message.length + e.name.length;
    } finally {
      total = total + 1;
    }
  }
  console.log(total);
}

run();
`
	bin := buildInlineSource(t, root, h, "s71-gc-errors", src)
	stdout, stderr, code := runBinaryFull(t, bin, []string{"GOGC=1", "GOMAXPROCS=1"})
	if code != 0 {
		t.Fatalf("GOGC=1 异常压力测试退出 %d，stderr=%s", code, stderr)
	}
	// 奇数 1,3,...,199 共 100 个，和为 10000；
	// 偶数 0,2,...,198 共 100 个：
	//   0..8 (5个): len("err-X")=5 -> 5*5 = 25
	//   10..98 (45个): len("err-XX")=6 -> 45*6 = 270
	//   100..198 (50个): len("err-XXX")=7 -> 50*7 = 350
	//   e.name.length = 5 * 100 = 500
	// finally: +1 * 200 = 200
	// 总计 = 10000 + 25 + 270 + 350 + 500 + 200 = 11345
	const want = "11345\n"
	if stdout != want {
		t.Fatalf("GOGC=1 输出 %q，期望 %q", stdout, want)
	}
}

func buildMultiModuleCLI(t *testing.T, root, projectDir, entryRel, outName string) string {
	t.Helper()
	cli := tynelBin(root)
	outPath := filepath.Join(t.TempDir(), toolchain.HostBinaryRelPath(outName))
	cmd := exec.Command(cli, "build", "--root", projectDir, entryRel, "-o", outPath)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("tynel build %s 失败：%v\n%s", entryRel, err, string(out))
	}
	return outPath
}

func assertNoInternalGoLeak(t *testing.T, label, text string) {
	t.Helper()
	forbidden := []string{
		"/runtime/",
		".go:",
		"<autogenerated>",
		"m0$",
		"m1$",
		"m2$",
		"sort.",
		"_tynel_coll_",
		"tynelError",
	}
	for _, bad := range forbidden {
		if strings.Contains(text, bad) {
			t.Fatalf("%s 泄漏了内部 Go/编译符号 %q：\n%s", label, bad, text)
		}
	}
}

// TestS72BuiltinErrorSubtypesAndSwitch 验证内置 Error 子类构造、按 e.name 分类与 Node.js 差分。
func TestS72BuiltinErrorSubtypesAndSwitch(t *testing.T) {
	root := repoRoot(t)
	h := ensureHost(t, root)

	src := `
function throwByCode(code: number): void {
  if (code === 1) {
    throw new TypeError("expected string");
  }
  if (code === 2) {
    throw new RangeError("index out of range");
  }
  if (code === 3) {
    throw new SyntaxError("unexpected token");
  }
  if (code === 4) {
    throw new ReferenceError("missing ref");
  }
  throw new TypeError();
}

function classify(code: number): string {
  try {
    throwByCode(code);
    return "ok";
  } catch (e) {
    switch (e.name) {
      case "TypeError":
        return "T:" + e.message;
      case "RangeError":
        return "R:" + e.message;
      case "SyntaxError":
        return "S:" + e.message;
      case "ReferenceError":
        return "F:" + e.message;
      default:
        return "OTHER:" + e.name;
    }
  }
}

function run(): void {
  console.log(classify(1));
  console.log(classify(2));
  console.log(classify(3));
  console.log(classify(4));
  console.log(classify(5));
}

run();
`
	bin := buildInlineSource(t, root, h, "s72-subtypes", src)
	stdout, stderr, code := runBinaryFull(t, bin, nil)
	if code != 0 {
		t.Fatalf("s72-subtypes 退出 %d，stderr=%s", code, stderr)
	}
	want := "T:expected string\nR:index out of range\nS:unexpected token\nF:missing ref\nT:\n"
	if stdout != want {
		t.Fatalf("输出不符：\ngot:\n%s\nwant:\n%s", stdout, want)
	}
	if node, err := exec.LookPath("node"); err == nil {
		f := filepath.Join(t.TempDir(), "subtypes.ts")
		if err := os.WriteFile(f, []byte(src), 0o600); err != nil {
			t.Fatalf("写入差分文件失败：%v", err)
		}
		if nodeOut := runNode(t, node, f); nodeOut != stdout {
			t.Fatalf("与 Node.js 输出不一致：\ntynel:\n%s\nnode:\n%s", stdout, nodeOut)
		}
	}
}

// TestS72CrossModuleClosureAndListSortUnwinding 验证 3 层跨模块调用链、词法闭包与 listSort 比较器展开。
func TestS72CrossModuleClosureAndListSortUnwinding(t *testing.T) {
	root := repoRoot(t)
	proj := t.TempDir()
	subDir := filepath.Join(proj, "sub")
	if err := os.MkdirAll(subDir, 0o755); err != nil {
		t.Fatalf("创建子目录失败：%v", err)
	}

	leafTS := `
export function leafThrow(msg: string): number {
  throw new RangeError(msg);
}

export function leafInvoke(cb: () => void): void {
  cb();
}
`
	midTS := `
import { leafThrow, leafInvoke } from "./leaf.ts";
import { listFromArray, listSort } from "@tynel/collections";

export function midChain(msg: string): number {
  return leafThrow(msg);
}

export function midInvoke(cb: () => void): void {
  leafInvoke(cb);
}

export function midSortAbort(xs: number[]): void {
  const list = listFromArray<number>(xs);
  listSort<number>(list, (a: number, b: number): number => {
    if (a === 99 || b === 99) {
      throw new TypeError("abort-element");
    }
    return a - b;
  });
}
`
	mainTS := `
import { midChain, midInvoke, midSortAbort } from "./sub/mid.ts";

function run(): void {
  let stack1 = "";
  try {
    midChain("deep-cross-mod");
  } catch (e) {
    console.log(e.name + ":" + e.message);
    stack1 = e.stack;
    const readErr = (): string => e.name + "/" + e.message;
    console.log(readErr());
  }
  console.log("STACK1_BEGIN");
  console.log(stack1);
  console.log("STACK1_END");

  let counter = 10;
  const mutator = (): void => {
    counter = counter + 5;
    throw new SyntaxError("from-closure");
  };
  try {
    midInvoke(mutator);
  } catch (e) {
    console.log(e.name + ":" + e.message);
    console.log(counter);
  }

  let stack3 = "";
  try {
    midSortAbort([5, 99, 1, 3]);
  } catch (e) {
    console.log(e.name + ":" + e.message);
    stack3 = e.stack;
  }
  console.log("STACK3_BEGIN");
  console.log(stack3);
  console.log("STACK3_END");
}

run();
`
	if err := os.WriteFile(filepath.Join(subDir, "leaf.ts"), []byte(leafTS), 0o600); err != nil {
		t.Fatalf("写入 leaf.ts 失败：%v", err)
	}
	if err := os.WriteFile(filepath.Join(subDir, "mid.ts"), []byte(midTS), 0o600); err != nil {
		t.Fatalf("写入 mid.ts 失败：%v", err)
	}
	if err := os.WriteFile(filepath.Join(proj, "main.ts"), []byte(mainTS), 0o600); err != nil {
		t.Fatalf("写入 main.ts 失败：%v", err)
	}

	bin := buildMultiModuleCLI(t, root, proj, "main.ts", "s72-cross-mod")
	stdout, stderr, code := runBinaryFull(t, bin, nil)
	if code != 0 {
		t.Fatalf("s72-cross-mod 退出 %d，stderr=%s", code, stderr)
	}
	for _, wantSub := range []string{
		"RangeError:deep-cross-mod",
		"RangeError/deep-cross-mod",
		"SyntaxError:from-closure\n15",
		"TypeError:abort-element",
		"at leafThrow (sub/leaf.ts:3)",
		"at midChain (sub/mid.ts:6)",
		"at run (main.ts:",
	} {
		if !strings.Contains(stdout, wantSub) {
			t.Fatalf("跨模块展开输出缺少 %q：\n%s", wantSub, stdout)
		}
	}
	assertNoInternalGoLeak(t, "s72-cross-mod stdout", stdout)
}

// TestS72UncaughtCrossModuleNoGoLeak 验证未捕获跨模块异常退出码为 8 且无内部 Go 符号泄漏。
func TestS72UncaughtCrossModuleNoGoLeak(t *testing.T) {
	root := repoRoot(t)
	proj := t.TempDir()
	subDir := filepath.Join(proj, "sub")
	if err := os.MkdirAll(subDir, 0o755); err != nil {
		t.Fatalf("创建子目录失败：%v", err)
	}

	leafTS := `
export function leafCrash(): void {
  throw new SyntaxError("unexpected-eof");
}
`
	midTS := `
import { leafCrash } from "./leaf.ts";
export function midEntry(): void {
  leafCrash();
}
`
	mainTS := `
import { midEntry } from "./sub/mid.ts";
function run(): void {
  midEntry();
}
run();
`
	if err := os.WriteFile(filepath.Join(subDir, "leaf.ts"), []byte(leafTS), 0o600); err != nil {
		t.Fatalf("写入 leaf.ts 失败：%v", err)
	}
	if err := os.WriteFile(filepath.Join(subDir, "mid.ts"), []byte(midTS), 0o600); err != nil {
		t.Fatalf("写入 mid.ts 失败：%v", err)
	}
	if err := os.WriteFile(filepath.Join(proj, "main.ts"), []byte(mainTS), 0o600); err != nil {
		t.Fatalf("写入 main.ts 失败：%v", err)
	}

	bin := buildMultiModuleCLI(t, root, proj, "main.ts", "s72-uncaught-mod")
	stdout, stderr, code := runBinaryFull(t, bin, nil)
	if code != 8 {
		t.Fatalf("未捕获跨模块异常退出码为 %d，期望 8；stdout=%q stderr=%q", code, stdout, stderr)
	}
	if stdout != "" {
		t.Fatalf("未捕获异常不应写入 stdout：%q", stdout)
	}
	for _, wantSub := range []string{
		"Uncaught SyntaxError: unexpected-eof",
		"at leafCrash (sub/leaf.ts:3)",
		"at midEntry (sub/mid.ts:4)",
		"at run (main.ts:4)",
	} {
		if !strings.Contains(stderr, wantSub) {
			t.Fatalf("未捕获跨模块异常 stderr 缺少 %q：\n%s", wantSub, stderr)
		}
	}
	assertNoInternalGoLeak(t, "s72-uncaught-mod stderr", stderr)
}

// TestS72FinallyThrowOverridesAllAndGCStress 验证 finally throw 覆盖与 GOGC=1 高频跨闭包压测。
func TestS72FinallyThrowOverridesAllAndGCStress(t *testing.T) {
	root := repoRoot(t)
	h := ensureHost(t, root)

	src := `
function overrideTryThrow(): void {
  try {
    throw new TypeError("orig");
  } finally {
    throw new RangeError("fin-over-try");
  }
}

function overrideCatchThrow(): void {
  try {
    throw new TypeError("t1");
  } catch (e) {
    throw new SyntaxError("c1:" + e.message);
  } finally {
    throw new ReferenceError("fin-over-catch");
  }
}

function overrideLoopBreak(): void {
  for (let i = 0; i < 3; i = i + 1) {
    try {
      break;
    } finally {
      throw new RangeError("fin-over-break");
    }
  }
}

function run(): void {
  try { overrideTryThrow(); } catch (e) { console.log(e.name + ":" + e.message); }
  try { overrideCatchThrow(); } catch (e) { console.log(e.name + ":" + e.message); }
  try { overrideLoopBreak(); } catch (e) { console.log(e.name + ":" + e.message); }

  let acc = 0;
  const invoke = (fn: () => void): void => { fn(); };
  for (let i = 0; i < 10000; i = i + 1) {
    try {
      invoke((): void => {
        if (i % 2 === 0) {
          throw new TypeError("even");
        }
        throw new RangeError("odd");
      });
    } catch (e) {
      acc = acc + e.name.length + e.message.length;
    }
  }
  console.log(acc);
}

run();
`
	bin := buildInlineSource(t, root, h, "s72-finally-gc", src)
	stdout, stderr, code := runBinaryFull(t, bin, []string{"GOGC=1", "GOMAXPROCS=1"})
	if code != 0 {
		t.Fatalf("s72-finally-gc 退出 %d，stderr=%s", code, stderr)
	}
	want := "RangeError:fin-over-try\nReferenceError:fin-over-catch\nRangeError:fin-over-break\n130000\n"
	if stdout != want {
		t.Fatalf("输出不符：\ngot:\n%s\nwant:\n%s", stdout, want)
	}
	if node, err := exec.LookPath("node"); err == nil {
		f := filepath.Join(t.TempDir(), "finally-gc.ts")
		if err := os.WriteFile(f, []byte(src), 0o600); err != nil {
			t.Fatalf("写入差分文件失败：%v", err)
		}
		if nodeOut := runNode(t, node, f); nodeOut != stdout {
			t.Fatalf("与 Node.js 输出不一致：\ntynel:\n%s\nnode:\n%s", stdout, nodeOut)
		}
	}
}

// TestS72UnsupportedNewConstructorRejected 验证非内置 Error 子类的 new 构造器仍被拒绝。
func TestS72UnsupportedNewConstructorRejected(t *testing.T) {
	root := repoRoot(t)
	h := ensureHost(t, root)
	f := filepath.Join(t.TempDir(), "bad-new.ts")
	src := `function run(): void { const d = new Date(); console.log(d); } run();`
	if err := os.WriteFile(f, []byte(src), 0o600); err != nil {
		t.Fatalf("写入源码失败：%v", err)
	}
	res, err := h.Analyze(f, "check", toolchain.Exec{})
	if err != nil {
		t.Fatalf("前端失败：%v", err)
	}
	if res.ExitCode() != 3 {
		t.Fatalf("期望能力拒绝退出 3，实际 %d：diag=%+v cap=%+v", res.ExitCode(), res.Diagnostics, res.Capability)
	}
}
