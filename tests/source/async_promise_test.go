package sourcetest

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Mahoo12138/tynel/internal/toolchain"
)

// TestS81AsyncAwaitBasicAndNested 验证 S8.1 基础 async/await、嵌套 async 调用、
// async 箭头闭包、class async 与 static async 方法以及顶层 await，并与 Node.js 做差分对照。
func TestS81AsyncAwaitBasicAndNested(t *testing.T) {
	root := repoRoot(t)
	h := ensureHost(t, root)

	src := `
export {};

async function doubleAsync(x: number): Promise<number> {
  return x * 2;
}

async function addChain(a: number, b: number): Promise<number> {
  const x = await doubleAsync(a);
  const y = await doubleAsync(b);
  return x + y;
}

async function passthroughPromise(x: number): Promise<number> {
  return doubleAsync(x + 1);
}

async function logVoid(label: string): Promise<void> {
  const v = await doubleAsync(3);
  console.log(label + ":" + ` + "`${v}`" + `);
}

class Counter {
  base: number;
  constructor(base: number) {
    this.base = base;
  }
  async add(delta: number): Promise<number> {
    const d = await doubleAsync(delta);
    this.base = this.base + d;
    return this.base;
  }
  static async makeAndAdd(init: number, delta: number): Promise<number> {
    const c = new Counter(init);
    return await c.add(delta);
  }
}

async function run(): Promise<void> {
  console.log(await doubleAsync(21));
  console.log(await addChain(3, 4));
  console.log(await passthroughPromise(9));
  await logVoid("void");

  // await 非 Promise 值直接透传
  const plain = await 77;
  console.log(plain);

  // async 箭头闭包捕获外层变量
  let factor = 5;
  const mulAsync = async (n: number): Promise<number> => {
    const d = await doubleAsync(n);
    return d * factor;
  };
  console.log(await mulAsync(3));
  factor = 10;
  console.log(await mulAsync(3));

  // class async 实例方法与 static async 方法
  const c = new Counter(10);
  console.log(await c.add(4));
  console.log(await c.add(1));
  console.log(await Counter.makeAndAdd(100, 5));
}

await run();
`
	bin := buildInlineSource(t, root, h, "s81-async-basic", src)
	stdout, stderr, code := runBinaryFull(t, bin, nil)
	if code != 0 {
		t.Fatalf("s81-async-basic 退出 %d，stderr=%s", code, stderr)
	}
	want := strings.Join([]string{
		"42",
		"14",
		"20",
		"void:6",
		"77",
		"30",
		"60",
		"18",
		"20",
		"110",
	}, "\n") + "\n"
	if stdout != want {
		t.Fatalf("输出不符：\ngot:\n%s\nwant:\n%s", stdout, want)
	}

	if node, err := exec.LookPath("node"); err == nil {
		f := filepath.Join(t.TempDir(), "s81-basic.mts")
		if err := os.WriteFile(f, []byte(src), 0o600); err != nil {
			t.Fatalf("写入差分文件失败：%v", err)
		}
		if nodeOut := runNode(t, node, f); nodeOut != stdout {
			t.Fatalf("与 Node.js 输出不一致：\ntynel:\n%s\nnode:\n%s", stdout, nodeOut)
		}
	}
}

