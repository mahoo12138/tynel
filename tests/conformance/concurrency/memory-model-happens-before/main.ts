import {
  taskSpawn,
  taskAwait,
  taskGroupNew,
  taskGroupSpawn,
  taskGroupWait,
  yieldNow,
} from "@tynel/async";
import type { CancellationToken } from "@tynel/async";
import {
  channelNew,
  channelSend,
  channelRecv,
  channelClose,
  channelDestroy,
  mutexNew,
  mutexLock,
  mutexUnlock,
  mutexDestroy,
  waitGroupNew,
  waitGroupAdd,
  waitGroupDone,
  waitGroupWait,
  waitGroupDestroy,
  onceNew,
  onceDo,
  onceDestroy,
  atomicBoolNew,
  atomicBoolLoad,
  atomicBoolStore,
  atomicBoolDestroy,
} from "@tynel/sync";

class SharedState {
  value: number;
  note: string;
  constructor() {
    this.value = 0;
    this.note = "";
  }
}

async function run(): Promise<void> {
  // 1. Spawn / Await Happens-Before：派生前写入对子任务可见，子任务写入对 await 恢复后可见
  const s1 = new SharedState();
  s1.value = 10;
  s1.note = "before-spawn";
  const t1 = taskSpawn<void>(async (_tok: CancellationToken): Promise<void> => {
    if (s1.value === 10 && s1.note === "before-spawn") {
      s1.value = 42;
      s1.note = "after-child";
    }
  });
  await taskAwait(t1);
  console.log(`spawn-join=${s1.value}:${s1.note}`);

  // 2. Mutex Happens-Before：多任务通过 Mutex 串行更新非原子共享对象字段
  const mu = mutexNew();
  const acc = new SharedState();
  const grp = taskGroupNew(4);
  for (let i = 1; i <= 4; i++) {
    const delta = i * 10;
    taskGroupSpawn(grp, async (_tok: CancellationToken): Promise<void> => {
      await mutexLock(mu);
      const cur = acc.value;
      await yieldNow();
      acc.value = cur + delta;
      mutexUnlock(mu);
    });
  }
  await taskGroupWait(grp);
  mutexDestroy(mu);
  console.log(`mutex=${acc.value}`);

  // 3. Channel Send-Before-Recv & Close-Before-Closed Happens-Before
  const ch = channelNew<number>(1);
  const payload = new SharedState();
  const producer = taskSpawn<void>(async (_tok: CancellationToken): Promise<void> => {
    payload.value = 777;
    payload.note = "sent";
    await channelSend(ch, 1);
    payload.note = "closing";
    channelClose(ch);
  });
  const first = await channelRecv(ch);
  const seenVal = first.ok ? payload.value : -1;
  const second = await channelRecv(ch);
  const seenClosedNote = second.closed ? payload.note : "bad";
  await taskAwait(producer);
  channelDestroy(ch);
  console.log(`channel=${seenVal}:${seenClosedNote}`);

  // 4. WaitGroup Done-Before-Wait & Once Happens-Before
  const wg = waitGroupNew();
  const once = onceNew();
  const initState = new SharedState();
  waitGroupAdd(wg, 3);
  const wgGrp = taskGroupNew(3);
  for (let k = 0; k < 3; k++) {
    taskGroupSpawn(wgGrp, async (_tok: CancellationToken): Promise<void> => {
      onceDo(once, (): void => {
        initState.value += 1;
        initState.note = "once-ready";
      });
      waitGroupDone(wg);
    });
  }
  await waitGroupWait(wg);
  await taskGroupWait(wgGrp);
  onceDestroy(once);
  waitGroupDestroy(wg);
  console.log(`wg-once=${initState.value}:${initState.note}`);

  // 5. Atomic SeqCst Publish-Subscribe Happens-Before
  const ready = atomicBoolNew(false);
  const pub = new SharedState();
  const pubTask = taskSpawn<void>(async (_tok: CancellationToken): Promise<void> => {
    pub.value = 999;
    pub.note = "published";
    atomicBoolStore(ready, true);
  });
  while (!atomicBoolLoad(ready)) {
    await yieldNow();
  }
  console.log(`atomic-hb=${pub.value}:${pub.note}`);
  await taskAwait(pubTask);
  atomicBoolDestroy(ready);
}

await run();
