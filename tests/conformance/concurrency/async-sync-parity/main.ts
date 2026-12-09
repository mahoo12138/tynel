import {
  sleep,
  sleepCancellable,
  yieldNow,
  withTimeout,
  cancelSourceNew,
  cancelSourceToken,
  cancelSourceCancel,
  cancelTokenIsCancelled,
  cancelTokenReason,
  cancelTokenThrowIfCancelled,
  deferredNew,
  deferredPromise,
  deferredResolve,
  deferredReject,
  mapConcurrent,
  taskSpawn,
  taskSpawnWithToken,
  taskAwait,
  taskCancel,
  taskIsDone,
  taskIsCancelled,
  taskGroupNew,
  taskGroupWithToken,
  taskGroupToken,
  taskGroupCancel,
  taskGroupSpawn,
  taskGroupWait,
  timerNew,
  timerWait,
  timerReset,
  timerStop,
  timerDestroy,
  tickerNew,
  tickerNext,
  tickerStop,
  tickerDestroy,
  runtimeStats,
} from "@tynel/async";
import type { CancellationToken } from "@tynel/async";
import {
  channelNew,
  channelSend,
  channelTrySend,
  channelRecv,
  channelTryRecv,
  channelClose,
  channelDestroy,
  channelIsClosed,
  channelLen,
  channelCap,
  selectRecv,
  selectSend,
  selectTimeout,
  selectWait,
  selectTry,
  mutexNew,
  mutexLock,
  mutexTryLock,
  mutexUnlock,
  mutexDestroy,
  rwMutexNew,
  rwMutexRLock,
  rwMutexTryRLock,
  rwMutexRUnlock,
  rwMutexLock,
  rwMutexTryLock,
  rwMutexUnlock,
  rwMutexDestroy,
  waitGroupNew,
  waitGroupAdd,
  waitGroupDone,
  waitGroupWait,
  waitGroupDestroy,
  onceNew,
  onceDo,
  onceIsDone,
  onceDestroy,
  semaphoreNew,
  semaphoreAcquire,
  semaphoreTryAcquire,
  semaphoreRelease,
  semaphoreAvailable,
  semaphoreDestroy,
  condNew,
  condWait,
  condSignal,
  condBroadcast,
  condDestroy,
  atomicIntNew,
  atomicIntLoad,
  atomicIntStore,
  atomicIntAdd,
  atomicIntSwap,
  atomicIntCompareAndSwap,
  atomicIntDestroy,
  atomicBoolNew,
  atomicBoolLoad,
  atomicBoolStore,
  atomicBoolSwap,
  atomicBoolCompareAndSwap,
  atomicBoolDestroy,
} from "@tynel/sync";
import type { ChannelRecv } from "@tynel/sync";

