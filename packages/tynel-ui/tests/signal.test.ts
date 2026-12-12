import {
  assertEqualNumber, assertEqualString, assertEqualBool, assertTrue
} from "@tynel/test";
import {
  createSignal, createNumberSignal, createBoolMemo,
  createEffect, onCleanup, batch, untrack, createRootVoid
} from "../src/index.ts";

export function testSignalGetPeekSetUpdate(): void {
  const count = createNumberSignal(10);
  assertEqualNumber(count.get(), 10);
  assertEqualNumber(count.peek(), 10);

  let runs = 0;
  let observed = 0;
  const eff = createEffect(() => {
    runs = runs + 1;
    observed = count.get();
  });

  assertEqualNumber(runs, 1);
  assertEqualNumber(observed, 10);

  // 同值写入不触发重算
  count.set(10);
  assertEqualNumber(runs, 1);

  count.set(25);
  assertEqualNumber(runs, 2);
  assertEqualNumber(observed, 25);

  count.update((v) => v + 5);
  assertEqualNumber(runs, 3);
  assertEqualNumber(observed, 30);

  eff.dispose();
  count.set(99);
  assertEqualNumber(runs, 3);
}

export function testMemoCachingAndDeduplication(): void {
  const num = createNumberSignal(2);
  let memoRuns = 0;
  const isEven = createBoolMemo(() => {
    memoRuns = memoRuns + 1;
    return num.get() % 2 === 0;
  });

  let downstreamRuns = 0;
  let lastEven = false;
  const eff = createEffect(() => {
    downstreamRuns = downstreamRuns + 1;
    lastEven = isEven.get();
  });

  // Memo 初始化仅求值一次
  assertEqualNumber(memoRuns, 1);
  assertEqualNumber(downstreamRuns, 1);
  assertEqualBool(lastEven, true);

  // 2 -> 4：Memo 重新求值但结果仍为 true，下游不重复触发
  num.set(4);
  assertEqualNumber(memoRuns, 2);
  assertEqualNumber(downstreamRuns, 1);

  // 4 -> 5：结果变为 false，下游触发一次
  num.set(5);
  assertEqualNumber(memoRuns, 3);
  assertEqualNumber(downstreamRuns, 2);
  assertEqualBool(lastEven, false);

  eff.dispose();
  isEven.dispose();
}

export function testBatchDiamondSingleFlush(): void {
  const a = createSignal<number>(1);
  const b = createSignal<number>(2);
  let effectRuns = 0;
  let sum = 0;

  const eff = createEffect(() => {
    effectRuns = effectRuns + 1;
    sum = a.get() + b.get();
  });

  assertEqualNumber(effectRuns, 1);
  assertEqualNumber(sum, 3);

  // 批量更新多个上游信号，下游仅合并刷新一次
  batch(() => {
    a.set(10);
    b.set(20);
    a.set(100);
  });

  assertEqualNumber(effectRuns, 2);
  assertEqualNumber(sum, 120);

  eff.dispose();
}

export function testDynamicBranchRetracking(): void {
  const useLeft = createSignal<boolean>(true);
  const left = createSignal<string>("L1");
  const right = createSignal<string>("R1");

  let runs = 0;
  let out = "";
  const eff = createEffect(() => {
    runs = runs + 1;
    if (useLeft.get()) {
      out = left.get();
    } else {
      out = right.get();
    }
  });

  assertEqualNumber(runs, 1);
  assertEqualString(out, "L1");

  // 当前在 left 分支，修改 right 不应触发
  right.set("R2");
  assertEqualNumber(runs, 1);

  // 切换到 right 分支
  useLeft.set(false);
  assertEqualNumber(runs, 2);
  assertEqualString(out, "R2");

  // 切换后修改 left 不应再触发（旧依赖已彻底摘除）
  left.set("L2");
  assertEqualNumber(runs, 2);

  right.set("R3");
  assertEqualNumber(runs, 3);
  assertEqualString(out, "R3");

  eff.dispose();
}

export function testUntrack(): void {
  const tracked = createSignal<number>(1);
  const ignored = createSignal<number>(100);
  let runs = 0;
  let total = 0;

  const eff = createEffect(() => {
    runs = runs + 1;
    const t = tracked.get();
    const ig = untrack<number>(() => ignored.get());
    total = t + ig;
  });

  assertEqualNumber(runs, 1);
  assertEqualNumber(total, 101);

  ignored.set(200);
  assertEqualNumber(runs, 1);

  tracked.set(2);
  assertEqualNumber(runs, 2);
  assertEqualNumber(total, 202);

  eff.dispose();
}

export function testCreateRootAndOnCleanupZeroLeak(): void {
  const sig = createSignal<number>(0);
  let effectRuns = 0;
  let cleanupRuns = 0;
  let disposeRoot: () => void = () => {};

  createRootVoid((dispose) => {
    disposeRoot = dispose;
    createEffect(() => {
      const v = sig.get();
      effectRuns = effectRuns + 1 + (v - v);
      onCleanup(() => {
        cleanupRuns = cleanupRuns + 1;
      });
    });
  });

  assertEqualNumber(effectRuns, 1);
  assertEqualNumber(cleanupRuns, 0);

  sig.set(1);
  assertEqualNumber(effectRuns, 2);
  assertEqualNumber(cleanupRuns, 1);

  disposeRoot();
  assertEqualNumber(cleanupRuns, 2);

  // 释放后彻底零泄漏：再次修改上游信号不触发任何执行或清理
  sig.set(2);
  sig.set(3);
  assertEqualNumber(effectRuns, 2);
  assertEqualNumber(cleanupRuns, 2);
  assertTrue(true);
}
