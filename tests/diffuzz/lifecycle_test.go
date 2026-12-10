package diffuzz

import (
	"strings"
	"testing"

	"github.com/Mahoo12138/tynel/internal/host"
	"github.com/Mahoo12138/tynel/internal/toolchain"
)

// TestAsyncExceptionAndResourceLifecycle2x2 验证 Stage 26.3 七项异步、异常与资源生命周期不变量：
// 1. Cancellation：取消令牌与 TaskGroup 级联取消传播；
// 2. Task Lifetime：任务完成/取消后 runtimeStats().activeTasks === 0；
// 3. Resource Lifetime：using 与 await using 在正常返回与异常展开下严格按 LIFO 释放；
// 4. Error Propagation：跨 async/await 边界的 try/catch/finally 异常传播与重抛；
// 5. GC Visibility：高频分配触发 GC 后，闭包、异步帧与异常捕获对象依然完好；
// 6. Handle Lifetime：destroy 后再次操作句柄必须确定性抛出错误而非崩溃/UAF；
// 7. Happens-Before：通过 Channel 与 Mutex 建立跨任务内存可见性。
func TestAsyncExceptionAndResourceLifecycle2x2(t *testing.T) {
	root := locateRepoRoot(t)
	h, err := host.Ensure(root, toolchain.Exec{}, nil)
	if err != nil {
		t.Fatalf("前端宿主不可用: %v", err)
	}

	rawSrc := `
import {
  sleep,
  sleepCancellable,
  yieldNow,
  cancelSourceNew,
  cancelSourceToken,
  cancelSourceCancel,
  cancelTokenIsCancelled,
  taskSpawn,
  taskSpawnWithToken,
  taskAwait,
  taskCancel,
  taskGroupWithToken,
  taskGroupSpawn,
  taskGroupWait,
  runtimeStats,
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
  atomicIntNew,
  atomicIntAdd,
  atomicIntLoad,
  atomicIntDestroy,
} from "@tynel/sync";

interface TraceBuf {
  text: string;
}

function appendTrace(buf: TraceBuf, entry: string): void {
  if (buf.text.length === 0) {
    buf.text = entry;
  } else {
    buf.text = buf.text + "|" + entry;
  }
}

class SyncGuard {
  name: string;
  buf: TraceBuf;
  constructor(name: string, buf: TraceBuf) {
    this.name = name;
    this.buf = buf;
    appendTrace(this.buf, "open:" + name);
  }
  [Symbol.dispose](): void {
    appendTrace(this.buf, "close:" + this.name);
  }
}

class AsyncGuard {
  name: string;
  buf: TraceBuf;
  constructor(name: string, buf: TraceBuf) {
    this.name = name;
    this.buf = buf;
    appendTrace(this.buf, "aopen:" + name);
  }
  async [Symbol.asyncDispose](): Promise<void> {
    await yieldNow();
    appendTrace(this.buf, "aclose:" + this.name);
  }
}

async function failingLeaf(tag: string): Promise<number> {
  await yieldNow();
  throw new RangeError("leaf:" + tag);
}

async function propagateChain(): Promise<string> {
  const trace: TraceBuf = { text: "" };
  try {
    try {
      await failingLeaf("boom");
    } catch (e) {
      appendTrace(trace, "inner:" + e.message);
      throw new Error("rethrow:" + e.message);
    } finally {
      appendTrace(trace, "inner-finally");
    }
  } catch (e2) {
    appendTrace(trace, "outer:" + e2.message);
  } finally {
    appendTrace(trace, "outer-finally");
  }
  return trace.text;
}

async function runUsingUnwind(): Promise<string> {
  const log: TraceBuf = { text: "" };
  try {
    using g1 = new SyncGuard("s1", log);
    await using g2 = new AsyncGuard("a1", log);
    {
      using g3 = new SyncGuard("s2", log);
      throw new Error("unwind");
    }
  } catch (e) {
    appendTrace(log, "caught:" + e.message);
  }
  return log.text;
}

async function runGCVisibility(): Promise<string> {
  const secret = { tag: "alive", num: 4242 };
  const getter = (): string => ^${secret.tag}:${secret.num}^;
  let caughtMsg = "";
  try {
    throw new Error("gc-err:" + getter());
  } catch (e) {
    let checksum = 0;
    for (let i = 0; i < 4000; i++) {
      const tmp = { x: i, s: ^iter-${i}^ };
      checksum = checksum + (tmp.x % 7);
    }
    await yieldNow();
    caughtMsg = ^${e.message}|${getter()}|${checksum > 0}^;
  }
  return caughtMsg;
}

async function runAll(): Promise<void> {
  // 1 & 2. Cancellation propagation + Task Lifetime (activeTasks === 0)
  const parentSrc = cancelSourceNew();
  const parentTok = cancelSourceToken(parentSrc);
  const tg = taskGroupWithToken(4, parentTok);
  let childCancelled = false;
  taskGroupSpawn(tg, async (ct: CancellationToken): Promise<void> => {
    try {
      await sleepCancellable(500, ct);
    } catch (_e) {
      childCancelled = cancelTokenIsCancelled(ct);
    }
  });
  await sleep(5);
  cancelSourceCancel(parentSrc, "parent-abort");
  await taskGroupWait(tg);

  const lone = taskSpawnWithToken<number>(cancelSourceToken(cancelSourceNew()), async (ct: CancellationToken): Promise<number> => {
    await sleepCancellable(500, ct);
    return 1;
  });
  taskCancel(lone, "direct-cancel");
  let loneRejected = false;
  try {
    await taskAwait(lone);
  } catch (_e) {
    loneRejected = true;
  }
  const activeAfterCancel = runtimeStats().activeTasks;
  console.log(^cancel_lifetime=${childCancelled}|${loneRejected}|active=${activeAfterCancel}^);

  // 3. Resource Lifetime (using + await using LIFO under unwind)
  console.log(^using_unwind=${await runUsingUnwind()}^);

  // 4. Error Propagation across async/await
  console.log(^error_prop=${await propagateChain()}^);

  // 5. GC Visibility across closures, async frames & caught errors
  console.log(^gc_vis=${await runGCVisibility()}^);

  // 6. Handle Lifetime (post-destroy deterministic error)
  const mu = mutexNew();
  mutexDestroy(mu);
  let muPostDestroyThrew = false;
  try {
    await mutexLock(mu);
  } catch (_e) {
    muPostDestroyThrew = true;
  }
  const chDead = channelNew<number>(1);
  channelDestroy(chDead);
  let chPostDestroyThrew = false;
  try {
    await channelSend(chDead, 1);
  } catch (_e) {
    chPostDestroyThrew = true;
  }
  const aiDead = atomicIntNew(1);
  atomicIntDestroy(aiDead);
  let aiPostDestroyThrew = false;
  try {
    atomicIntLoad(aiDead);
  } catch (_e) {
    aiPostDestroyThrew = true;
  }
  console.log(^handle_lifetime=${muPostDestroyThrew}|${chPostDestroyThrew}|${aiPostDestroyThrew}^);

  // 7. Happens-Before across tasks via Mutex + Channel + AtomicInt
  const hbMu = mutexNew();
  const hbCh = channelNew<number>(4);
  const hbSum = atomicIntNew(0);
  const shared = { v: 0 };

  const producer = taskSpawn<void>(async (_ct: CancellationToken): Promise<void> => {
    for (let i = 1; i <= 5; i++) {
      await mutexLock(hbMu);
      shared.v = shared.v + i;
      const snap = shared.v;
      mutexUnlock(hbMu);
      await channelSend(hbCh, snap);
    }
    channelClose(hbCh);
  });

  const consumer = taskSpawn<number>(async (_ct: CancellationToken): Promise<number> => {
    let last = 0;
    while (true) {
      const r = await channelRecv(hbCh);
      if (!r.ok) break;
      await mutexLock(hbMu);
      const seen = shared.v;
      mutexUnlock(hbMu);
      if (seen >= (r.value ?? 0)) {
        atomicIntAdd(hbSum, 1);
      }
      last = r.value ?? 0;
    }
    return last;
  });

  await taskAwait(producer);
  const lastSnap = await taskAwait(consumer);
  const hbCount = atomicIntLoad(hbSum);
  atomicIntDestroy(hbSum);
  channelDestroy(hbCh);
  mutexDestroy(hbMu);
  const finalActive = runtimeStats().activeTasks;
  console.log(^happens_before=${lastSnap}|${hbCount}|final_active=${finalActive}^);
}

await runAll();
`
	src := strings.ReplaceAll(rawSrc, "^", "`")

	res := RunDifferential(root, h, src)
	if !res.OK {
		t.Fatalf("2×2 生命周期一致性差分失败 [stage=%s]: %s\ngofork:\n%s\nc99:\n%s",
			res.Stage, res.Reason, res.GoForkStdout, res.C99Stdout)
	}

	wantLines := []string{
		"cancel_lifetime=true|true|active=0",
		"using_unwind=open:s1|aopen:a1|open:s2|close:s2|aclose:a1|close:s1|caught:unwind",
		"error_prop=inner:leaf:boom|inner-finally|outer:rethrow:leaf:boom|outer-finally",
		"gc_vis=gc-err:alive:4242|alive:4242|true",
		"handle_lifetime=true|true|true",
		"happens_before=15|5|final_active=0",
	}
	want := strings.Join(wantLines, "\n") + "\n"
	if res.GoForkStdout != want {
		t.Fatalf("生命周期输出与规范不符:\ngot:\n%s\nwant:\n%s", res.GoForkStdout, want)
	}
}
