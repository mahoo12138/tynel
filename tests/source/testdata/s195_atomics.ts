import type { AtomicBool, AtomicInt } from "@tynel/sync";
import {
  atomicBoolCompareAndSwap,
  atomicBoolLoad,
  atomicBoolNew,
  atomicBoolStore,
  atomicBoolSwap,
  atomicIntAdd,
  atomicIntCompareAndSwap,
  atomicIntLoad,
  atomicIntNew,
  atomicIntStore,
  atomicIntSwap,
} from "@tynel/sync";
import { sleep, taskAwait, taskSpawn } from "@tynel/async";
import { writeStdoutLine } from "@tynel/io";
import { formatNumber } from "@tynel/text";

async function run(): Promise<void> {
  // 1. AtomicInt 基础读写、Swap、CAS 与并发无锁累加
  const counter: AtomicInt = atomicIntNew(10);
  const initV = atomicIntLoad(counter);
  atomicIntStore(counter, 25);
  const oldSwap = atomicIntSwap(counter, 30);
  const casOk = atomicIntCompareAndSwap(counter, 30, 100);
  const casFail = atomicIntCompareAndSwap(counter, 30, 999);

  const t1 = taskSpawn<void>(async (_tok): Promise<void> => {
    for (let i = 0; i < 25; i = i + 1) {
      atomicIntAdd(counter, 2);
    }
  });
  const t2 = taskSpawn<void>(async (_tok): Promise<void> => {
    for (let i = 0; i < 25; i = i + 1) {
      atomicIntAdd(counter, 2);
    }
  });
  await taskAwait<void>(t1);
  await taskAwait<void>(t2);
  writeStdoutLine(
    "ai:" +
      formatNumber(initV) +
      ":" +
      formatNumber(oldSwap) +
      ":" +
      (casOk ? "t" : "f") +
      ":" +
      (casFail ? "t" : "f") +
      ":" +
      formatNumber(atomicIntLoad(counter)),
  );

  // 2. AtomicInt 非安全整数校验与溢出保护（RangeError）
  try {
    atomicIntStore(counter, 1.5);
    writeStdoutLine("ai-frac:bad");
  } catch (e) {
    writeStdoutLine("ai-frac:" + e.name);
  }
  const edge: AtomicInt = atomicIntNew(9007199254740991);
  try {
    atomicIntAdd(edge, 1);
    writeStdoutLine("ai-ovf:bad");
  } catch (e) {
    const unchanged = atomicIntLoad(edge) === 9007199254740991;
    writeStdoutLine("ai-ovf:" + e.name + ":" + (unchanged ? "kept" : "mutated"));
  }

  // 3. AtomicBool happens-before 信号传递与 Swap/CAS
  const ready: AtomicBool = atomicBoolNew(false);
  let published = 0;
  const pubTask = taskSpawn<void>(async (_tok): Promise<void> => {
    await sleep(10);
    published = 4242;
    atomicBoolStore(ready, true);
  });
  while (!atomicBoolLoad(ready)) {
    await sleep(2);
  }
  await taskAwait<void>(pubTask);
  const bCas1 = atomicBoolCompareAndSwap(ready, true, false);
  const bCas2 = atomicBoolCompareAndSwap(ready, true, false);
  const bOld = atomicBoolSwap(ready, true);
  writeStdoutLine(
    "ab:" +
      formatNumber(published) +
      ":" +
      (bCas1 ? "t" : "f") +
      ":" +
      (bCas2 ? "t" : "f") +
      ":" +
      (bOld ? "t" : "f") +
      ":" +
      (atomicBoolLoad(ready) ? "t" : "f"),
  );
}

await run();