async function run(): Promise<void> {
  // 1. sleep, yieldNow, withTimeout, CancellationSource/Token
  await sleep(1);
  await yieldNow();
  const fastVal = await withTimeout(Promise.resolve(7), 200);
  let timedOut = false;
  try {
    await withTimeout(sleep(200), 10);
  } catch (e) {
    timedOut = true;
  }

  const cs = cancelSourceNew();
  const tok = cancelSourceToken(cs);
  const beforeCancel = cancelTokenIsCancelled(tok);
  cancelSourceCancel(cs, "stop-now");
  const afterCancel = cancelTokenIsCancelled(tok);
  const reason = cancelTokenReason(tok) ?? "";
  let threwCancel = false;
  try {
    cancelTokenThrowIfCancelled(tok);
  } catch (e) {
    threwCancel = true;
  }
  let sleepAborted = false;
  try {
    await sleepCancellable(200, tok);
  } catch (e) {
    sleepAborted = true;
  }
  console.log(`cancel=${fastVal}|${timedOut}|${beforeCancel}|${afterCancel}|${reason}|${threwCancel}|${sleepAborted}`);

  // 2. Deferred resolve & reject
  const d1 = deferredNew<number>();
  deferredResolve(d1, 99);
  const d1v = await deferredPromise(d1);
  const d2 = deferredNew<number>();
  deferredReject(d2, new Error("boom"));
  let d2Err = "";
  try {
    await deferredPromise(d2);
  } catch (e) {
    d2Err = e.message;
  }
  console.log(`deferred=${d1v}|${d2Err}`);

  // 3. Task, TaskGroup, mapConcurrent
  const t1 = taskSpawn<number>(async (_t: CancellationToken): Promise<number> => {
    await sleep(2);
    return 42;
  });
  const t1v = await taskAwait(t1);
  const t1Done = taskIsDone(t1);

  const pSrc = cancelSourceNew();
  const t2 = taskSpawnWithToken<number>(cancelSourceToken(pSrc), async (ct: CancellationToken): Promise<number> => {
    await sleepCancellable(200, ct);
    return 1;
  });
  taskCancel(t2, "bye");
  const t2Cancelled = taskIsCancelled(t2);
  let t2Failed = false;
  try {
    await taskAwait(t2);
  } catch (e) {
    t2Failed = true;
  }

  const tgSrc = cancelSourceNew();
  const tg = taskGroupWithToken(2, cancelSourceToken(tgSrc));
  const tgTok = taskGroupToken(tg);
  const tgSum = atomicIntNew(0);
  taskGroupSpawn(tg, async (_ct: CancellationToken): Promise<void> => {
    atomicIntAdd(tgSum, 10);
  });
  taskGroupSpawn(tg, async (_ct: CancellationToken): Promise<void> => {
    atomicIntAdd(tgSum, 20);
  });
  await taskGroupWait(tg);
  const tgAfterWait = cancelTokenIsCancelled(tgTok);

  const tg2 = taskGroupNew(2);
  const tg2Tok = taskGroupToken(tg2);
  const tg2Before = cancelTokenIsCancelled(tg2Tok);
  taskGroupCancel(tg2, "done");
  const tg2After = cancelTokenIsCancelled(tg2Tok);
  await taskGroupWait(tg2);

  const mapped = await mapConcurrent<number, number>([1, 2, 3, 4], 2, async (x: number): Promise<number> => {
    await yieldNow();
    return x * 10;
  });
  console.log(`tasks=${t1v}|${t1Done}|${t2Cancelled}|${t2Failed}|${atomicIntLoad(tgSum)}|${tgAfterWait}|${tg2Before}|${tg2After}|${mapped[0]},${mapped[3]}`);
  atomicIntDestroy(tgSum);

  // 4. Timer, Ticker, RuntimeStats
  const tm1 = timerNew(5);
  const tm1Fired = await timerWait(tm1);
  const tm1Reset = timerReset(tm1, 500);
  const tm1Stopped = timerStop(tm1);
  const tm1AfterStop = await timerWait(tm1);
  timerDestroy(tm1);

  const tk = tickerNew(5);
  const tk1 = await tickerNext(tk);
  tickerStop(tk);
  const tk2 = await tickerNext(tk);
  tickerDestroy(tk);

  const st = runtimeStats();
  const statsOk = st.cpuCount >= 1 && st.gcCount >= 0 && st.heapAllocBytes >= 0 && st.heapObjects >= 0;
  console.log(`time=${tm1Fired}|${tm1Reset}|${tm1Stopped}|${tm1AfterStop}|${tk1}|${tk2}|${statsOk}`);

  // 5. AtomicInt & AtomicBool
  const ai = atomicIntNew(5);
  atomicIntStore(ai, 10);
  const aiAdd = atomicIntAdd(ai, 7);
  const aiSwap = atomicIntSwap(ai, 20);
  const aiCas1 = atomicIntCompareAndSwap(ai, 99, 100);
  const aiCas2 = atomicIntCompareAndSwap(ai, 20, 30);
  const aiFinal = atomicIntLoad(ai);
  atomicIntDestroy(ai);

  const ab = atomicBoolNew(false);
  atomicBoolStore(ab, true);
  const abSwap = atomicBoolSwap(ab, false);
  const abCas1 = atomicBoolCompareAndSwap(ab, true, false);
  const abCas2 = atomicBoolCompareAndSwap(ab, false, true);
  const abFinal = atomicBoolLoad(ab);
  atomicBoolDestroy(ab);
  console.log(`atomic=${aiAdd}|${aiSwap}|${aiCas1}|${aiCas2}|${aiFinal}|${abSwap}|${abCas1}|${abCas2}|${abFinal}`);

  // 6. Mutex, RWMutex, WaitGroup, Once, Semaphore, Cond
  const mu = mutexNew();
  const muTry1 = mutexTryLock(mu);
  const muTry2 = mutexTryLock(mu);
  mutexUnlock(mu);
  await mutexLock(mu);
  mutexUnlock(mu);
  mutexDestroy(mu);

  const rw = rwMutexNew();
  const rwTryR = rwMutexTryRLock(rw);
  await rwMutexRLock(rw);
  const rwTryWWhileR = rwMutexTryLock(rw);
  rwMutexRUnlock(rw);
  rwMutexRUnlock(rw);
  await rwMutexLock(rw);
  rwMutexUnlock(rw);
  rwMutexDestroy(rw);

  const wg = waitGroupNew();
  const wgVal = atomicIntNew(0);
  waitGroupAdd(wg, 2);
  const wgG = taskGroupNew(2);
  taskGroupSpawn(wgG, async (_ct: CancellationToken): Promise<void> => {
    atomicIntAdd(wgVal, 3);
    waitGroupDone(wg);
  });
  taskGroupSpawn(wgG, async (_ct: CancellationToken): Promise<void> => {
    atomicIntAdd(wgVal, 4);
    waitGroupDone(wg);
  });
  await waitGroupWait(wg);
  await taskGroupWait(wgG);
  const wgFinal = atomicIntLoad(wgVal);
  atomicIntDestroy(wgVal);
  waitGroupDestroy(wg);

  const once = onceNew();
  let onceCount = 0;
  const onceBefore = onceIsDone(once);
  onceDo(once, (): void => {
    onceCount = onceCount + 1;
  });
  onceDo(once, (): void => {
    onceCount = onceCount + 1;
  });
  const onceAfter = onceIsDone(once);
  onceDestroy(once);

  const sem = semaphoreNew(2);
  const semTry1 = semaphoreTryAcquire(sem, 1);
  const semAvail1 = semaphoreAvailable(sem);
  await semaphoreAcquire(sem, 1);
  const semTry2 = semaphoreTryAcquire(sem, 1);
  semaphoreRelease(sem, 2);
  const semAvail2 = semaphoreAvailable(sem);
  semaphoreDestroy(sem);

  const cmu = mutexNew();
  const cond = condNew(cmu);
  const ready = atomicBoolNew(false);
  const cTask = taskSpawn<void>(async (_ct: CancellationToken): Promise<void> => {
    await sleep(5);
    await mutexLock(cmu);
    atomicBoolStore(ready, true);
    condSignal(cond);
    mutexUnlock(cmu);
  });
  await mutexLock(cmu);
  while (!atomicBoolLoad(ready)) {
    await condWait(cond);
  }
  const condReady = atomicBoolLoad(ready);
  condBroadcast(cond);
  mutexUnlock(cmu);
  await taskAwait(cTask);
  atomicBoolDestroy(ready);
  condDestroy(cond);
  mutexDestroy(cmu);

  console.log(`sync=${muTry1}|${muTry2}|${rwTryR}|${rwTryWWhileR}|${wgFinal}|${onceBefore}|${onceAfter}|${onceCount}|${semTry1}|${semAvail1}|${semTry2}|${semAvail2}|${condReady}`);

  // 7. Channel & Select
  const ch = channelNew<number>(2);
  const cCap = channelCap(ch);
  const ts1 = channelTrySend(ch, 100);
  const ts2 = channelTrySend(ch, 200);
  const ts3 = channelTrySend(ch, 300);
  const cLen = channelLen(ch);
  const tr1 = channelTryRecv(ch);
  let selGot = 0;
  const selTryIdx = selectTry([
    selectRecv<number>(ch, (r: ChannelRecv<number>): void => {
      if (r.ok && r.value !== undefined) {
        selGot = r.value;
      }
    }),
  ]);
  const ch2 = channelNew<number>(1);
  let sentCb = false;
  const selSendIdx = await selectWait([
    selectSend<number>(ch2, 77, (): void => {
      sentCb = true;
    }),
  ]);
  const ch2r = await channelRecv(ch2);
  let toCb = false;
  const selToIdx = await selectWait([
    selectRecv<number>(ch, (_r: ChannelRecv<number>): void => {}),
    selectTimeout(5, (): void => {
      toCb = true;
    }),
  ]);
  channelClose(ch);
  const closedFlag = channelIsClosed(ch);
  channelDestroy(ch);
  channelDestroy(ch2);
  console.log(`chan=${cCap}|${ts1}|${ts2}|${ts3}|${cLen}|${tr1.value ?? -1}|${selTryIdx}:${selGot}|${selSendIdx}:${sentCb}:${ch2r.value ?? -1}|${selToIdx}:${toCb}|${closedFlag}`);
}

await run();
