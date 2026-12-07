import type { RuntimeStats, Ticker, Timer } from "@tynel/async";
import {
  runtimeGc,
  runtimeStats,
  taskAwait,
  taskSpawn,
  tickerNew,
  tickerNext,
  tickerStop,
  timerNew,
  timerReset,
  timerStop,
  timerWait,
} from "@tynel/async";
import { writeStdoutLine } from "@tynel/io";
import { formatNumber } from "@tynel/text";

async function run(): Promise<void> {
  // 1. Timer 正常到期触发 + Reset + Stop 提前取消
  const tm: Timer = timerNew(15);
  const fired1 = await timerWait(tm);
  const wasActiveBeforeReset = timerReset(tm, 200);
  const waitP = taskSpawn<boolean>(async (_tok): Promise<boolean> => {
    return await timerWait(tm);
  });
  const wasActiveBeforeStop = timerStop(tm);
  const fired2 = await taskAwait<boolean>(waitP);
  writeStdoutLine(
    "timer:" +
      (fired1 ? "t" : "f") +
      ":" +
      (wasActiveBeforeReset ? "t" : "f") +
      ":" +
      (wasActiveBeforeStop ? "t" : "f") +
      ":" +
      (fired2 ? "t" : "f"),
  );

  // 2. Ticker 周期触发 3 次后 Stop，再次调用 tickerNext 返回 false
  const tk: Ticker = tickerNew(10);
  let ticks = 0;
  while (ticks < 3) {
    const ok = await tickerNext(tk);
    if (!ok) {
      break;
    }
    ticks = ticks + 1;
  }
  tickerStop(tk);
  tickerStop(tk);
  const afterStop = await tickerNext(tk);
  writeStdoutLine("ticker:" + formatNumber(ticks) + ":" + (afterStop ? "t" : "f"));

  // 3. 非法周期 interval <= 0 抛出 RangeError
  try {
    tickerNew(0);
    writeStdoutLine("ticker-err:bad");
  } catch (e) {
    writeStdoutLine("ticker-err:" + e.name);
  }

  // 4. RuntimeStats & RuntimeGC（验证活跃 Task 计数在任务执行期间上升、结束后归零）
  runtimeGc();
  const observedTask = taskSpawn<number>(async (_tok): Promise<number> => {
    const inside: RuntimeStats = runtimeStats();
    return inside.activeTasks;
  });
  const activeInside = await taskAwait<number>(observedTask);
  const st: RuntimeStats = runtimeStats();
  const okStats =
    activeInside >= 1 &&
    st.activeTasks === 0 &&
    st.cpuCount >= 1 &&
    st.gcCount >= 1 &&
    st.heapAllocBytes > 0 &&
    st.heapObjects > 0;
  writeStdoutLine("stats:" + (okStats ? "ok" : "bad"));
}

await run();
