package sourcetest

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Mahoo12138/tynel/compiler/capability"
	"github.com/Mahoo12138/tynel/compiler/nir"
	"github.com/Mahoo12138/tynel/compiler/sema"
	"github.com/Mahoo12138/tynel/compiler/source"
	"github.com/Mahoo12138/tynel/internal/build"
	"github.com/Mahoo12138/tynel/internal/toolchain"
)

// TestS185AsyncIteratorsAndGeneratorsEndToEnd 验证 Stage 18 S18.5 端到端异步迭代器与异步生成器：
// async function*、await + yield / yield Promise、泛型 async function*、for await...of + break + next()、
// 自定义 [Symbol.asyncIterator]() 类、async *[Symbol.asyncIterator]() 方法、yield* 委托以及 Promise<T>[]。
func TestS185AsyncIteratorsAndGeneratorsEndToEnd(t *testing.T) {
	root := repoRoot(t)
	h := ensureHost(t, root)
	dir := t.TempDir()
	outDir := t.TempDir()

	src := `export {};

async function doubleAsync(x: number): Promise<number> {
  return x * 2;
}

// 1. 顶层异步生成器函数（await + yield + yield Promise）
async function* asyncRange(start: number, end: number): AsyncGenerator<number, void, unknown> {
  for (let i = start; i < end; i++) {
    const v = await doubleAsync(i);
    yield v;
  }
}

async function* yieldPromises(): AsyncGenerator<number, void, unknown> {
  yield Promise.resolve(3);
  yield Promise.resolve(4);
}

// 2. 泛型异步生成器函数
async function* repeatAsync<T>(item: T, count: number): AsyncGenerator<T, void, unknown> {
  for (let i = 0; i < count; i++) {
    yield item;
  }
}

// 3. 手动实现静态异步迭代协议 [Symbol.asyncIterator]() + async next()
class AsyncStepIterator {
  private cur: number;
  private end: number;
  private step: number;
  constructor(start: number, end: number, step: number) {
    this.cur = start;
    this.end = end;
    this.step = step;
  }
  async next(): Promise<{ done: boolean; value: number }> {
    if (this.cur < this.end) {
      const val = await doubleAsync(this.cur);
      this.cur += this.step;
      return { done: false, value: val };
    }
    return { done: true, value: 0 };
  }
}

class AsyncStepRange {
  private start: number;
  private end: number;
  private step: number;
  constructor(start: number, end: number, step: number) {
    this.start = start;
    this.end = end;
    this.step = step;
  }
  [Symbol.asyncIterator](): AsyncStepIterator {
    return new AsyncStepIterator(this.start, this.end, this.step);
  }
}

// 4. 类异步生成器方法与 async *[Symbol.asyncIterator]()
class AsyncPairBox {
  a: string;
  b: string;
  constructor(a: string, b: string) {
    this.a = a;
    this.b = b;
  }
  async *[Symbol.asyncIterator](): AsyncGenerator<string, void, unknown> {
    yield this.a;
    yield this.b;
  }
  async *reversed(): AsyncGenerator<string, void, unknown> {
    yield this.b;
    yield this.a;
  }
}

// 5. yield* 委托异步生成器、自定义异步可迭代类、Promise<T>[] 与同步数组
async function* combinedAsync(): AsyncGenerator<number, void, unknown> {
  yield 1;
  yield* [2];
  yield* yieldPromises();
  yield* asyncRange(2, 4);
  yield* new AsyncStepRange(5, 15, 5);
  const ps: Promise<number>[] = [doubleAsync(10), Promise.resolve(5)];
  yield* ps;
}

async function runAll(): Promise<void> {
  // 测试 async generator + for await...of + break，以及独立的手动 await next()
  const g = asyncRange(5, 10);
  let sum = 0;
  for await (const x of g) {
    sum += x;
    if (x === 12) {
      break;
    }
  }
  console.log(sum); // 10 + 12 = 22

  const g2 = asyncRange(7, 10);
  const s1 = await g2.next();
  if (!s1.done) {
    console.log(s1.value); // 14
  }
  const s2 = await g2.next();
  if (!s2.done) {
    console.log(s2.value); // 16
  }
  const s3 = await g2.next();
  if (!s3.done) {
    console.log(s3.value); // 18
  }
  const s4 = await g2.next();
  console.log(s4.done); // true

  // 测试泛型异步生成器
  let words = "";
  for await (const w of repeatAsync<string>("ok", 3)) {
    words += w + ",";
  }
  console.log(words);

  // 测试自定义 [Symbol.asyncIterator]() + async next()
  let stepSum = 0;
  for await (const n of new AsyncStepRange(1, 5, 1)) {
    stepSum += n;
  }
  console.log(stepSum); // 2+4+6+8 = 20

  // 测试 async *[Symbol.asyncIterator]() 与类异步生成器方法
  const pb = new AsyncPairBox("alpha", "beta");
  for await (const v of pb) {
    console.log(v);
  }
  for await (const v of pb.reversed()) {
    console.log(v);
  }

  // 测试 for await...of 遍历 Promise<T>[] 与同步数组
  const arrPromises: Promise<number>[] = [doubleAsync(2), doubleAsync(3), Promise.resolve(10)];
  let pSum = 0;
  for await (const v of arrPromises) {
    pSum += v;
  }
  console.log(pSum); // 4 + 6 + 10 = 20

  let syncSum = 0;
  for await (const v of [1, 2, 3, 4]) {
    syncSum += v;
  }
  console.log(syncSum); // 10

  // 测试 yield* 组合委托
  let total = 0;
  for await (const v of combinedAsync()) {
    total += v;
  }
  console.log(total); // 1 + 2 + (3+4) + (4+6) + (10+20) + (20+5) = 75
}

await runAll();
`

	srcPath := filepath.Join(dir, "s185_async_iterators.ts")
	if err := os.WriteFile(srcPath, []byte(src), 0o600); err != nil {
		t.Fatalf("写入 s185_async_iterators.ts 失败：%v", err)
	}

	// 1. 验证前端 Facts 提取、独立 sema.Check 与 capability.Check 零报错
	factsRes, err := h.Analyze(srcPath, "facts", toolchain.Exec{})
	if err != nil {
		t.Fatalf("提取 facts 失败：%#v", err)
	}
	if code := factsRes.ExitCode(); code != 0 {
		t.Fatalf("提取 facts 返回退出码 %d：diag=%+v cap=%+v", code, factsRes.Diagnostics, factsRes.Capability)
	}
	snap, err := source.Read(srcPath, source.DefaultLimits())
	if err != nil {
		t.Fatalf("读取源码快照失败：%v", err)
	}
	if findings := sema.Check(snap, factsRes.Facts); len(findings) != 0 {
		t.Fatalf("独立 sema.Check 对合法 S18.5 程序报错：%+v", findings)
	}
	if capFindings, err := capability.Check(snap, factsRes.Facts); err != nil {
		t.Fatalf("capability.Check 内部错误：%v", err)
	} else if len(capFindings) != 0 {
		t.Fatalf("capability.Check 对合法 S18.5 程序报错：%+v", capFindings)
	}

	// 2. 验证完整原生编译与运行（冻结 NIR Schema 6）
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
	exePath := filepath.Join(outDir, "s185_async_iterators")
	record, err := build.Run(build.Options{
		Root:      root,
		InputData: data,
		Output:    toolchain.HostBinaryRelPath(exePath),
	}, toolchain.Exec{})
	if err != nil {
		t.Fatalf("原生编译失败：%v", err)
	}

	cmd := exec.Command(record.Output.Path)
	cmd.Env = []string{"GOGC=1", "GOMAXPROCS=2"}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("原生运行失败：%v\nstderr=%s", err, stderr.String())
	}

	want := strings.Join([]string{
		"22",
		"14",
		"16",
		"18",
		"true",
		"ok,ok,ok,",
		"20",
		"alpha",
		"beta",
		"beta",
		"alpha",
		"20",
		"10",
		"75",
	}, "\n") + "\n"
	if stdout.String() != want {
		t.Fatalf("原生输出不匹配:\ngot:\n%s\nwant:\n%s", stdout.String(), want)
	}

	// 3. 与 Node.js 做差分对照（若宿主存在 node）
	if node, err := exec.LookPath("node"); err == nil {
		f := filepath.Join(t.TempDir(), "s185.mts")
		if err := os.WriteFile(f, []byte(src), 0o600); err != nil {
			t.Fatalf("写入差分文件失败：%v", err)
		}
		if nodeOut := runNode(t, node, f); nodeOut != stdout.String() {
			t.Fatalf("与 Node.js 输出不一致：\ntynel:\n%s\nnode:\n%s", stdout.String(), nodeOut)
		}
	}
}