// TestS81AsyncErrorPropagationAndUncaught 验证 async 内 throw / Promise.reject 经 await 传播到
// try/catch/finally（含 Error 子类），以及未捕获 rejection 严格以退出码 8 终止。
func TestS81AsyncErrorPropagationAndUncaught(t *testing.T) {
	root := repoRoot(t)
	h := ensureHost(t, root)

	src := `
export {};

class DomainError extends Error {
  code: number;
  constructor(msg: string, code: number) {
    super(msg);
    this.name = "DomainError";
    this.code = code;
  }
}

async function failThrow(msg: string): Promise<number> {
  throw new TypeError(msg);
}

async function failDomain(msg: string, code: number): Promise<number> {
  throw new DomainError(msg, code);
}

async function failReject(): Promise<number> {
  return Promise.reject(new RangeError("rejected-range"));
}

async function run(): Promise<void> {
  let trace = "";
  try {
    trace = trace + "1";
    await failThrow("async-boom");
    trace = trace + "X";
  } catch (e) {
    trace = trace + ":2:" + e.name + ":" + e.message;
  } finally {
    trace = trace + ":3";
  }
  console.log(trace);

  try {
    await failDomain("bad-input", 422);
  } catch (e) {
    if (e instanceof DomainError) {
      console.log(e.name + ":" + e.message + ":" + ` + "`${e.code}`" + `);
    }
  }

  try {
    await failReject();
  } catch (e) {
    console.log(e.name + ":" + e.message);
  }
}

await run();
`
	bin := buildInlineSource(t, root, h, "s81-async-errors", src)
	stdout, stderr, code := runBinaryFull(t, bin, nil)
	if code != 0 {
		t.Fatalf("s81-async-errors 退出 %d，stderr=%s", code, stderr)
	}
	want := strings.Join([]string{
		"1:2:TypeError:async-boom:3",
		"DomainError:bad-input:422",
		"RangeError:rejected-range",
	}, "\n") + "\n"
	if stdout != want {
		t.Fatalf("输出不符：\ngot:\n%s\nwant:\n%s", stdout, want)
	}

	uncaughtSrc := `
export {};

async function crashAsync(): Promise<void> {
  throw new Error("uncaught-async-failure");
}

await crashAsync();
`
	uncaughtBin := buildInlineSource(t, root, h, "s81-async-uncaught", uncaughtSrc)
	stdout, stderr, code = runBinaryFull(t, uncaughtBin, nil)
	if code != 8 {
		t.Fatalf("未捕获 async rejection 退出码为 %d，期望 8；stdout=%q stderr=%q", code, stdout, stderr)
	}
	if stdout != "" {
		t.Fatalf("未捕获 rejection 不应输出 stdout：%q", stdout)
	}
	if !strings.Contains(stderr, "Uncaught Error: uncaught-async-failure") {
		t.Fatalf("stderr 缺少未捕获错误信息：\n%s", stderr)
	}
}

// TestS81PromiseCombinators 验证 Promise.resolve / reject / all / race / allSettled 语义。
func TestS81PromiseCombinators(t *testing.T) {
	root := repoRoot(t)
	h := ensureHost(t, root)

	src := `
export {};

async function compute(n: number): Promise<number> {
  return n * 10;
}

async function maybeFail(n: number): Promise<number> {
  if (n < 0) {
    throw new RangeError("neg:" + ` + "`${n}`" + `);
  }
  return n * 2;
}

async function run(): Promise<void> {
  const r1 = await Promise.resolve(123);
  console.log(r1);
  await Promise.resolve();
  console.log("resolved-void");

  // Promise.all 成功路径保序返回
  const allTasks: Promise<number>[] = [compute(1), compute(2), compute(3), Promise.resolve(40)];
  const allRes = await Promise.all(allTasks);
  console.log(allRes.length);
  console.log(allRes[0]);
  console.log(allRes[1]);
  console.log(allRes[2]);
  console.log(allRes[3]);

  // Promise.all 失败路径传播错误
  try {
    const failTasks: Promise<number>[] = [maybeFail(1), maybeFail(-5), maybeFail(2)];
    await Promise.all(failTasks);
    console.log("UNREACHABLE");
  } catch (e) {
    console.log(e.name + ":" + e.message);
  }

  // Promise.race 单个已落定 Promise 确定性返回
  const raceTasks: Promise<number>[] = [Promise.resolve(99)];
  const raceVal = await Promise.race(raceTasks);
  console.log(raceVal);

  // Promise.allSettled 返回全部 fulfilled / rejected 结果
  const settledTasks: Promise<number>[] = [maybeFail(5), maybeFail(-2), Promise.resolve(7)];
  const settled = await Promise.allSettled(settledTasks);
  console.log(settled.length);
  for (let i = 0; i < settled.length; i = i + 1) {
    const item = settled[i];
    if (item.status === "fulfilled") {
      console.log("ok:" + ` + "`${item.value}`" + `);
    } else {
      console.log("err:" + item.reason.name + ":" + item.reason.message);
    }
  }
}

await run();
`
	bin := buildInlineSource(t, root, h, "s81-combinators", src)
	stdout, stderr, code := runBinaryFull(t, bin, nil)
	if code != 0 {
		t.Fatalf("s81-combinators 退出 %d，stderr=%s", code, stderr)
	}
	want := strings.Join([]string{
		"123",
		"resolved-void",
		"4",
		"10",
		"20",
		"30",
		"40",
		"RangeError:neg:-5",
		"99",
		"3",
		"ok:10",
		"err:RangeError:neg:-2",
		"ok:7",
	}, "\n") + "\n"
	if stdout != want {
		t.Fatalf("输出不符：\ngot:\n%s\nwant:\n%s", stdout, want)
	}
}

