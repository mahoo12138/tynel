import {
  cancelSourceCancel,
  cancelSourceNew,
  cancelSourceToken,
  cancelTokenIsCancelled,
  sleep,
  sleepCancellable,
  taskAwait,
  taskCancel,
  taskGroupCancel,
  taskGroupNew,
  taskGroupSpawn,
  taskGroupToken,
  taskGroupWait,
  taskGroupWithToken,
  taskIsCancelled,
  taskIsDone,
  taskSpawn,
  taskSpawnWithToken,
} from "@tynel/async";
import type { CancellationToken, Task, TaskGroup } from "@tynel/async";

async function runAll(): Promise<void> {
  // 1. taskSpawn<number> + taskAwait + taskIsDone / taskIsCancelled
  const t1: Task<number> = taskSpawn(async (tok: CancellationToken): Promise<number> => {
    await sleepCancellable(15, tok);
    return 42;
  });
  const v1: number = await taskAwait(t1);
  console.log("t1:" + (v1 === 42 ? "42" : "bad") + ":" + (taskIsDone(t1) ? "done" : "pending") + ":" + (taskIsCancelled(t1) ? "canc" : "ok"));

  // 2. taskSpawn<void> + taskCancel
  const t2: Task<void> = taskSpawn(async (tok: CancellationToken): Promise<void> => {
    await sleepCancellable(500, tok);
  });
  taskCancel(t2, "stop-t2");
  try {
    await taskAwait(t2);
    console.log("t2:unexpected");
  } catch (e) {
    console.log("t2:" + e.name + ":" + e.message + ":" + (taskIsCancelled(t2) ? "canc" : "no"));
  }

  // 3. taskSpawnWithToken parent -> child cancellation propagation
  const src = cancelSourceNew();
  const parentTok = cancelSourceToken(src);
  const t3: Task<string> = taskSpawnWithToken(parentTok, async (tok: CancellationToken): Promise<string> => {
    await sleepCancellable(500, tok);
    return "never";
  });
  cancelSourceCancel(src, "parent-stop");
  try {
    await taskAwait(t3);
    console.log("t3:unexpected");
  } catch (e) {
    console.log("t3:" + e.name + ":" + e.message + ":" + (taskIsCancelled(t3) ? "canc" : "no"));
  }

  // 4. TaskGroup bounded concurrency (limit = 2)
  const g1: TaskGroup = taskGroupNew(2);
  let completed = 0;
  for (let i = 0; i < 6; i++) {
    taskGroupSpawn(g1, async (tok: CancellationToken): Promise<void> => {
      await sleepCancellable(10, tok);
      completed += 1;
    });
  }
  await taskGroupWait(g1);
  console.log("g1:" + (completed === 6 ? "6" : "bad"));

  // 5. TaskGroup fail-fast: one child fails -> sibling cancelled, wait rejects with first error
  const g2 = taskGroupNew(0);
  let siblingCancelled = false;
  taskGroupSpawn(g2, async (tok: CancellationToken): Promise<void> => {
    try {
      await sleepCancellable(500, tok);
    } catch (e) {
      siblingCancelled = true;
    }
  });
  taskGroupSpawn(g2, async (_tok: CancellationToken): Promise<void> => {
    await sleep(15);
    throw new Error("child-fail");
  });
  try {
    await taskGroupWait(g2);
    console.log("g2:unexpected");
  } catch (e) {
    console.log("g2:" + e.message + ":" + (siblingCancelled ? "sib-aborted" : "sib-ok") + ":" + (cancelTokenIsCancelled(taskGroupToken(g2)) ? "tok-canc" : "tok-ok"));
  }

  // 6. taskGroupWithToken + taskGroupCancel
  const src2 = cancelSourceNew();
  const g3 = taskGroupWithToken(0, cancelSourceToken(src2));
  let g3Aborted = false;
  taskGroupSpawn(g3, async (tok: CancellationToken): Promise<void> => {
    try {
      await sleepCancellable(500, tok);
    } catch (e) {
      g3Aborted = true;
    }
  });
  await sleep(15);
  taskGroupCancel(g3, "manual-group-stop");
  await taskGroupWait(g3);
  console.log("g3:" + (g3Aborted ? "aborted" : "no"));

  // 7. Invalid limit throws RangeError; spawning after wait throws Error
  try {
    taskGroupNew(-1);
    console.log("bad-limit:unexpected");
  } catch (e) {
    console.log("bad-limit:" + e.name);
  }
  try {
    taskGroupSpawn(g1, async (_tok: CancellationToken): Promise<void> => {
      await sleep(1);
    });
    console.log("closed-spawn:unexpected");
  } catch (e) {
    console.log("closed-spawn:" + e.name);
  }
}

await runAll();