// TestS185AsyncIteratorRejections 验证 S18.5 负向边界在默认模式与独立 SEMA 模式下均稳定拒绝。
func TestS185AsyncIteratorRejections(t *testing.T) {
	root := repoRoot(t)
	h := ensureHost(t, root)

	// 1. for await...of 出现在非 async 函数中：TYNEL_CHECKER=sema 独立语义检查必须报 sema.invalid-await（退出码 1）
	t.Run("for-await-in-sync-function", func(t *testing.T) {
		src := `
function bad(xs: number[]): void {
  for await (const x of xs) {
    console.log(x);
  }
}
bad([1, 2]);
`
		proj := t.TempDir()
		if err := os.WriteFile(filepath.Join(proj, "bad_for_await.ts"), []byte(src), 0o600); err != nil {
			t.Fatalf("写入源码失败：%v", err)
		}
		tynel := tynelBin(root)
		cmd := exec.Command(tynel, "check", "--root", proj, "bad_for_await.ts")
		cmd.Env = append(os.Environ(), "TYNEL_CHECKER=sema")
		out, err := cmd.CombinedOutput()
		if err == nil {
			t.Fatalf("期望 TYNEL_CHECKER=sema 拒绝非 async 函数内 for await...of，实际通过：%s", string(out))
		}
		exitErr, ok := err.(*exec.ExitError)
		if !ok || exitErr.ExitCode() != 1 {
			t.Fatalf("期望源码语义错误退出码 1，实际 %v，输出：%s", err, string(out))
		}
		if !strings.Contains(string(out), "sema.invalid-await") {
			t.Fatalf("期望输出包含 sema.invalid-await，实际：%s", string(out))
		}
	})

	// 2. AsyncGenerator.next(arg) 双向传参仍按 cap.arg-count 拒绝
	t.Run("async-generator-next-with-arg", func(t *testing.T) {
		src := `
export {};
async function* gen(): AsyncGenerator<number, void, number> {
  yield 1;
}
async function run(): Promise<void> {
  const g = gen();
  await g.next(42);
}
await run();
`
		f := filepath.Join(t.TempDir(), "bad_next_arg.ts")
		if err := os.WriteFile(f, []byte(src), 0o600); err != nil {
			t.Fatalf("写入源码失败：%v", err)
		}
		res, err := h.Analyze(f, "check", toolchain.Exec{})
		if err != nil {
			t.Fatalf("前端失败：%v", err)
		}
		if res.ExitCode() != 3 {
			t.Fatalf("期望能力拒绝退出码 3，实际 %d：diag=%+v cap=%+v", res.ExitCode(), res.Diagnostics, res.Capability)
		}
		found := false
		for _, item := range res.Capability {
			if item.Code == "cap.arg-count" {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("期望能力码 cap.arg-count，实际 %+v", res.Capability)
		}
	})

	// 3. 在同步函数中调用 AsyncGenerator.next() 被拒绝
	t.Run("async-generator-next-in-sync-fn", func(t *testing.T) {
		src := `
async function* gen(): AsyncGenerator<number, void, unknown> {
  yield 1;
}
function bad(): void {
  const g = gen();
  g.next();
}
bad();
`
		f := filepath.Join(t.TempDir(), "bad_sync_next.ts")
		if err := os.WriteFile(f, []byte(src), 0o600); err != nil {
			t.Fatalf("写入源码失败：%v", err)
		}
		res, err := h.Analyze(f, "check", toolchain.Exec{})
		if err != nil {
			t.Fatalf("前端失败：%v", err)
		}
		if res.ExitCode() != 3 {
			t.Fatalf("期望能力拒绝退出码 3，实际 %d：diag=%+v cap=%+v", res.ExitCode(), res.Diagnostics, res.Capability)
		}
	})
}
