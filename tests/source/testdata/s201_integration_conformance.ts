import type { RuntimeStats, TaskGroup, Timer } from "@tynel/async";
import {
  runtimeGc,
  runtimeStats,
  sleep,
  taskAwait,
  taskGroupNew,
  taskGroupSpawn,
  taskGroupWait,
  taskSpawn,
  timerNew,
  timerStop,
  timerWait,
} from "@tynel/async";
import type { AtomicInt, Channel, ChannelRecv, Mutex, Once } from "@tynel/sync";
import {
  atomicIntAdd,
  atomicIntLoad,
  atomicIntNew,
  channelClose,
  channelNew,
  channelRecv,
  channelSend,
  mutexLock,
  mutexNew,
  mutexUnlock,
  onceDo,
  onceIsDone,
  onceNew,
  selectRecv,
  selectTimeout,
  selectWait,
} from "@tynel/sync";
import { writeStdoutLine } from "@tynel/io";
import { formatNumber } from "@tynel/text";

interface PoolConfig {
  readonly concurrency: number;
  readonly tag: string;
}

namespace Pipeline {
  export class ManagedChannel {
    readonly #label: string;
    #disposed: boolean;
    readonly ch: Channel<number>;

    constructor(label: string, cap: number) {
      this.#label = label;
      this.#disposed = false;
      this.ch = channelNew<number>(cap);
    }

    label(): string {
      return this.#label;
    }

    isDisposed(): boolean {
      return this.#disposed;
    }

    async [Symbol.asyncDispose](): Promise<void> {
      if (!this.#disposed) {
        this.#disposed = true;
        channelClose<number>(this.ch);
      }
    }
  }

  export async function* streamFromChannel(ch: Channel<number>): AsyncGenerator<number> {
    while (true) {
      const item: ChannelRecv<number> = await channelRecv<number>(ch);
      if (item.closed || !item.ok || item.value === undefined) {
        return;
      }
      yield item.value;
    }
  }
}

type TopCheck = unknown;

function normalizeSeed(raw: number | string): number {
  if (typeof raw === "number") {
    return raw;
  }
  return 0;
}

async function run(): Promise<void> {
  // 1. satisfies + unknown 类型空间约束 + for...in（跳过 #private 仅枚举公开字段）
  const cfg = {
    concurrency: 2,
    tag: "s201",
  } satisfies PoolConfig;
  const _okTop = cfg satisfies TopCheck;
  let cfgKeys = "";
  for (const k in cfg) {
    if (cfgKeys.length > 0) {
      cfgKeys = cfgKeys + ",";
    }
    cfgKeys = cfgKeys + k;
  }
  writeStdoutLine("cfg:" + cfg.tag + ":" + cfgKeys);

  // 2. unknown 缩窄 + namespace + #private + await using + async function* + for await...of + TaskGroup + Mutex + AtomicInt + Once
  const seed = normalizeSeed(10);
  const doneCh: Channel<string> = channelNew<string>(1);
  const sumAtom: AtomicInt = atomicIntNew(0);
  const mu: Mutex = mutexNew();
  const initOnce: Once = onceNew();
  let initCount = 0;
  let logCount = 0;

  let disposedAfterScope = false;
  let labelObserved = "";
  {
    await using jobs = new Pipeline.ManagedChannel("jobs", 4);
    labelObserved = jobs.label();

    const producer = taskSpawn<void>(async (_tok): Promise<void> => {
      for (let i = 1; i <= 5; i = i + 1) {
        await channelSend<number>(jobs.ch, seed + i);
      }
      channelClose<number>(jobs.ch);
    });

    const tg: TaskGroup = taskGroupNew(cfg.concurrency);
    for await (const val of Pipeline.streamFromChannel(jobs.ch)) {
      const captured = val;
      taskGroupSpawn(tg, async (_tok): Promise<void> => {
        onceDo(initOnce, (): void => {
          initCount = initCount + 1;
        });
        await sleep(5);
        atomicIntAdd(sumAtom, captured);
        await mutexLock(mu);
        logCount = logCount + 1;
        mutexUnlock(mu);
      });
    }
    await taskAwait<void>(producer);
    await taskGroupWait(tg);
    await channelSend<string>(doneCh, "all-done");
    disposedAfterScope = jobs.isDisposed();
  }

  // 3. Select 异构接收 + Timer 取消
  const guardTimer: Timer = timerNew(300);
  let finishMsg = "";
  const selIdx = await selectWait([
    selectRecv<string>(doneCh, (r: ChannelRecv<string>): void => {
      if (r.ok && r.value !== undefined) {
        finishMsg = r.value;
      }
    }),
    selectTimeout(500, (): void => {
      finishMsg = "timeout";
    }),
  ]);
  const stoppedGuard = timerStop(guardTimer);
  const guardFired = await timerWait(guardTimer);

  // 4. GC 触发与运行时统计健康校验（全部任务已收尾，activeTasks 应归零）
  runtimeGc();
  const st: RuntimeStats = runtimeStats();
  const statsOk = st.activeTasks === 0 && st.cpuCount >= 1 && st.gcCount >= 1;

  writeStdoutLine(
    "pipe:" +
      labelObserved +
      ":" +
      (disposedAfterScope ? "t" : "f") +
      ":" +
      formatNumber(atomicIntLoad(sumAtom)) +
      ":" +
      formatNumber(logCount) +
      ":" +
      formatNumber(initCount) +
      ":" +
      (onceIsDone(initOnce) ? "t" : "f"),
  );
  writeStdoutLine(
    "sel:" +
      formatNumber(selIdx) +
      ":" +
      finishMsg +
      ":" +
      (stoppedGuard ? "t" : "f") +
      ":" +
      (guardFired ? "t" : "f") +
      ":" +
      (statsOk ? "ok" : "bad"),
  );
}

await run();
