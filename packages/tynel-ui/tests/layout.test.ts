import {
  assertEqualNumber, assertApprox, assertTrue
} from "@tynel/test";
import {
  createSignal, div, text, rgba,
  computeLayout, getLastLayoutComputedCount,
  UINode
} from "../src/index.ts";

export function testFlexRowAndColumnBasic(): void {
  const a = div().w(100).h(40).build();
  const b = div().w(120).h(50).ml(10).build();
  const row = div()
    .flexRow()
    .p(16)
    .gap(8)
    .itemsStart()
    .childNode(a)
    .childNode(b)
    .build();

  computeLayout(row, 400, 200);

  assertApprox(row.layout.width, 400, 0.01);
  assertApprox(row.layout.height, 200, 0.01);
  assertApprox(a.layout.x, 16, 0.01);
  assertApprox(a.layout.y, 16, 0.01);
  assertApprox(a.layout.width, 100, 0.01);
  assertApprox(a.layout.height, 40, 0.01);
  // b.x = 16 + 100 + gap(8) + ml(10) = 134
  assertApprox(b.layout.x, 134, 0.01);
  assertApprox(b.layout.y, 16, 0.01);
  assertApprox(b.layout.width, 120, 0.01);
  assertApprox(b.layout.height, 50, 0.01);

  row.dispose();
}

export function testFlexGrowAndShrink(): void {
  // 1. flexGrow 按 1:2 分配剩余 300px（总宽 400 - 固定 100）
  const fixed = div().w(100).h(30).build();
  const g1 = div().flexGrow(1).flexBasis(0).h(30).build();
  const g2 = div().flexGrow(2).flexBasis(0).h(30).build();
  const growRow = div().flexRow().childNode(fixed).childNode(g1).childNode(g2).build();

  computeLayout(growRow, 400, 100);
  assertApprox(fixed.layout.width, 100, 0.01);
  assertApprox(g1.layout.width, 100, 0.01);
  assertApprox(g2.layout.width, 200, 0.01);
  assertApprox(g2.layout.x, 200, 0.01);

  // 2. flexShrink 按比例压缩超出空间（两个 200px 放进 300px，各缩 50px -> 150px）
  const s1 = div().w(200).h(30).flexShrink(1).build();
  const s2 = div().w(200).h(30).flexShrink(1).build();
  const shrinkRow = div().flexRow().childNode(s1).childNode(s2).build();

  computeLayout(shrinkRow, 300, 100);
  assertApprox(s1.layout.width, 150, 0.01);
  assertApprox(s2.layout.width, 150, 0.01);

  growRow.dispose();
  shrinkRow.dispose();
}

export function testAlignItemsAndJustifyContent(): void {
  const c1 = div().w(50).h(20).build();
  const c2 = div().w(50).h(40).build();
  const box = div()
    .flexRow()
    .itemsCenter()
    .justifyBetween()
    .childNode(c1)
    .childNode(c2)
    .build();

  computeLayout(box, 300, 100);
  assertApprox(c1.layout.x, 0, 0.01);
  assertApprox(c1.layout.y, 40, 0.01); // (100 - 20) / 2
  assertApprox(c2.layout.x, 250, 0.01); // 300 - 50
  assertApprox(c2.layout.y, 30, 0.01); // (100 - 40) / 2

  // alignItems: stretch（未设高度时自动撑满交叉轴）
  const stretched = div().w(60).build();
  const stretchBox = div().flexRow().itemsStretch().childNode(stretched).build();
  computeLayout(stretchBox, 200, 80);
  assertApprox(stretched.layout.height, 80, 0.01);

  box.dispose();
  stretchBox.dispose();
}

export function testPositionAbsolute(): void {
  const badge = div().absolute().top(12).right(16).w(40).h(24).build();
  const banner = div().absolute().left(20).right(20).bottom(10).h(30).build();
  const root = div().childNode(badge).childNode(banner).build();

  computeLayout(root, 400, 300);

  assertApprox(badge.layout.x, 344, 0.01); // 400 - 16 - 40
  assertApprox(badge.layout.y, 12, 0.01);
  assertApprox(banner.layout.x, 20, 0.01);
  assertApprox(banner.layout.width, 360, 0.01); // 400 - 20 - 20
  assertApprox(banner.layout.y, 260, 0.01); // 300 - 10 - 30

  root.dispose();
}

export function testCoreTextDynamicMeasurementAndWrap(): void {
  const singleLine = text("Hello Tynel UI").fontSize(16).build();
  const wrapped = text("Hello Tynel UI Framework with CoreText wrapping and 中文排版测试")
    .fontSize(16)
    .w(100)
    .build();
  const root = div()
    .flexCol()
    .itemsStart()
    .gap(8)
    .childNode(singleLine)
    .childNode(wrapped)
    .build();

  computeLayout(root, 400, 300);

  assertTrue(singleLine.layout.width > 40);
  assertTrue(singleLine.layout.height > 10);
  assertTrue(singleLine.textLayoutHandle > 0);
  assertApprox(wrapped.layout.width, 100, 0.01);
  // 换行后的文本高度必须显著大于单行文本
  assertTrue(wrapped.layout.height > singleLine.layout.height * 1.5);

  root.dispose();
}

export function testDirtySubtreeCachingAndZeroRelayoutOnPaintBinding(): void {
  const leafWidth = createSignal<number>(40);
  const bgColor = createSignal<number>(rgba(40, 80, 120, 255));

  const rootBuilder = div().flexCol();
  let targetLeaf: UINode | undefined = undefined;

  // 构建 20 组 × 10 叶 = 221 节点树
  for (let g = 0; g < 20; g = g + 1) {
    const group = div().flexRow().h(20);
    for (let i = 0; i < 10; i = i + 1) {
      if (g === 7 && i === 3) {
        const leaf = div()
          .h(20)
          .bindWidth(() => leafWidth.get())
          .bindBg(() => bgColor.get());
        targetLeaf = leaf.build();
        group.child(leaf);
      } else {
        group.child(div().w(30).h(20));
      }
    }
    rootBuilder.child(group);
  }

  const root = rootBuilder.build();
  assertTrue(targetLeaf !== undefined);

  // 首次全树布局
  computeLayout(root, 600, 500);
  const initialCount = getLastLayoutComputedCount();
  assertTrue(initialCount >= 221);

  // 无变更再次布局：整棵树缓存命中，计算节点数 = 0
  computeLayout(root, 600, 500);
  assertEqualNumber(getLastLayoutComputedCount(), 0);

  // 修改纯绘制绑定 bindBg：零重排！
  bgColor.set(rgba(220, 60, 60, 255));
  computeLayout(root, 600, 500);
  assertEqualNumber(getLastLayoutComputedCount(), 0);

  // 仅修改第 7 组第 3 个叶节点的宽度：仅重算 root + group[7] + targetLeaf（3 个节点，其余 19 组全部跳过）
  leafWidth.set(80);
  computeLayout(root, 600, 500);
  const partialCount = getLastLayoutComputedCount();
  assertTrue(partialCount > 0);
  assertTrue(partialCount <= 12);

  root.dispose();
}
