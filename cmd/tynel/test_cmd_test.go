package main

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Mahoo12138/tynel/compiler/diagnostic"
	"github.com/Mahoo12138/tynel/internal/testrunner"
)

func TestNativeTestRunnerCrossPkgCacheFilterIsolationAndTimeout(t *testing.T) {
	_ = realRepoRoot(t)
	parent := t.TempDir()
	appDir := filepath.Join(parent, "calc-app")
	libDir := filepath.Join(parent, "calc-lib")

	writeSource(t, filepath.Join(libDir, "tynel.json"), `{
  "schemaVersion": 1,
  "name": "@acme/calc",
  "version": "1.0.0",
  "exports": {
    ".": "src/calc.ts"
  }
}
`)
	writeSource(t, filepath.Join(libDir, "src", "calc.ts"),
		"export function add(a: number, b: number): number {\n  return a + b;\n}\n"+
			"export function greet(name: string): string {\n  return \"hi, \" + name;\n}\n")

	writeSource(t, filepath.Join(appDir, "tynel.json"), `{
  "schemaVersion": 1,
  "name": "calc-app",
  "version": "0.1.0",
  "entry": "src/main.ts",
  "dependencies": {
    "@acme/calc": {
      "version": "^1.0.0",
      "path": "../calc-lib"
    }
  }
}
`)
	writeSource(t, filepath.Join(appDir, "src", "main.ts"), "import { add } from \"@acme/calc\";\nconsole.log(add(1, 2));\n")
	writeSource(t, filepath.Join(appDir, "tests", "calc.test.ts"), `import {
  assert,
  assertApprox,
  assertEqualBool,
  assertEqualNumber,
  assertEqualString,
  assertFalse,
  assertNotEqualNumber,
  assertNotEqualString,
  assertTrue
} from "@tynel/test";
import { add, greet } from "@acme/calc";

export function testMathAssertions(): void {
  assert(add(2, 3) === 5, "2 + 3 must be 5");
  assertTrue(add(1, 1) === 2);
  assertFalse(add(1, 1) === 3);
  assertEqualNumber(add(10, 32), 42);
  assertNotEqualNumber(add(1, 2), 99);
  assertApprox(0.1 + 0.2, 0.3, 0.000001);
}

export function testStringAndBoolAssertions(): void {
  assertEqualString(greet("世界😀"), "hi, 世界😀");
  assertNotEqualString(greet("a"), "hi, b");
  assertEqualBool(true, true);
}
`)

	var stdout, stderr bytes.Buffer
	if code := run([]string{"pkg", "lock", "--root", appDir}, &stdout, &stderr); code != 0 {
		t.Fatalf("pkg lock 失败：%s", stderr.String())
	}

	// 1. 首次运行全部测试（编译并写入缓存）。
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"test", "--root", appDir, "--json"}, &stdout, &stderr); code != 0 {
		t.Fatalf("首次 tynel test 失败（退出 %d）：stderr=%s stdout=%s", code, stderr.String(), stdout.String())
	}
	var rep1 testrunner.Report
	if err := json.Unmarshal(stdout.Bytes(), &rep1); err != nil {
		t.Fatalf("解析 JSON 测试报告失败：%v\n%s", err, stdout.String())
	}
	if rep1.Summary.TotalCases != 2 || rep1.Summary.Passed != 2 || rep1.Summary.Failed != 0 {
		t.Fatalf("首次测试统计异常：%+v", rep1.Summary)
	}

	// 2. 第二次运行相同输入，必须直接命中测试套件二进制缓存（cachedFiles == 1）。
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"test", "--root", appDir, "--json"}, &stdout, &stderr); code != 0 {
		t.Fatalf("二次 tynel test 失败（退出 %d）：%s", code, stderr.String())
	}
	var rep2 testrunner.Report
	if err := json.Unmarshal(stdout.Bytes(), &rep2); err != nil {
		t.Fatal(err)
	}
	if rep2.Summary.CachedFiles != 1 || !rep2.Suites[0].Cached {
		t.Fatalf("二次相同测试应命中二进制缓存：%+v", rep2)
	}

	// 3. --filter 精确运行单个用例，空匹配返回退出 2。
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"test", "--root", appDir, "--filter", "StringAndBool", "--json"}, &stdout, &stderr); code != 0 {
		t.Fatalf("--filter 测试失败：%s", stderr.String())
	}
	var repFiltered testrunner.Report
	if err := json.Unmarshal(stdout.Bytes(), &repFiltered); err != nil {
		t.Fatal(err)
	}
	if repFiltered.Summary.TotalCases != 1 || repFiltered.Suites[0].Cases[0].Name != "testStringAndBoolAssertions" {
		t.Fatalf("--filter 结果异常：%+v", repFiltered)
	}

	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"test", "--root", appDir, "--filter", "DoesNotExist"}, &stdout, &stderr); code != diagnostic.ExitUsage {
		t.Fatalf("空匹配 --filter 应退出 2，实际 %d", code)
	}

	// 4. 故障隔离与退出码分类：同一文件含断言失败（7）、数组越界数据错误（6）和后续正常用例（0）。
	isoDir := t.TempDir()
	isoFile := filepath.Join(isoDir, "isolation.test.ts")
	writeSource(t, isoFile, `import { assertEqualNumber, fail } from "@tynel/test";

export function testAssertFail(): void {
  assertEqualNumber(10, 20);
}

export function testDataError(): void {
  const xs: number[] = [1, 2];
  const idx = 9;
  console.log(xs[idx]);
}

export function testExplicitFail(): void {
  fail("显式失败原因");
}

export function testStillPassesAfterFailures(): void {
  assertEqualNumber(7, 7);
}
`)
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"test", isoFile, "--json"}, &stdout, &stderr); code != diagnostic.ExitSource {
		t.Fatalf("含失败用例的测试应退出 1，实际 %d；stderr=%s", code, stderr.String())
	}
	var repIso testrunner.Report
	if err := json.Unmarshal(stdout.Bytes(), &repIso); err != nil {
		t.Fatalf("解析隔离报告失败：%v\n%s", err, stdout.String())
	}
	if repIso.Summary.TotalCases != 4 || repIso.Summary.Passed != 1 || repIso.Summary.Failed != 3 {
		t.Fatalf("隔离执行统计异常：%+v", repIso.Summary)
	}
	gotCases := repIso.Suites[0].Cases
	if gotCases[0].Status != testrunner.StatusFailed || gotCases[0].ExitCode != 7 || !strings.Contains(gotCases[0].Message, "实际 10，期望 20") {
		t.Errorf("用例 0 断言失败分类不符：%+v", gotCases[0])
	}
	if gotCases[1].Status != testrunner.StatusDataError || gotCases[1].ExitCode != 6 {
		t.Errorf("用例 1 数据错误分类不符：%+v", gotCases[1])
	}
	if gotCases[2].Status != testrunner.StatusFailed || !strings.Contains(gotCases[2].Message, "显式失败原因") {
		t.Errorf("用例 2 fail() 分类不符：%+v", gotCases[2])
	}
	if gotCases[3].Status != testrunner.StatusPassed || gotCases[3].ExitCode != 0 {
		t.Errorf("用例 3 应在前面失败后独立通过：%+v", gotCases[3])
	}

	// 5. --fail-fast 在第一个失败后立即停止。
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"test", isoFile, "--fail-fast", "--json"}, &stdout, &stderr); code != diagnostic.ExitSource {
		t.Fatalf("--fail-fast 应退出 1，实际 %d", code)
	}
	var repFast testrunner.Report
	if err := json.Unmarshal(stdout.Bytes(), &repFast); err != nil {
		t.Fatal(err)
	}
	if repFast.Summary.TotalCases != 1 {
		t.Fatalf("--fail-fast 应在首个失败后停止，实际执行了 %d 个用例", repFast.Summary.TotalCases)
	}

	// 6. --timeout 可靠强杀死循环用例。
	hangFile := filepath.Join(isoDir, "hang.test.ts")
	writeSource(t, hangFile, `export function testInfiniteLoop(): void {
  let x = 0;
  while (true) {
    x = x + 1;
  }
}
`)
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"test", hangFile, "--timeout", "150ms", "--json"}, &stdout, &stderr); code != diagnostic.ExitSource {
		t.Fatalf("超时用例应退出 1，实际 %d", code)
	}
	var repTimeout testrunner.Report
	if err := json.Unmarshal(stdout.Bytes(), &repTimeout); err != nil {
		t.Fatal(err)
	}
	if len(repTimeout.Suites) != 1 || repTimeout.Suites[0].Cases[0].Status != testrunner.StatusTimeout {
		t.Fatalf("死循环用例应标记为 timeout：%+v", repTimeout)
	}

	// 7. 负向：坏测试签名、无导出 test*、空目录与 help test。
	badSigFile := filepath.Join(isoDir, "badsig.test.ts")
	writeSource(t, badSigFile, "export function testWithParam(x: number): void {\n  console.log(x);\n}\n")
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"test", badSigFile}, &stdout, &stderr); code != diagnostic.ExitSource || !strings.Contains(stderr.String(), "test.bad-signature") {
		t.Fatalf("带参测试函数应报 test.bad-signature 退出 1，实际 code=%d stderr=%s", code, stderr.String())
	}

	noCaseFile := filepath.Join(isoDir, "nocase.test.ts")
	writeSource(t, noCaseFile, "export function helperOnly(): void {}\n")
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"test", noCaseFile}, &stdout, &stderr); code != diagnostic.ExitSource || !strings.Contains(stderr.String(), "test.no-cases") {
		t.Fatalf("无 test* 导出应报 test.no-cases 退出 1，实际 code=%d stderr=%s", code, stderr.String())
	}

	emptyDir := t.TempDir()
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"test", emptyDir}, &stdout, &stderr); code != diagnostic.ExitUsage {
		t.Fatalf("无测试文件目录应退出 2，实际 %d", code)
	}

	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"help", "test"}, &stdout, &stderr); code != 0 || !strings.Contains(stdout.String(), "--filter") {
		t.Fatalf("help test 失败：code=%d stdout=%s", code, stdout.String())
	}
}

