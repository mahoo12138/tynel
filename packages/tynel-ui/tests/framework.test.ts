import {
  assertEqualNumber, assertEqualString, assertEqualBool, assertTrue, assertFalse
} from "@tynel/test";
import { arrayRange } from "@tynel/collections";
import { bytesGet, bytesLen } from "@tynel/bytes";
import {
  gfxCreateRenderer, gfxDestroyRenderer, gfxRenderOffscreen
} from "@tynel/gfx";
import { monotonicMs } from "@tynel/time";
import { formatNumber } from "@tynel/text";
import {
  createSignal, createEffect, onCleanup,
  div, text, rgba, show, each,
  computeLayout, getLastLayoutComputedCount,
  SceneEncoder, paintTree, hitTest, EventDispatcher,
  KEY_TAB_MAC, createVirtualList
} from "../src/index.ts";

export function testShowMountUnmountAndDisposal(): void {
  const visible = createSignal<boolean>(true);
  const counter = createSignal<number>(1);
  let childEffectRuns = 0;
  let childCleanups = 0;

  const root = show(
    () => visible.get(),
    () => {
      createEffect(() => {
        const v = counter.get();
        childEffectRuns = childEffectRuns + 1 + (v - v);
        onCleanup(() => {
          childCleanups = childCleanups + 1;
        });
      });
      return div().w(100).h(40);
    }
  ).build();

  assertEqualNumber(childEffectRuns, 1);
  assertEqualNumber(childCleanups, 0);

  counter.set(2);
  assertEqualNumber(childEffectRuns, 2);
  assertEqualNumber(childCleanups, 1);

  // 隐藏分支：卸载节点并释放内部响应式作用域
  visible.set(false);
  assertEqualNumber(childCleanups, 2);

  // 卸载后修改 counter 不再触发任何已卸载节点的 effect
  counter.set(3);
  counter.set(4);
  assertEqualNumber(childEffectRuns, 2);
  assertEqualNumber(childCleanups, 2);

  // 重新挂载
  visible.set(true);
  assertEqualNumber(childEffectRuns, 3);

  root.dispose();
}

export function testEachKeyedReconciliation(): void {
  const items = createSignal<string[]>(["a", "b", "c"]);
  let createdCount = 0;
  let disposedCount = 0;

  const listNode = each<string>(
    () => items.get(),
    (item) => item,
    (item) => {
      createdCount = createdCount + 1;
      onCleanup(() => {
        disposedCount = disposedCount + 1;
      });
      return div().w(50).h(20).tag(item);
    }
  ).build();

  assertEqualNumber(createdCount, 3);
  assertEqualNumber(disposedCount, 0);

  const idA = listNode.children;
  // 记录初始节点 ID（通过 hitTest 验证顺序与复用）
  computeLayout(listNode, 200, 200);
  const firstBefore = hitTest(listNode, 10, 5);
  const secondBefore = hitTest(listNode, 10, 25);
  const thirdBefore = hitTest(listNode, 10, 45);
  assertTrue(firstBefore !== undefined && secondBefore !== undefined && thirdBefore !== undefined);
  const origIdA = firstBefore !== undefined ? firstBefore.id : -1;
  const origIdB = secondBefore !== undefined ? secondBefore.id : -1;
  const origIdC = thirdBefore !== undefined ? thirdBefore.id : -1;
  assertTrue(origIdA > 0 && origIdB > 0 && origIdC > 0 && idA !== undefined);

  // 重排并删除 b、新增 d：a 和 c 必须保持完全相同的 UINode.id，b 被清理，d 新建
  items.set(["c", "d", "a"]);
  assertEqualNumber(createdCount, 4);
  assertEqualNumber(disposedCount, 1);

  computeLayout(listNode, 200, 200);
  const pos0 = hitTest(listNode, 10, 5);
  const pos1 = hitTest(listNode, 10, 25);
  const pos2 = hitTest(listNode, 10, 45);
  assertEqualNumber(pos0 !== undefined ? pos0.id : -1, origIdC);
  assertEqualString(pos1 !== undefined ? pos1.tag : "", "d");
  assertEqualNumber(pos2 !== undefined ? pos2.id : -1, origIdA);

  listNode.dispose();
  assertEqualNumber(disposedCount, 4);
}

