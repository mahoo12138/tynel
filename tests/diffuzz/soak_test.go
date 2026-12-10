package diffuzz

import (
	"strings"
	"testing"

	"github.com/Mahoo12138/tynel/internal/host"
	"github.com/Mahoo12138/tynel/internal/toolchain"
)

// TestC99SetjmpMutatedLocalsRegression 回归验证 C99 后端在 -O2 优化下，
// try/catch/finally 块内发生异常（setjmp/longjmp）前对标量（number/boolean）、
// 值结构体（string/array）及对象局部变量的修改均不会丢失，与 GoFork 保持 4 路一致。
func TestC99SetjmpMutatedLocalsRegression(t *testing.T) {
	const src = `class Box {
  v: number;
  label: string;
  constructor(v: number, label: string) {
    this.v = v;
    this.label = label;
  }
  bump(delta: number): number {
    this.v = this.v + delta;
    return this.v;
  }
}

function run(): void {
  let acc: number = 1;
  let flag: boolean = false;
  let msg: string = "init";
  let arr: number[] = [1, 2];
  let box: Box = new Box(10, "ok");
  try {
    acc = acc + box.bump(7);
    flag = true;
    msg = msg + ":before";
    arr = [3, 4, 5];
    if (flag) {
      throw new RangeError("e_mut");
    }
  } catch (err) {
    acc = acc + err.message.length;
    msg = msg + ":" + err.name;
  } finally {
    acc = acc + box.label.length + arr.length;
  }
  console.log(acc);
  console.log(flag);
  console.log(msg);
}

run();
`
	root := locateRepoRoot(t)
	h, err := host.Ensure(root, toolchain.Exec{}, nil)
	if err != nil {
		t.Fatalf("前端宿主不可用: %v", err)
	}
	res := RunDifferential(root, h, src)
	if !res.OK {
		t.Fatalf("C99 setjmp/longjmp 局部变量回归失败 [stage=%s]: %s", res.Stage, res.Reason)
	}
	want := "28\ntrue\ninit:before:RangeError\n"
	if got := res.GoForkStdout; got != want {
		t.Fatalf("unexpected stdout:\ngot:\n%s\nwant:\n%s", got, want)
	}
}

// TestLongRunningNativeSoakParity 在 GoFork 与 C99 双后端 × 双 Checker（2×2）下执行端到端
// 长时间运行稳定性测试，反复叠加：
//   - 高频对象/闭包分配与显式 runtimeGc()；
//   - Channel / Mutex / Timer / Ticker 句柄反复创建、使用与显式销毁；
//   - CancellationSource + taskSpawnWithToken + sleepCancellable 异步取消循环；
//   - using 确定性资源释放与异常栈展开；
// 并验证最终 runtimeStats().activeTasks === 0 及双后端输出逐字节一致。
func TestLongRunningNativeSoakParity(t *testing.T) {
	const src = `import {
  cancelSourceNew,
  cancelSourceToken,
  cancelSourceCancel,
  sleepCancellable,
  taskSpawnWithToken,
  taskAwait,
  timerNew,
  timerDestroy,
  tickerNew,
  tickerDestroy,
  runtimeGc,
  runtimeStats,
} from "@tynel/async";
import type { CancellationToken } from "@tynel/async";
import {
  channelNew,
  channelTrySend,
  channelTryRecv,
  channelDestroy,
  mutexNew,
  mutexTryLock,
  mutexUnlock,
  mutexDestroy,
} from "@tynel/sync";

class Lease {
  id: number;
  closed: number;
  constructor(id: number) {
    this.id = id;
    this.closed = 0;
  }
  [Symbol.dispose](): void {
    this.closed = this.closed + 1;
  }
}

function makeAdder(base: number): (x: number) => number {
  let acc = base;
  return (x: number): number => {
    acc = acc + x;
    return acc;
  };
}

async function runSoak(): Promise<void> {
  const add = makeAdder(0);
  let total = 0;
  let cancelledCount = 0;
  let caughtCount = 0;

  for (let round = 0; round < 30; round++) {
    // 1. 句柄创建、操作与显式销毁（Channel / Mutex / Timer / Ticker）
    const ch = channelNew<number>(2);
    channelTrySend(ch, round);
    const recv = channelTryRecv(ch);
    if (recv.ok && recv.value !== undefined) {
      total = total + recv.value;
    }
    channelDestroy(ch);

    const mu = mutexNew();
    if (mutexTryLock(mu)) {
      total = total + 1;
      mutexUnlock(mu);
    }
    mutexDestroy(mu);

    const tm = timerNew(5000);
    timerDestroy(tm);

    const tk = tickerNew(5000);
    tickerDestroy(tk);

    // 2. 闭包与对象分配 + 周期性 GC
    const tag = round % 2 === 0 ? "soak-even" : "soak-odd";
    const scratch = { idx: round, tag: tag };
    total = total + add(1) + scratch.tag.length;
    if (round % 5 === 0) {
      runtimeGc();
    }

    // 3. using 确定性释放 + 异常展开
    try {
      using lease = new Lease(round);
      if (round % 3 === 0) {
        total = total + lease.id;
        throw new RangeError("soak-err");
      }
    } catch (e) {
      caughtCount = caughtCount + 1;
    }

    // 4. 异步任务派生 + 立即取消 + 确认零残留
    if (round % 3 === 0) {
      const cs = cancelSourceNew();
      const tok = cancelSourceToken(cs);
      const task = taskSpawnWithToken<number>(tok, async (ct: CancellationToken): Promise<number> => {
        await sleepCancellable(500, ct);
        return 1;
      });
      cancelSourceCancel(cs, "soak-cancel");
      try {
        await taskAwait(task);
      } catch (e) {
        cancelledCount = cancelledCount + 1;
      }
    }
  }

  runtimeGc();
  const st = runtimeStats();
  console.log(total);
  console.log(caughtCount);
  console.log(cancelledCount);
  console.log(st.activeTasks);
}

await runSoak();
`
	root := locateRepoRoot(t)
	h, err := host.Ensure(root, toolchain.Exec{}, nil)
	if err != nil {
		t.Fatalf("前端宿主不可用: %v", err)
	}
	res := RunDifferential(root, h, src)
	if !res.OK {
		t.Fatalf("端到端 2×2 长跑一致性失败 [stage=%s]: %s", res.Stage, res.Reason)
	}
	lines := strings.Split(strings.TrimSpace(res.GoForkStdout), "\n")
	if len(lines) != 4 || lines[1] != "10" || lines[2] != "10" || lines[3] != "0" {
		t.Fatalf("长跑统计不符合预期，got=%q", res.GoForkStdout)
	}
}
