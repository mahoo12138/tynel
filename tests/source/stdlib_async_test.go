package sourcetest

import (
	"strings"
	"testing"
)

// TestS82StdlibAsyncFullAPI 验证 @tynel/async 全部 15 项原生绑定：
// sleep、yieldNow、withTimeout（含 Promise<T> 与 Promise<void>）、
// CancellationSource/CancellationToken/sleepCancellable、Deferred<T> 与 mapConcurrent。
func TestS82StdlibAsyncFullAPI(t *testing.T) {
	root := repoRoot(t)
	h := ensureHost(t, root)

	src := `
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
} from "@tynel/async";
import { monotonicMs } from "@tynel/time";

async function delayedDouble(x: number): Promise<number> {
  await sleep(10);
  return x * 2;
}

async function run(): Promise<void> {
  // 1. sleep 与 yieldNow
  const t0 = monotonicMs();
  await sleep(20);
  console.log(monotonicMs() - t0 >= 10);
  await yieldNow();
  console.log("yield-ok");

  // 2. withTimeout：快速完成与超时拒绝（含 Promise<void>）
  const fastVal = await withTimeout(delayedDouble(21), 500);
  console.log(fastVal);
  try {
    await withTimeout(sleep(300), 20);
    console.log("UNREACHABLE-TIMEOUT");
  } catch (e) {
    console.log("timeout:" + e.message);
  }

  // 3. CancellationSource / CancellationToken / sleepCancellable
  const src = cancelSourceNew();
  const tok = cancelSourceToken(src);
  console.log(cancelTokenIsCancelled(tok));
  console.log(cancelTokenReason(tok) === undefined);
  cancelTokenThrowIfCancelled(tok);

  const canceller = async (): Promise<void> => {
    await sleep(15);
    cancelSourceCancel(src, "stop-now");
    cancelSourceCancel(src, "ignored-second");
  };
  const cancelTask = canceller();
  try {
    await sleepCancellable(500, tok);
    console.log("UNREACHABLE-CANCEL");
  } catch (e) {
    console.log("cancel:" + e.name + ":" + e.message);
  }
  await cancelTask;
  console.log(cancelTokenIsCancelled(tok));
  const reason = cancelTokenReason(tok);
  console.log(reason !== undefined ? reason : "none");
  try {
    cancelTokenThrowIfCancelled(tok);
    console.log("UNREACHABLE-THROW");
  } catch (e) {
    console.log("throwIf:" + e.name + ":" + e.message);
  }

  // 4. Deferred<T>：resolve 与 reject
  const d1 = deferredNew<number>();
  const resolver = async (): Promise<void> => {
    await sleep(10);
    deferredResolve(d1, 99);
    deferredResolve(d1, 100);
  };
  const rTask = resolver();
  console.log(await deferredPromise(d1));
  await rTask;

  const d2 = deferredNew<string>();
  deferredReject(d2, new TypeError("deferred-err"));
  try {
    await deferredPromise(d2);
    console.log("UNREACHABLE-DEF-REJ");
  } catch (e) {
    console.log("defRej:" + e.name + ":" + e.message);
  }

  // 5. mapConcurrent：保序返回与错误传播
  const inputs: number[] = [1, 2, 3, 4, 5, 6];
  const mapped = await mapConcurrent<number, number>(inputs, 2, async (x: number): Promise<number> => {
    await sleep(5);
    return x * 10;
  });
  console.log(mapped.length);
  let sum = 0;
  for (let i = 0; i < mapped.length; i = i + 1) {
    sum = sum + mapped[i];
  }
  console.log(sum);

  try {
    await mapConcurrent<number, number>([1, 2, 3], 2, async (x: number): Promise<number> => {
      if (x === 2) {
        throw new RangeError("bad-2");
      }
      return x;
    });
    console.log("UNREACHABLE-MAP-ERR");
  } catch (e) {
    console.log("mapErr:" + e.name + ":" + e.message);
  }
}

await run();
`
	bin := buildInlineSource(t, root, h, "s82-stdlib-async", src)
	stdout, stderr, code := runBinaryFull(t, bin, nil)
	if code != 0 {
		t.Fatalf("s82-stdlib-async 退出 %d，stderr=%s", code, stderr)
	}
	want := strings.Join([]string{
		"true",
		"yield-ok",
		"42",
		"timeout:timeout",
		"false",
		"true",
		"cancel:AbortError:stop-now",
		"true",
		"stop-now",
		"throwIf:AbortError:stop-now",
		"99",
		"defRej:TypeError:deferred-err",
		"6",
		"210",
		"mapErr:RangeError:bad-2",
	}, "\n") + "\n"
	if stdout != want {
		t.Fatalf("输出不符：\ngot:\n%s\nwant:\n%s", stdout, want)
	}
}

// TestS82GCVisibleAsyncStdlib 在激进 GC（GOGC=1）下反复使用 mapConcurrent、
// CancellationSource/Token 与 Deferred<T>，验证全部异步句柄对 Go GC 100% 可见。
func TestS82GCVisibleAsyncStdlib(t *testing.T) {
	root := repoRoot(t)
	h := ensureHost(t, root)

	src := `
import {
  yieldNow,
  deferredNew,
  deferredPromise,
  deferredResolve,
  cancelSourceNew,
  cancelSourceToken,
  cancelSourceCancel,
  cancelTokenReason,
  mapConcurrent,
} from "@tynel/async";

async function run(): Promise<void> {
  let total = 0;
  const batch: number[] = [0, 1, 2, 3, 4, 5, 6, 7, 8, 9];
  for (let round = 0; round < 5; round = round + 1) {
    const res = await mapConcurrent<number, number>(batch, 4, async (i: number): Promise<number> => {
      await yieldNow();
      const d = deferredNew<string>();
      deferredResolve(d, ` + "`r${round}-i${i}`" + `);
      const s = await deferredPromise(d);
      const c = cancelSourceNew();
      const tok = cancelSourceToken(c);
      cancelSourceCancel(c, s);
      const r = cancelTokenReason(tok);
      return r !== undefined ? r.length : 0;
    });
    for (let j = 0; j < res.length; j = j + 1) {
      total = total + res[j];
    }
  }
  console.log(total);
}

await run();
`
	bin := buildInlineSource(t, root, h, "s82-gc-async-stdlib", src)
	stdout, stderr, code := runBinaryFull(t, bin, []string{"GOGC=1", "GOMAXPROCS=2"})
	if code != 0 {
		t.Fatalf("s82-gc-async-stdlib 退出 %d，stderr=%s", code, stderr)
	}
	// 每项字符串 "rX-iY" 长度均为 5，共 5 * 10 = 50 项 -> 250
	const want = "250\n"
	if stdout != want {
		t.Fatalf("GOGC=1 输出 %q，期望 %q", stdout, want)
	}
}