func TestNativeTestRunnerAsyncCases(t *testing.T) {
	_ = realRepoRoot(t)
	dir := t.TempDir()
	asyncFile := filepath.Join(dir, "async_suite.test.ts")
	writeSource(t, asyncFile, `import { assertEqualNumber } from "@tynel/test";
import { sleep } from "@tynel/async";

export async function testAsyncPass(): Promise<void> {
  await sleep(10);
  const v = await Promise.resolve(42);
  assertEqualNumber(v, 42);
}

export async function testAsyncAssertFail(): Promise<void> {
  await sleep(5);
  assertEqualNumber(1, 2);
}

export async function testAsyncReject(): Promise<void> {
  await sleep(5);
  throw new Error("async-boom");
}

export function testSyncAfterAsync(): void {
  assertEqualNumber(7, 7);
}
`)

	var stdout, stderr bytes.Buffer
	if code := run([]string{"test", asyncFile, "--json"}, &stdout, &stderr); code != diagnostic.ExitSource {
		t.Fatalf("含失败用例的异步测试应退出 1，实际 %d；stderr=%s stdout=%s", code, stderr.String(), stdout.String())
	}
	var rep testrunner.Report
	if err := json.Unmarshal(stdout.Bytes(), &rep); err != nil {
		t.Fatalf("解析异步测试报告失败：%v\n%s", err, stdout.String())
	}
	if rep.Summary.TotalCases != 4 || rep.Summary.Passed != 2 || rep.Summary.Failed != 2 {
		t.Fatalf("异步测试统计异常：%+v", rep.Summary)
	}
	cases := rep.Suites[0].Cases
	if cases[0].Name != "testAsyncPass" || cases[0].Status != testrunner.StatusPassed {
		t.Errorf("testAsyncPass 应通过：%+v", cases[0])
	}
	if cases[1].Name != "testAsyncAssertFail" || cases[1].Status != testrunner.StatusFailed || cases[1].ExitCode != 7 {
		t.Errorf("testAsyncAssertFail 应因断言失败退出 7：%+v", cases[1])
	}
	if cases[2].Name != "testAsyncReject" || cases[2].ExitCode != 8 {
		t.Errorf("testAsyncReject 应因未捕获异常退出 8：%+v", cases[2])
	}
	if cases[3].Name != "testSyncAfterAsync" || cases[3].Status != testrunner.StatusPassed {
		t.Errorf("testSyncAfterAsync 应独立通过：%+v", cases[3])
	}
}
