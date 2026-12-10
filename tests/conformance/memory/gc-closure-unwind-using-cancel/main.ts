import {
  cancelSourceNew,
  cancelSourceToken,
  cancelSourceCancel,
  sleepCancellable,
  taskSpawnWithToken,
  taskAwait,
  runtimeGc,
  runtimeStats,
} from "@tynel/async";
import type { CancellationToken } from "@tynel/async";

class SyncGuard {
  name: string;
  constructor(name: string) {
    this.name = name;
  }
  [Symbol.dispose](): void {
    console.log(`dispose:${this.name}`);
  }
}

class AsyncGuard {
  name: string;
  constructor(name: string) {
    this.name = name;
  }
  async [Symbol.asyncDispose](): Promise<void> {
    console.log(`async-dispose:${this.name}`);
  }
}

function makeStatefulFactory(seed: number): () => number {
  let acc = seed;
  const DynCounter = class {
    total: number;
    constructor(step: number) {
      acc += step;
      this.total = acc;
    }
  };
  return (): number => {
    const inst = new DynCounter(3);
    return inst.total;
  };
}

function unwindThroughUsingAndClosure(): void {
  const trigger = (): void => {
    throw new RangeError("unwind-boom");
  };
  try {
    using g1 = new SyncGuard("outer");
    {
      using g2 = new SyncGuard("inner");
      console.log(`before-throw:${g1.name}:${g2.name}`);
      trigger();
    }
  } catch (e) {
    console.log(`caught:${e.name}:${e.message}`);
  } finally {
    console.log("finally:sync");
  }
}

async function run(): Promise<void> {
  // 1. GC 压力 + 闭包装箱 + ClassExpression 存活
  const bump = makeStatefulFactory(10);
  let last = 0;
  for (let i = 0; i < 150; i++) {
    const scratch = { idx: i, tag: `gc-${i}` };
    if (scratch.idx % 50 === 0) {
      runtimeGc();
    }
    if (i < 3) {
      last = bump();
    }
  }
  console.log(`gc-closure:${last}`);

  // 2. 异常栈展开 + using LIFO + try/catch/finally
  unwindThroughUsingAndClosure();

  // 3. 异步取消 + await using 确定性释放 + 任务零泄漏
  const cs = cancelSourceNew();
  const tok = cancelSourceToken(cs);
  const task = taskSpawnWithToken<number>(tok, async (ct: CancellationToken): Promise<number> => {
    try {
      await using ag = new AsyncGuard("async-res");
      console.log(`task-enter:${ag.name}`);
      await sleepCancellable(500, ct);
      return 1;
    } finally {
      console.log("finally:async");
    }
  });
  cancelSourceCancel(cs, "abort-test");
  let cancelled = false;
  try {
    await taskAwait(task);
  } catch (e) {
    cancelled = true;
  }
  const st = runtimeStats();
  console.log(`async-cancel:${cancelled}:active=${st.activeTasks}`);
}

await run();