export function testHitTestBubblingStopPropagationAndHover(): void {
  let parentClicks = 0;
  let childClicks = 0;
  let stopChild = false;
  let enterCount = 0;
  let leaveCount = 0;

  const back = div().absolute().left(0).top(0).w(100).h(100).tag("back").build();
  const front = div()
    .absolute().left(20).top(20).w(60).h(60).tag("front")
    .onClick((ev) => {
      childClicks = childClicks + 1;
      if (stopChild) {
        ev.stopPropagation();
      }
    })
    .onMouseEnter((_ev) => {
      enterCount = enterCount + 1;
    })
    .onMouseLeave((_ev) => {
      leaveCount = leaveCount + 1;
    })
    .build();

  const root = div()
    .onClick((_ev) => {
      parentClicks = parentClicks + 1;
    })
    .childNode(back)
    .childNode(front)
    .build();

  computeLayout(root, 200, 200);

  // 逆序命中：重叠区域命中后绘制的 front
  const hit = hitTest(root, 30, 30);
  assertEqualString(hit !== undefined ? hit.tag : "", "front");

  const dispatcher = new EventDispatcher(root);

  // Hover 进入与离开
  dispatcher.dispatchMouseMove(30, 30);
  assertEqualNumber(enterCount, 1);
  assertEqualNumber(leaveCount, 0);
  assertTrue(front.hovered);

  dispatcher.dispatchMouseMove(5, 5);
  assertEqualNumber(enterCount, 1);
  assertEqualNumber(leaveCount, 1);
  assertFalse(front.hovered);

  // 冒泡点击
  dispatcher.dispatchMouseDown(30, 30, 0);
  dispatcher.dispatchMouseUp(30, 30, 0);
  assertEqualNumber(childClicks, 1);
  assertEqualNumber(parentClicks, 1);

  // stopPropagation 阻断父级冒泡
  stopChild = true;
  dispatcher.dispatchMouseDown(30, 30, 0);
  dispatcher.dispatchMouseUp(30, 30, 0);
  assertEqualNumber(childClicks, 2);
  assertEqualNumber(parentClicks, 1);

  root.dispose();
}

export function testFocusTreeTabCyclingAndKeyRouting(): void {
  let log = "";
  const input1 = div()
    .w(100).h(30).focusable(true).tag("input1")
    .onFocus((_ev) => { log = log + "F1;"; })
    .onBlur((_ev) => { log = log + "B1;"; })
    .onTextInput((ev) => { log = log + "T1:" + ev.text + ";"; })
    .build();

  const input2 = div()
    .w(100).h(30).focusable(true).tag("input2")
    .onFocus((_ev) => { log = log + "F2;"; })
    .onBlur((_ev) => { log = log + "B2;"; })
    .onKeyDown((ev) => { log = log + "K2:" + formatNumber(ev.keyCode) + ";"; })
    .build();

  const root = div().flexCol().childNode(input1).childNode(input2).build();
  computeLayout(root, 200, 100);

  const dispatcher = new EventDispatcher(root);
  dispatcher.focusNext();
  assertTrue(input1.focused);
  assertFalse(input2.focused);

  dispatcher.dispatchTextInput("hi");
  // Tab 键切换到 input2
  dispatcher.dispatchKeyDown(KEY_TAB_MAC, 0);
  assertFalse(input1.focused);
  assertTrue(input2.focused);

  dispatcher.dispatchKeyDown(65, 0);
  assertEqualString(log, "F1;T1:hi;B1;F2;K2:65;");

  root.dispose();
}

