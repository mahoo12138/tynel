package sourcetest

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Mahoo12138/tynel/compiler/nir"
	"github.com/Mahoo12138/tynel/compiler/sema"
	"github.com/Mahoo12138/tynel/compiler/source"
	"github.com/Mahoo12138/tynel/internal/build"
	"github.com/Mahoo12138/tynel/internal/toolchain"
)

func TestPhase3ADestructuringRestAndAssertionsEndToEnd(t *testing.T) {
	root := repoRoot(t)
	h := ensureHost(t, root)
	dir := t.TempDir()
	outDir := t.TempDir()

	src := `// 1. 对象剩余解构 + 函数参数解构与默认值
interface Endpoint {
  host: string;
  port?: number;
  tls: boolean;
  region: string;
}

function describeEndpoint({ host, port = 443, ...meta }: Endpoint): string {
  const proto = meta.tls ? "tls" : "plain";
  const portTag = port === 443 ? "443" : "other";
  return proto + ":" + host + ":" + portTag + ":" + meta.region;
}

function testDestructuring(): void {
  const ep: Endpoint = { host: "node-a", tls: true, region: "us-east" };
  const { host, ...restObj } = ep;
  console.log(host);
  console.log(restObj.region);
  console.log(describeEndpoint(ep));

  // 2. 定长元组剩余解构
  const triple: [number, string, boolean] = [10, "ok", true];
  const [head, ...tail] = triple;
  console.log(head);
  console.log(tail[0]);
  console.log(tail[1]);

  // 3. 动态数组解构 + 剩余元素 + 越界默认值 + 空剩余切片
  const nums: number[] = [1, 2, 3, 4, 5];
  const [first, second, ...others] = nums;
  console.log(first);
  console.log(second);
  console.log(others.length);
  console.log(others[0]);
  console.log(others[2]);

  const shortArr: number[] = [7];
  const [x = 100, y = 200, ...emptyRest] = shortArr;
  console.log(x);
  console.log(y);
  console.log(emptyRest.length);
}

// 4. 断言函数：asserts x is T 与 asserts cond
function assertString(v: string | number): asserts v is string {
  if (typeof v !== "string") {
    throw new Error("expected string");
  }
}

function assertTrue(cond: boolean, msg: string): asserts cond {
  if (!cond) {
    throw new Error(msg);
  }
}

function inspectPayload(v: string | number): number {
  assertString(v);
  return v.length;
}

function inspectNumber(v: string | number): number {
  assertTrue(typeof v === "number", "expected number");
  return v * 3;
}

function testAssertions(): void {
  console.log(inspectPayload("hello"));
  console.log(inspectNumber(14));
  let caught = "none";
  try {
    inspectPayload(99);
  } catch (e) {
    caught = e.message;
  }
  console.log(caught);
}

testDestructuring();
testAssertions();
`

	srcPath := filepath.Join(dir, "phase3a.ts")
	if err := os.WriteFile(srcPath, []byte(src), 0o600); err != nil {
		t.Fatalf("写入 phase3a.ts 失败：%v", err)
	}

	// 1. 验证前端 Facts 提取与独立 sema.Check 零报错
	factsRes, err := h.Analyze(srcPath, "facts", toolchain.Exec{})
	if err != nil {
		t.Fatalf("提取 facts 失败：%v", err)
	}
	if code := factsRes.ExitCode(); code != 0 {
		t.Fatalf("提取 facts 返回退出码 %d：diag=%+v cap=%+v", code, factsRes.Diagnostics, factsRes.Capability)
	}
	snap, err := source.Read(srcPath, source.DefaultLimits())
	if err != nil {
		t.Fatalf("读取源码快照失败：%v", err)
	}
	if findings := sema.Check(snap, factsRes.Facts); len(findings) != 0 {
		t.Fatalf("独立 sema.Check 对合法 Phase 3A 程序报错：%+v", findings)
	}

	// 2. 验证完整原生编译与运行
	buildRes, err := h.Analyze(srcPath, "build", toolchain.Exec{})
	if err != nil {
		t.Fatalf("前端 build 分析失败：%v", err)
	}
	if code := buildRes.ExitCode(); code != 0 {
		t.Fatalf("应能编译，实际退出码 %d：diag=%+v cap=%+v", code, buildRes.Diagnostics, buildRes.Capability)
	}
	if buildRes.NIR.SchemaVersion != nir.SchemaVersion {
		t.Fatalf("NIR SchemaVersion = %d，期望 %d", buildRes.NIR.SchemaVersion, nir.SchemaVersion)
	}
	data, err := nir.EncodeBytes(buildRes.NIR)
	if err != nil {
		t.Fatalf("NIR 编码失败：%v", err)
	}
	exePath := filepath.Join(outDir, "phase3a")
	record, err := build.Run(build.Options{
		Root:      root,
		InputData: data,
		Output:    toolchain.HostBinaryRelPath(exePath),
	}, toolchain.Exec{})
	if err != nil {
		t.Fatalf("原生编译失败：%v", err)
	}

	cmd := exec.Command(record.Output.Path)
	cmd.Env = []string{"GOGC=1", "GOMAXPROCS=1"}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("原生运行失败：%v\nstderr=%s", err, stderr.String())
	}

	want := strings.Join([]string{
		"node-a",
		"us-east",
		"tls:node-a:443:us-east",
		"10",
		"ok",
		"true",
		"1",
		"2",
		"3",
		"3",
		"5",
		"7",
		"200",
		"0",
		"5",
		"42",
		"expected string",
	}, "\n") + "\n"
	if got := stdout.String(); got != want {
		t.Fatalf("原生运行输出不匹配：\ngot:\n%s\nwant:\n%s", got, want)
	}
}
