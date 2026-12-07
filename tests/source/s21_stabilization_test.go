package sourcetest

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func runTynelCmd(t *testing.T, root, dir string, envExtra []string, args ...string) (string, error) {
	t.Helper()
	tynel := filepath.Join(root, "bin", "tynel")
	cmd := exec.Command(tynel, args...)
	cmd.Dir = root
	if len(envExtra) > 0 {
		cmd.Env = append(os.Environ(), envExtra...)
	}
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// TestS214OpaqueHandlesAndChannelInvariance 验证 S21.4：
// 1. Channel<T> 对 T 不变（禁止 Channel<string> 赋值给 Channel<string | number>）；
// 2. 同步/异步句柄使用未导出 unique symbol 品牌且隐藏 _id，禁止结构伪造与直接读取 _id。
func TestS214OpaqueHandlesAndChannelInvariance(t *testing.T) {
	root := repoRoot(t)
	tmp := t.TempDir()

	negativeCases := []struct {
		name      string
		src       string
		checkSema bool
	}{
		{
			name: "channel_covariant_assign_rejected",
			src: `import { channelNew, type Channel } from "@tynel/sync";
const source = channelNew<string>(1);
const mixed: Channel<string | number> = source;
console.log(mixed);
`,
			checkSema: true,
		},
		{
			name: "channel_contravariant_assign_rejected",
			src: `import { channelNew, type Channel } from "@tynel/sync";
const mixed = channelNew<string | number>(1);
const narrow: Channel<string> = mixed;
console.log(narrow);
`,
			checkSema: true,
		},
		{
			name: "channel_structural_forgery_rejected",
			src: `import { type Channel } from "@tynel/sync";
const fake: Channel<number> = { _channelBrand: "channel", _id: 1, _phantom: [] };
console.log(fake);
`,
			checkSema: false,
		},
		{
			name: "channel_id_field_hidden",
			src: `import { channelNew } from "@tynel/sync";
const ch = channelNew<number>(1);
console.log(ch._id);
`,
			checkSema: false,
		},
		{
			name: "mutex_forgery_rejected",
			src: `import { type Mutex } from "@tynel/sync";
const fake: Mutex = { _mutexBrand: "mutex", _id: 1 };
console.log(fake);
`,
			checkSema: false,
		},
		{
			name: "timer_id_hidden",
			src: `import { timerNew } from "@tynel/async";
const tm = timerNew(10);
console.log(tm._id);
`,
			checkSema: false,
		},
	}

	for _, tc := range negativeCases {
		t.Run(tc.name, func(t *testing.T) {
			file := filepath.Join(tmp, tc.name+".ts")
			if err := os.WriteFile(file, []byte(tc.src), 0o644); err != nil {
				t.Fatal(err)
			}
			out, err := runTynelCmd(t, root, tmp, nil, "check", "--root", tmp, filepath.Base(file))
			if err == nil {
				t.Fatalf("默认 Checker 应拒绝 %s，但通过了：\n%s", tc.name, out)
			}
			if tc.checkSema {
				outSema, errSema := runTynelCmd(t, root, tmp, []string{"TYNEL_CHECKER=sema"}, "check", "--root", tmp, filepath.Base(file))
				if errSema == nil {
					t.Fatalf("TYNEL_CHECKER=sema 应拒绝 %s，但通过了：\n%s", tc.name, outSema)
				}
			}
		})
	}
}

// TestS215AndS216TaskGroupAndHandleDestroyEndToEnd 验证 S21.5（TaskGroup 并发 Wait 与取消后 Spawn）
// 与 S21.6（同步对象、定时器显式销毁及销毁后明确错误语义）的端到端编译运行。
func TestS215AndS216TaskGroupAndHandleDestroyEndToEnd(t *testing.T) {
	root := repoRoot(t)
	tmp := t.TempDir()

	src := `import {
  type CancellationToken,
  sleep,
  taskGroupNew,
  taskGroupCancel,
  taskGroupSpawn,
  taskGroupWait,
  timerNew,
  timerWait,
  timerDestroy,
  tickerNew,
  tickerNext,
  tickerDestroy,
} from "@tynel/async";
import {
  channelNew,
  channelSend,
  channelTrySend,
  channelDestroy,
  mutexNew,
  mutexLock,
  mutexDestroy,
  rwMutexNew,
  rwMutexDestroy,
  waitGroupNew,
  waitGroupDestroy,
  onceNew,
  onceDestroy,
  semaphoreNew,
  semaphoreDestroy,
  condNew,
  condDestroy,
  atomicIntNew,
  atomicIntDestroy,
  atomicBoolNew,
  atomicBoolDestroy,
} from "@tynel/sync";

async function runAll(): Promise<void> {
  // 1. S21.5: 并发 TaskGroupWait 必须共同等待子任务完成
  const g1 = taskGroupNew(0);
  let done: boolean = false;
  taskGroupSpawn(g1, async (_tok: CancellationToken): Promise<void> => {
    await sleep(30);
    done = true;
  });
  const w1 = taskGroupWait(g1);
  const w2 = taskGroupWait(g1);
  await w1;
  const seenAfterW1: boolean = done;
  await w2;
  console.log("tg-wait:" + (seenAfterW1 ? "t" : "f") + ":" + (done ? "t" : "f"));

  // 2. S21.5: 取消后无界与有界 TaskGroup 均不再启动新子任务
  const g2 = taskGroupNew(0);
  taskGroupCancel(g2, "halt");
  let ranUnbounded = 0;
  taskGroupSpawn(g2, async (_tok: CancellationToken): Promise<void> => {
    ranUnbounded = ranUnbounded + 1;
  });
  await taskGroupWait(g2);

  const g3 = taskGroupNew(2);
  taskGroupCancel(g3, "halt2");
  let ranBounded = 0;
  taskGroupSpawn(g3, async (_tok: CancellationToken): Promise<void> => {
    ranBounded = ranBounded + 1;
  });
  await taskGroupWait(g3);
  console.log("tg-cancel:" + (ranUnbounded === 0 ? "0" : "nz") + ":" + (ranBounded === 0 ? "0" : "nz"));

  // 3. S21.6: 句柄销毁与销毁后明确错误语义
  const ch = channelNew<string>(2);
  channelTrySend(ch, "hello");
  channelDestroy(ch);
  channelDestroy(ch);
  let chErr = false;
  try {
    await channelSend(ch, "late");
  } catch (e) {
    chErr = true;
  }

  const m = mutexNew();
  const c = condNew(m);
  condDestroy(c);
  mutexDestroy(m);
  let mErr = false;
  try {
    await mutexLock(m);
  } catch (e) {
    mErr = true;
  }

  const rw = rwMutexNew();
  rwMutexDestroy(rw);
  const wg = waitGroupNew();
  waitGroupDestroy(wg);
  const o = onceNew();
  onceDestroy(o);
  const sem = semaphoreNew(2);
  semaphoreDestroy(sem);
  const ai = atomicIntNew(1);
  atomicIntDestroy(ai);
  const ab = atomicBoolNew(false);
  atomicBoolDestroy(ab);

  const tm = timerNew(500);
  timerDestroy(tm);
  let tmErr = false;
  try {
    await timerWait(tm);
  } catch (e) {
    tmErr = true;
  }

  const tk = tickerNew(500);
  tickerDestroy(tk);
  let tkErr = false;
  try {
    await tickerNext(tk);
  } catch (e) {
    tkErr = true;
  }

  console.log("destroy:" + (chErr ? "t" : "f") + ":" + (mErr ? "t" : "f") + ":" + (tmErr ? "t" : "f") + ":" + (tkErr ? "t" : "f"));
}

await runAll();
`
	file := filepath.Join(tmp, "s215_s216.ts")
	if err := os.WriteFile(file, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}

	if out, err := runTynelCmd(t, root, tmp, nil, "check", "--root", tmp, "s215_s216.ts"); err != nil {
		t.Fatalf("默认 check 失败：%v\n%s", err, out)
	}
	if out, err := runTynelCmd(t, root, tmp, []string{"TYNEL_CHECKER=sema"}, "check", "--root", tmp, "s215_s216.ts"); err != nil {
		t.Fatalf("sema check 失败：%v\n%s", err, out)
	}
	out, err := runTynelCmd(t, root, tmp, nil, "run", "--root", tmp, "s215_s216.ts")
	if err != nil {
		t.Fatalf("tynel run 失败：%v\n%s", err, out)
	}
	want := strings.Join([]string{
		"tg-wait:t:t",
		"tg-cancel:0:0",
		"destroy:t:t:t:t",
	}, "\n") + "\n"
	if out != want {
		t.Fatalf("运行输出不符：\ngot:\n%s\nwant:\n%s", out, want)
	}
}

// TestS217ConditionalDistributionDifferential 差分验证默认 TS Checker 与 TYNEL_CHECKER=sema
// 在条件类型七个核心维度（分布、非分布、never、多/重复 infer 协变与逆变、嵌套映射、递归、联合/交叉）上的一致性。
func TestS217ConditionalDistributionDifferential(t *testing.T) {
	root := repoRoot(t)
	tmp := t.TempDir()

	okSrc := `type Distributed<T> = T extends string ? "yes" : "no";
type A = Distributed<"a" | 1>;
type NonDistributed = ("a" | "b") extends "a" ? "yes" : "no";
type TupleNonDist<T> = [T] extends [string] ? "yes" : "no";
type B = TupleNonDist<"a" | 1>;

// never 维度：直接 never extends string -> "yes"
type DirectNever = never extends string ? "yes" : "no";

// infer 维度：多变量、协变重复绑定（联合）、逆变重复绑定（交叉）
type PairInfer<T> = T extends [infer X, infer Y] ? { first: X; second: Y } : never;
type CovInfer<T> = T extends { a: infer U; b: infer U } ? U : never;
type ContraInfer<T> = T extends { f: (x: infer U) => void; g: (y: infer U) => void } ? U : never;

type P = PairInfer<[string, number]>;
type Cov = CovInfer<{ a: string; b: number }>;
type Contra = ContraInfer<{ f: (x: { a: string }) => void; g: (y: { b: number }) => void }>;

// 嵌套条件 + 映射类型
type StringFlags<T> = { [K in keyof T]: T[K] extends string ? number : boolean };
type Flags = StringFlags<{ name: string; count: number }>;

// 递归条件类型正常终止
type DeepUnwrap<T> = T extends Promise<infer U> ? DeepUnwrap<U> : T;
type Unwrapped = DeepUnwrap<Promise<Promise<number>>>;

// 联合与交叉条件
type HasA<T> = T extends { a: string } ? "ok" : "nope";
type InterOk = HasA<{ a: string } & { b: number }>;

const a1: A = "yes";
const a2: A = "no";
const nd: NonDistributed = "no";
const b1: B = "no";
const dn: DirectNever = "yes";
const p: P = { first: "hi", second: 42 };
const cov1: Cov = "s";
const cov2: Cov = 7;
const contra: Contra = { a: "ok", b: 1 };
const flags: Flags = { name: 1, count: true };
const unwrapped: Unwrapped = 99;
const interOk: InterOk = "ok";
console.log(a1 + ":" + a2 + ":" + nd + ":" + b1 + ":" + dn + ":" + p.first + ":" + contra.a + ":" + interOk);
console.log(p.second + flags.name + unwrapped + contra.b);
console.log(cov1);
console.log(cov2);
console.log(flags.count);
`
	okFile := filepath.Join(tmp, "cond_ok.ts")
	if err := os.WriteFile(okFile, []byte(okSrc), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := runTynelCmd(t, root, tmp, nil, "check", "--root", tmp, "cond_ok.ts"); err != nil {
		t.Fatalf("默认 check 合法条件类型失败：%v\n%s", err, out)
	}
	if out, err := runTynelCmd(t, root, tmp, []string{"TYNEL_CHECKER=sema"}, "check", "--root", tmp, "cond_ok.ts"); err != nil {
		t.Fatalf("sema check 合法条件类型失败：%v\n%s", err, out)
	}

	badCases := []struct {
		name string
		src  string
	}{
		{
			name: "non_distributed_rejects_yes",
			src: `type NonDistributed = ("a" | "b") extends "a" ? "yes" : "no";
const bad: NonDistributed = "yes";
console.log(bad);
`,
		},
		{
			name: "distributed_never_rejects_string",
			src: `type Distributed<T> = T extends string ? "yes" : "no";
type N = Distributed<never>;
const bad: N = "yes";
console.log(bad);
`,
		},
		{
			name: "contravariant_infer_rejects_partial_object",
			src: `type ContraInfer<T> = T extends { f: (x: infer U) => void; g: (y: infer U) => void } ? U : never;
type Contra = ContraInfer<{ f: (x: { a: string }) => void; g: (y: { b: number }) => void }>;
const bad: Contra = { a: "only-a" };
console.log(bad);
`,
		},
		{
			name: "nested_mapped_conditional_rejects_wrong_prop_type",
			src: `type StringFlags<T> = { [K in keyof T]: T[K] extends string ? number : boolean };
type Flags = StringFlags<{ name: string; count: number }>;
const bad: Flags = { name: true, count: 1 };
console.log(bad);
`,
		},
	}

	for _, tc := range badCases {
		t.Run(tc.name, func(t *testing.T) {
			badFile := filepath.Join(tmp, tc.name+".ts")
			if err := os.WriteFile(badFile, []byte(tc.src), 0o644); err != nil {
				t.Fatal(err)
			}
			if out, err := runTynelCmd(t, root, tmp, nil, "check", "--root", tmp, filepath.Base(badFile)); err == nil {
				t.Fatalf("默认 check 应拒绝 %s，但通过了：\n%s", tc.name, out)
			}
			if out, err := runTynelCmd(t, root, tmp, []string{"TYNEL_CHECKER=sema"}, "check", "--root", tmp, filepath.Base(badFile)); err == nil {
				t.Fatalf("sema check 应拒绝 %s，但通过了：\n%s", tc.name, out)
			}
		})
	}
}