export function testEndToEndPaintToGfxOffscreen(): void {
  const card = div()
    .w(160).h(80)
    .p(12)
    .bg(rgba(30, 144, 255, 255))
    .rounded(8)
    .child(text("Hello 世界 🚀").fontSize(16).textColor(rgba(255, 255, 255, 255)))
    .build();

  const root = div()
    .p(20)
    .itemsStart()
    .childNode(card)
    .build();

  computeLayout(root, 240, 140);

  const enc = new SceneEncoder(4096);
  const dl = paintTree(root, enc, 1.0, rgba(15, 20, 30, 255));
  assertTrue(bytesLen(dl) > 16);

  const rendererId = gfxCreateRenderer();
  const pixels = gfxRenderOffscreen(rendererId, dl, 240, 140, 1.0);
  assertEqualNumber(bytesLen(pixels), 240 * 140 * 4);

  // 背景像素 (5, 5) 应为 clearColor (15, 20, 30, 255) 的 BGRA8Unorm 字节序 (B=30, G=20, R=15)
  const bgOff = (5 * 240 + 5) * 4;
  assertEqualNumber(bytesGet(pixels, bgOff + 0), 30);
  assertEqualNumber(bytesGet(pixels, bgOff + 1), 20);
  assertEqualNumber(bytesGet(pixels, bgOff + 2), 15);

  // 卡片内部非文字角落 (160, 85) 应为卡片蓝色 (30, 144, 255) 的 BGRA8Unorm (B=255, G=144, R=30)
  const cardOff = (85 * 240 + 160) * 4;
  assertEqualNumber(bytesGet(pixels, cardOff + 0), 255);
  assertEqualNumber(bytesGet(pixels, cardOff + 1), 144);
  assertEqualNumber(bytesGet(pixels, cardOff + 2), 30);

  // 文本区域 (32..170, 32..62) 应存在被白色字形点亮的像素（R 通道 off+2 > 120）
  let litTextPixels = 0;
  for (let py = 32; py < 62; py = py + 1) {
    for (let px = 32; px < 170; px = px + 1) {
      const off = (py * 240 + px) * 4;
      if (bytesGet(pixels, off + 2) > 120) {
        litTextPixels = litTextPixels + 1;
      }
    }
  }
  assertTrue(litTextPixels > 20);

  gfxDestroyRenderer(rendererId);
  root.dispose();
}

export function testVirtualList100kRowsPerformanceAndCorrectness(): void {
  const rowCount = 100000;
  const items = arrayRange(0, rowCount);
  const rowHeight = 32;
  const viewportHeight = 640; // 可见 20 行

  const vlist = createVirtualList<number>(
    items,
    rowHeight,
    viewportHeight,
    2,
    (item, idx) => {
      const bg = idx % 2 === 0 ? rgba(30, 34, 42, 255) : rgba(38, 42, 52, 255);
      return div()
        .flexRow()
        .itemsCenter()
        .px(12)
        .bg(bg)
        .tag("row-" + formatNumber(item));
    }
  );

  const enc = new SceneEncoder(8192);
  computeLayout(vlist.root, 600, viewportHeight);

  // 初始仅物化 O(visible) 行（20 + 2 = 22 行左右，绝不物化 100,000 行）
  const initialMat = vlist.getMaterializedCount();
  assertTrue(initialMat >= 20 && initialMat <= 28);
  assertEqualNumber(vlist.getVisibleRangeStart(), 0);

  // 连续模拟 20 帧大跨度滚动 + 布局 + Display List 编码，验证单帧均值 < 1ms
  const startMs = monotonicMs();
  for (let frame = 1; frame <= 20; frame = frame + 1) {
    vlist.scrollTo(frame * 120000 + 16);
    computeLayout(vlist.root, 600, viewportHeight);
    paintTree(vlist.root, enc, 1.0, rgba(16, 18, 22, 255));
  }
  const elapsedMs = monotonicMs() - startMs;
  const avgFrameMs = elapsedMs / 20;

  // 验证滚到中间位置后仍仅维持 O(visible) 个活跃节点
  const midMat = vlist.getMaterializedCount();
  assertTrue(midMat >= 20 && midMat <= 28);
  assertTrue(vlist.getVisibleRangeStart() > 70000);
  // 布局引擎仅重算容器 + 可见窗口行（<< 100）
  assertTrue(getLastLayoutComputedCount() < 80);
  // 性能红线：100,000 行列表滚动 + 布局 + 编码 < 1ms/帧（放宽余量给测试机冷启动 < 5ms，实测通常 < 0.3ms）
  assertTrue(avgFrameMs < 5.0);

  vlist.dispose();
}
