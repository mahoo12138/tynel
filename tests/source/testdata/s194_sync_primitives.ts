import type {
  Cond,
  Mutex,
  Once,
  RWMutex,
  Semaphore,
  WaitGroup,
} from "@tynel/sync";
import {
  condBroadcast,
  condNew,
  condSignal,
  condWait,
  mutexLock,
  mutexNew,
  mutexTryLock,
  mutexUnlock,
  onceDo,
  onceIsDone,
  onceNew,
  rwMutexLock,
  rwMutexNew,
  rwMutexRLock,
  rwMutexRUnlock,
  rwMutexTryLock,
  rwMutexTryRLock,
  rwMutexUnlock,
  semaphoreAcquire,
  semaphoreAvailable,
  semaphoreNew,
  semaphoreRelease,
  semaphoreTryAcquire,
  waitGroupAdd,
  waitGroupDone,
  waitGroupNew,
  waitGroupWait,
} from "@tynel/sync";
import { sleep, taskAwait, taskSpawn } from "@tynel/async";
import { writeStdoutLine } from "@tynel/io";
import { formatNumber } from "@tynel/text";

async function run(): Promise<void> {
  // 1. Mutex 互斥与非阻塞 TryLock
  const mu: Mutex = mutexNew();
  const try1 = mutexTryLock(mu);
  const try2 = mutexTryLock(mu);
  mutexUnlock(mu);
  let shared = 0;
  const t1 = taskSpawn<void>(async (_tok): Promise<void> => {
    for (let i = 0; i < 20; i = i + 1) {
      await mutexLock(mu);
      shared = shared + 1;
      mutexUnlock(mu);
    }
  });
  const t2 = taskSpawn<void>(async (_tok): Promise<void> => {
    for (let i = 0; i < 20; i = i + 1) {
      await mutexLock(mu);
      shared = shared + 1;
      mutexUnlock(mu);
    }
  });
  await taskAwait<void>(t1);
  await taskAwait<void>(t2);
  writeStdoutLine(
    "mutex:" + (try1 ? "t" : "f") + ":" + (try2 ? "t" : "f") + ":" + formatNumber(shared),
  );

  // 未锁定时解锁应抛受控 Error
  try {
    mutexUnlock(mu);
    writeStdoutLine("mutex-err:bad");
  } catch (e) {
    writeStdoutLine("mutex-err:" + e.name);
  }

  // 2. RWMutex 多读共享 + 写者优先互斥
  const rw: RWMutex = rwMutexNew();
  const r1 = rwMutexTryRLock(rw);
  const r2 = rwMutexTryRLock(rw);
  const wTry = rwMutexTryLock(rw);
  let rwVal = 0;
  const writer = taskSpawn<void>(async (_tok): Promise<void> => {
    await rwMutexLock(rw);
    rwVal = 77;
    rwMutexUnlock(rw);
  });
  await sleep(10);
  const rWhileWriteWait = rwMutexTryRLock(rw);
  rwMutexRUnlock(rw);
  rwMutexRUnlock(rw);
  await taskAwait<void>(writer);
  await rwMutexRLock(rw);
  const observed = rwVal;
  rwMutexRUnlock(rw);
  writeStdoutLine(
    "rw:" +
      (r1 && r2 ? "rr" : "no") +
      ":" +
      (wTry ? "t" : "f") +
      ":" +
      (rWhileWriteWait ? "t" : "f") +
      ":" +
      formatNumber(observed),
  );

  // 3. WaitGroup
  const wg: WaitGroup = waitGroupNew();
  waitGroupAdd(wg, 3);
  let wgSum = 0;
  const wgMu = mutexNew();
  for (let i = 1; i <= 3; i = i + 1) {
    const val = i * 10;
    taskSpawn<void>(async (_tok): Promise<void> => {
      await sleep(10);
      await mutexLock(wgMu);
      wgSum = wgSum + val;
      mutexUnlock(wgMu);
      waitGroupDone(wg);
    });
  }
  await waitGroupWait(wg);
  writeStdoutLine("wg:" + formatNumber(wgSum));

  // 4. Once
  const once: Once = onceNew();
  const beforeOnce = onceIsDone(once);
  let onceCalls = 0;
  onceDo(once, (): void => {
    onceCalls = onceCalls + 1;
  });
  onceDo(once, (): void => {
    onceCalls = onceCalls + 1;
  });
  writeStdoutLine(
    "once:" +
      (beforeOnce ? "t" : "f") +
      ":" +
      (onceIsDone(once) ? "t" : "f") +
      ":" +
      formatNumber(onceCalls),
  );

  // 5. Semaphore 加权许可
  const sem: Semaphore = semaphoreNew(3);
  const a1 = semaphoreTryAcquire(sem, 2);
  const a2 = semaphoreTryAcquire(sem, 2);
  const waiter = taskSpawn<number>(async (_tok): Promise<number> => {
    await semaphoreAcquire(sem, 2);
    const rem = semaphoreAvailable(sem);
    semaphoreRelease(sem, 2);
    return rem;
  });
  await sleep(10);
  semaphoreRelease(sem, 1);
  const remDuring = await taskAwait<number>(waiter);
  semaphoreRelease(sem, 1);
  writeStdoutLine(
    "sem:" +
      (a1 ? "t" : "f") +
      ":" +
      (a2 ? "t" : "f") +
      ":" +
      formatNumber(remDuring) +
      ":" +
      formatNumber(semaphoreAvailable(sem)),
  );

  // 6. Cond Signal & Broadcast
  const cm: Mutex = mutexNew();
  const cv: Cond = condNew(cm);
  let stage = 0;
  let woken = 0;
  const w1 = taskSpawn<void>(async (_tok): Promise<void> => {
    await mutexLock(cm);
    while (stage < 1) {
      await condWait(cv);
    }
    woken = woken + 1;
    mutexUnlock(cm);
  });
  const w2 = taskSpawn<void>(async (_tok): Promise<void> => {
    await mutexLock(cm);
    while (stage < 2) {
      await condWait(cv);
    }
    woken = woken + 1;
    mutexUnlock(cm);
  });
  await sleep(15);
  await mutexLock(cm);
  stage = 1;
  condSignal(cv);
  mutexUnlock(cm);
  await sleep(15);
  await mutexLock(cm);
  stage = 2;
  condBroadcast(cv);
  mutexUnlock(cm);
  await taskAwait<void>(w1);
  await taskAwait<void>(w2);
  writeStdoutLine("cond:" + formatNumber(woken));

  // Cond 未持锁调用 condWait 应拒绝受控 Error
  try {
    await condWait(cv);
    writeStdoutLine("cond-err:bad");
  } catch (e) {
    writeStdoutLine("cond-err:" + e.name);
  }
}

await run();