// TestS81GCVisibleAsyncStress 在激进 GC（GOGC=1）下通过 Promise.all 并发执行多批异步任务，
// 验证 Promise 句柄、堆对象、字符串与异常路径对 Go GC 100% 可见。
func TestS81GCVisibleAsyncStress(t *testing.T) {
	root := repoRoot(t)
	h := ensureHost(t, root)

	src := `
export {};

async function work(i: number): Promise<number> {
  const s = ` + "`item-${i}`" + `;
  if (i % 7 === 0) {
    throw new Error(s);
  }
  return s.length + i;
}

async function safeWork(i: number): Promise<number> {
  try {
    return await work(i);
  } catch (e) {
    return e.message.length;
  }
}

async function run(): Promise<void> {
  let total = 0;
  for (let batch = 0; batch < 10; batch = batch + 1) {
    const base = batch * 10;
    const tasks: Promise<number>[] = [
      safeWork(base + 0),
      safeWork(base + 1),
      safeWork(base + 2),
      safeWork(base + 3),
      safeWork(base + 4),
      safeWork(base + 5),
      safeWork(base + 6),
      safeWork(base + 7),
      safeWork(base + 8),
      safeWork(base + 9),
    ];
    const res = await Promise.all(tasks);
    for (let j = 0; j < res.length; j = j + 1) {
      total = total + res[j];
    }
  }
  console.log(total);
}

await run();
`
	bin := buildInlineSource(t, root, h, "s81-gc-stress", src)
	stdout, stderr, code := runBinaryFull(t, bin, []string{"GOGC=1", "GOMAXPROCS=2"})
	if code != 0 {
		t.Fatalf("s81-gc-stress 退出 %d，stderr=%s", code, stderr)
	}
	// 计算期望值：i = 0..99
	// s = "item-X" (i=0..9 -> len=6), "item-XX" (i=10..99 -> len=7)
	// 所有 100 项都贡献 len(s)：10*6 + 90*7 = 690
	// 非 7 的倍数还贡献 i：sum(0..99) = 4950；7 的倍数为 0,7,14,...,98 共 15 个，和为 7*(0+1+...+14) = 7*105 = 735
	// 总计 = 690 + (4950 - 735) = 4905
	const want = "4905\n"
	if stdout != want {
		t.Fatalf("GOGC=1 并发输出 %q，期望 %q", stdout, want)
	}
}

// TestS81CapabilityRejections 验证 S8.1 负向边界全部以退出码 3 拒绝。
func TestS81CapabilityRejections(t *testing.T) {
	root := repoRoot(t)
	h := ensureHost(t, root)

	cases := []struct {
		name string
		src  string
		want string
	}{
		{
			name: "new-promise",
			src:  `async function f(): Promise<number> { return new Promise<number>((res) => res(1)); }`,
			want: "cap.unsupported-syntax",
		},
		{
			name: "promise-then",
			src:  `async function f(): Promise<void> { const p = Promise.resolve(1); p.then((x) => console.log(x)); }`,
			want: "cap.unsupported-syntax",
		},
		{
			name: "promise-catch",
			src:  `async function f(): Promise<void> { const p = Promise.resolve(1); p.catch((e) => console.log(1)); }`,
			want: "cap.unsupported-syntax",
		},
		{
			name: "promise-finally",
			src:  `async function f(): Promise<void> { const p = Promise.resolve(1); p.finally(() => console.log(1)); }`,
			want: "cap.unsupported-syntax",
		},
		{
			name: "promise-reject-non-error",
			src:  `async function f(): Promise<number> { return Promise.reject("boom"); }`,
			want: "cap.bad-type",
		},
		{
			name: "console-log-promise",
			src:  `function f(): void { const p = Promise.resolve(1); console.log(p); }`,
			want: "cap.bad-console-call",
		},
		{
			name: "generator-function",
			src:  `function* gen(): IterableIterator<number> { yield 1; }`,
			want: "cap.unsupported-syntax",
		},
		{
			name: "async-generator",
			src:  `async function* agen(): AsyncIterableIterator<number> { yield 1; }`,
			want: "cap.unsupported-syntax",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := filepath.Join(t.TempDir(), tc.name+".ts")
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
