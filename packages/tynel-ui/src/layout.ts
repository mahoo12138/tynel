// 纯 Tynel Flexbox 布局引擎 + 脏子树缓存 + CoreText 动态文本测量（零 any、零 as）
import type { List } from "@tynel/collections";
import {
  listNew, listLen, listGet, listPush
} from "@tynel/collections";
import {
  fontLayoutText, fontLayoutDestroy, fontLayoutWidth, fontLayoutHeight, fontLayoutLineCount
} from "@tynel/font";
import {
  UINode,
  DIR_ROW, ALIGN_START, ALIGN_CENTER, ALIGN_END, ALIGN_STRETCH,
  JUSTIFY_START, JUSTIFY_CENTER, JUSTIFY_END, JUSTIFY_SPACE_BETWEEN, JUSTIFY_SPACE_AROUND,
  POS_ABSOLUTE, NODE_TEXT, AUTO_SIZE, UNSET_POS
} from "./node.ts";

class LayoutStats {
  computedCount: number;
  constructor() {
    this.computedCount = 0;
  }
}

const _stats = new LayoutStats();

export function getLastLayoutComputedCount(): number {
  return _stats.computedCount;
}

function clampDim(val: number, minVal: number, maxVal: number): number {
  let out = val;
  if (out < minVal) {
    out = minVal;
  }
  if (maxVal >= 0 && out > maxVal) {
    out = maxVal;
  }
  if (out < 0) {
    out = 0;
  }
  return out;
}

function ensureTextLayout(node: UINode, wrapMaxW: number): void {
  const effectiveMaxW = wrapMaxW > 0 ? wrapMaxW : 0;
  if (!node.textLayoutDirty && node.textLayoutHandle > 0) {
    if (node.textLayoutMaxW === effectiveMaxW) {
      return;
    }
    if (fontLayoutLineCount(node.textLayoutHandle) <= 1) {
      const curW = fontLayoutWidth(node.textLayoutHandle);
      const oldFits = node.textLayoutMaxW <= 0 || curW <= node.textLayoutMaxW + 0.5;
      const newFits = effectiveMaxW <= 0 || curW <= effectiveMaxW + 0.5;
      if (oldFits && newFits) {
        return;
      }
    }
  }
  if (node.textLayoutHandle > 0) {
    fontLayoutDestroy(node.textLayoutHandle);
    node.textLayoutHandle = 0;
  }
  const ts = node.style.text;
  node.textLayoutHandle = fontLayoutText(
    node.text,
    ts.fontName,
    ts.fontSize,
    effectiveMaxW,
    ts.maxLines,
    ts.ellipsis
  );
  node.textLayoutMaxW = effectiveMaxW;
  node.textLayoutDirty = false;
}

function layoutNode(
  node: UINode,
  availW: number,
  availH: number,
  hasDefW: boolean,
  hasDefH: boolean
): void {
  const st = node.style;
  if (!st.visible) {
    node.layout.width = 0;
    node.layout.height = 0;
    node.layout.contentWidth = 0;
    node.layout.contentHeight = 0;
    node.layoutDirty = false;
    node.lastAvailW = availW;
    node.lastAvailH = availH;
    node.lastHasDefW = hasDefW;
    node.lastHasDefH = hasDefH;
    return;
  }

  // 脏子树缓存命中：节点本身与子树均未脏且可用约束完全一致，直接跳过整棵子树
  if (
    !node.layoutDirty &&
    node.lastAvailW === availW &&
    node.lastAvailH === availH &&
    node.lastHasDefW === hasDefW &&
    node.lastHasDefH === hasDefH
  ) {
    return;
  }

  _stats.computedCount = _stats.computedCount + 1;

  const padH = st.padLeft + st.padRight;
  const padV = st.padTop + st.padBottom;

  // 文本叶节点：通过 CoreText / fallback 动态测量真实字形宽高
  if (node.kind === NODE_TEXT) {
    let wrapW = 0;
    if (hasDefW) {
      wrapW = availW - padH;
    } else if (st.width >= 0) {
      wrapW = st.width - padH;
    } else if (st.maxWidth >= 0) {
      wrapW = st.maxWidth - padH;
    } else if (availW >= 0 && !(st.text.maxLines === 1 && !st.text.ellipsis)) {
      wrapW = availW - padH;
    }
    if (wrapW < 0) {
      wrapW = 0;
    }

    ensureTextLayout(node, wrapW);
    const measuredW = fontLayoutWidth(node.textLayoutHandle);
    const measuredH = fontLayoutHeight(node.textLayoutHandle);

    let finalW = hasDefW ? availW : (st.width >= 0 ? st.width : measuredW + padH);
    let finalH = hasDefH ? availH : (st.height >= 0 ? st.height : measuredH + padV);
    finalW = clampDim(finalW, st.minWidth, st.maxWidth);
    finalH = clampDim(finalH, st.minHeight, st.maxHeight);

    node.layout.width = finalW;
    node.layout.height = finalH;
    node.layout.contentWidth = measuredW + padH;
    node.layout.contentHeight = measuredH + padV;
    node.layoutDirty = false;
    node.lastAvailW = availW;
    node.lastAvailH = availH;
    node.lastHasDefW = hasDefW;
    node.lastHasDefH = hasDefH;
    return;
  }

  // 容器节点
  const knownW = hasDefW || st.width >= 0;
  const knownH = hasDefH || st.height >= 0;
  let boxW = hasDefW ? availW : (st.width >= 0 ? st.width : availW);
  let boxH = hasDefH ? availH : (st.height >= 0 ? st.height : availH);
  if (knownW) {
    boxW = clampDim(boxW, st.minWidth, st.maxWidth);
  }
  if (knownH) {
    boxH = clampDim(boxH, st.minHeight, st.maxHeight);
  }

  const innerAvailW = boxW >= 0 ? (boxW - padH > 0 ? boxW - padH : 0) : AUTO_SIZE;
  const innerAvailH = boxH >= 0 ? (boxH - padV > 0 ? boxH - padV : 0) : AUTO_SIZE;

  const isRow = st.direction === DIR_ROW;
  const childCount = listLen(node.children);
  const flowChildren = listNew<UINode>();
  const absChildren = listNew<UINode>();

  for (let i = 0; i < childCount; i = i + 1) {
    const c = listGet(node.children, i);
    if (!c.style.visible) {
      c.layout.width = 0;
      c.layout.height = 0;
      c.layoutDirty = false;
      continue;
    }
    if (c.style.position === POS_ABSOLUTE) {
      listPush(absChildren, c);
    } else {
      listPush(flowChildren, c);
    }
  }

  const flowCount = listLen(flowChildren);
  const availMain = isRow ? innerAvailW : innerAvailH;
  const knownMain = isRow ? knownW : knownH;
  const knownCross = isRow ? knownH : knownW;
  const availCross = isRow ? innerAvailH : innerAvailW;

  const baseMains = listNew<number>();
  const measuredInPass1 = listNew<boolean>();
  const pass1RawMains = listNew<number>();
  let totalBaseMain = 0;
  let totalGrow = 0;
  let totalShrinkWeighted = 0;

  // Pass 1：测量流式子节点的主轴基准尺寸（同步传入最终交叉轴约束，避免 Pass 2 重复递归导致 O(2^D) 爆炸）
  for (let i = 0; i < flowCount; i = i + 1) {
    const c = listGet(flowChildren, i);
    const cs = c.style;
    const marginMain = isRow ? (cs.marginLeft + cs.marginRight) : (cs.marginTop + cs.marginBottom);
    const marginCross = isRow ? (cs.marginTop + cs.marginBottom) : (cs.marginLeft + cs.marginRight);

    let baseMain = AUTO_SIZE;
    if (cs.flexBasis >= 0) {
      baseMain = cs.flexBasis;
    } else if (isRow && cs.width >= 0) {
      baseMain = cs.width;
    } else if (!isRow && cs.height >= 0) {
      baseMain = cs.height;
    }

    let didMeasure = false;
    let rawMeasuredMain = AUTO_SIZE;
    if (baseMain < 0) {
      // 计算与 Pass 2 一致的交叉轴约束，使无需 flexGrow/flexShrink 的子树仅布局一次
      const childExplicitCross = isRow ? cs.height : cs.width;
      let p1ForceCross = false;
      let p1TargetCross = availCross >= 0 ? (availCross - marginCross > 0 ? availCross - marginCross : 0) : AUTO_SIZE;
      if (childExplicitCross >= 0) {
        p1TargetCross = childExplicitCross;
        p1ForceCross = true;
      } else if (st.alignItems === ALIGN_STRETCH && knownCross && availCross >= 0) {
        const minCross = isRow ? cs.minHeight : cs.minWidth;
        const maxCrossC = isRow ? cs.maxHeight : cs.maxWidth;
        p1TargetCross = clampDim(availCross - marginCross, minCross, maxCrossC);
        p1ForceCross = true;
      }
      const p1AvailMain = availMain >= 0 ? (availMain - marginMain > 0 ? availMain - marginMain : 0) : AUTO_SIZE;
      const p1AvailW = isRow ? p1AvailMain : p1TargetCross;
      const p1AvailH = isRow ? p1TargetCross : p1AvailMain;
      const p1DefW = isRow ? false : p1ForceCross;
      const p1DefH = isRow ? p1ForceCross : false;
      const mc = c.meas;
      if (
        !c.layoutDirty &&
        mc.valid &&
        mc.availW === p1AvailW &&
        mc.availH === p1AvailH &&
        mc.hasDefW === p1DefW &&
        mc.hasDefH === p1DefH
      ) {
        rawMeasuredMain = isRow ? mc.width : mc.height;
        baseMain = rawMeasuredMain;
        didMeasure = false;
      } else {
        layoutNode(c, p1AvailW, p1AvailH, p1DefW, p1DefH);
        mc.valid = true;
        mc.availW = p1AvailW;
        mc.availH = p1AvailH;
        mc.hasDefW = p1DefW;
        mc.hasDefH = p1DefH;
        mc.width = c.layout.width;
        mc.height = c.layout.height;
        rawMeasuredMain = isRow ? c.layout.width : c.layout.height;
        baseMain = rawMeasuredMain;
        didMeasure = true;
      }
    }

    const minMain = isRow ? cs.minWidth : cs.minHeight;
    const maxMain = isRow ? cs.maxWidth : cs.maxHeight;
    baseMain = clampDim(baseMain, minMain, maxMain);

    listPush(baseMains, baseMain);
    listPush(measuredInPass1, didMeasure);
    listPush(pass1RawMains, rawMeasuredMain);
    totalBaseMain = totalBaseMain + baseMain + marginMain;
    if (cs.flexGrow > 0) {
      totalGrow = totalGrow + cs.flexGrow;
    }
    if (cs.flexShrink > 0) {
      totalShrinkWeighted = totalShrinkWeighted + cs.flexShrink * (baseMain > 0 ? baseMain : 1);
    }
  }

  const totalGap = flowCount > 1 ? st.gap * (flowCount - 1) : 0;
  const freeMain = knownMain ? (availMain - totalBaseMain - totalGap) : 0;

  // Pass 2：按 flexGrow / flexShrink 分配主轴空间；若 Pass 1 已用最终约束完成测量则直接复用零重算
  let usedMain = 0;
  let maxCross = 0;

  for (let i = 0; i < flowCount; i = i + 1) {
    const c = listGet(flowChildren, i);
    const cs = c.style;
    const marginMain = isRow ? (cs.marginLeft + cs.marginRight) : (cs.marginTop + cs.marginBottom);
    const marginCross = isRow ? (cs.marginTop + cs.marginBottom) : (cs.marginLeft + cs.marginRight);

    let targetMain = listGet(baseMains, i);
    let forceMain = false;

    if (knownMain && freeMain > 0 && cs.flexGrow > 0 && totalGrow > 0) {
      targetMain = targetMain + freeMain * (cs.flexGrow / totalGrow);
      forceMain = true;
    } else if (knownMain && freeMain < 0 && cs.flexShrink > 0 && totalShrinkWeighted > 0) {
      const weight = cs.flexShrink * (targetMain > 0 ? targetMain : 1);
      targetMain = targetMain + freeMain * (weight / totalShrinkWeighted);
      forceMain = true;
    } else if (cs.flexBasis >= 0 || (isRow ? cs.width >= 0 : cs.height >= 0)) {
      forceMain = true;
    }

    const minMain = isRow ? cs.minWidth : cs.minHeight;
    const maxMain = isRow ? cs.maxWidth : cs.maxHeight;
    targetMain = clampDim(targetMain, minMain, maxMain);

    const skipPass2 = listGet(measuredInPass1, i) && !forceMain && targetMain === listGet(pass1RawMains, i);
    if (!skipPass2) {
      const childExplicitCross = isRow ? cs.height : cs.width;
      let forceCross = false;
      let targetCross = availCross >= 0 ? (availCross - marginCross > 0 ? availCross - marginCross : 0) : AUTO_SIZE;
      if (childExplicitCross >= 0) {
        targetCross = childExplicitCross;
        forceCross = true;
      } else if (st.alignItems === ALIGN_STRETCH && knownCross && availCross >= 0) {
        const minCross = isRow ? cs.minHeight : cs.minWidth;
        const maxCrossC = isRow ? cs.maxHeight : cs.maxWidth;
        targetCross = clampDim(availCross - marginCross, minCross, maxCrossC);
        forceCross = true;
      }

      if (isRow) {
        layoutNode(c, targetMain, targetCross, forceMain, forceCross);
      } else {
        layoutNode(c, targetCross, targetMain, forceCross, forceMain);
      }
    }

    if (isRow) {
      usedMain = usedMain + c.layout.width + marginMain;
      const cCross = c.layout.height + marginCross;
      if (cCross > maxCross) {
        maxCross = cCross;
      }
    } else {
      usedMain = usedMain + c.layout.height + marginMain;
      const cCross = c.layout.width + marginCross;
      if (cCross > maxCross) {
        maxCross = cCross;
      }
    }
  }

  usedMain = usedMain + totalGap;

  // 解析容器最终宽高
  let finalW = knownW ? boxW : ((isRow ? usedMain : maxCross) + padH);
  let finalH = knownH ? boxH : ((isRow ? maxCross : usedMain) + padV);
  finalW = clampDim(finalW, st.minWidth, st.maxWidth);
  finalH = clampDim(finalH, st.minHeight, st.maxHeight);

  const finalInnerW = finalW - padH > 0 ? finalW - padH : 0;
  const finalInnerH = finalH - padV > 0 ? finalH - padV : 0;
  const finalInnerMain = isRow ? finalInnerW : finalInnerH;
  const finalInnerCross = isRow ? finalInnerH : finalInnerW;

  // Pass 3：依据 justifyContent 与 alignItems 摆放流式子节点
  const remainMain = finalInnerMain - usedMain;
  let cursorMain = 0;
  let extraGap = 0;

  if (st.justifyContent === JUSTIFY_CENTER) {
    cursorMain = remainMain > 0 ? remainMain * 0.5 : 0;
  } else if (st.justifyContent === JUSTIFY_END) {
    cursorMain = remainMain > 0 ? remainMain : 0;
  } else if (st.justifyContent === JUSTIFY_SPACE_BETWEEN) {
    if (flowCount > 1 && remainMain > 0) {
      extraGap = remainMain / (flowCount - 1);
    }
  } else if (st.justifyContent === JUSTIFY_SPACE_AROUND) {
    if (flowCount > 0 && remainMain > 0) {
      extraGap = remainMain / flowCount;
      cursorMain = extraGap * 0.5;
    }
  }

  let contentMaxR = padH;
  let contentMaxB = padV;

  for (let i = 0; i < flowCount; i = i + 1) {
    const c = listGet(flowChildren, i);
    const cs = c.style;
    const childMain = isRow ? c.layout.width : c.layout.height;
    const childCross = isRow ? c.layout.height : c.layout.width;
    const mMainStart = isRow ? cs.marginLeft : cs.marginTop;
    const mMainEnd = isRow ? cs.marginRight : cs.marginBottom;
    const mCrossStart = isRow ? cs.marginTop : cs.marginLeft;
    const mCrossEnd = isRow ? cs.marginBottom : cs.marginRight;

    let crossPos = mCrossStart;
    if (st.alignItems === ALIGN_CENTER) {
      crossPos = (finalInnerCross - childCross - mCrossStart - mCrossEnd) * 0.5 + mCrossStart;
    } else if (st.alignItems === ALIGN_END) {
      crossPos = finalInnerCross - childCross - mCrossEnd;
    } else if (st.alignItems === ALIGN_START || st.alignItems === ALIGN_STRETCH) {
      crossPos = mCrossStart;
    }

    if (isRow) {
      c.layout.x = st.padLeft + cursorMain + mMainStart;
      c.layout.y = st.padTop + crossPos;
    } else {
      c.layout.x = st.padLeft + crossPos;
      c.layout.y = st.padTop + cursorMain + mMainStart;
    }

    cursorMain = cursorMain + mMainStart + childMain + mMainEnd;
    if (i < flowCount - 1) {
      cursorMain = cursorMain + st.gap + extraGap;
    }

    const rEdge = c.layout.x + c.layout.width + st.padRight;
    const bEdge = c.layout.y + c.layout.height + st.padBottom;
    if (rEdge > contentMaxR) {
      contentMaxR = rEdge;
    }
    if (bEdge > contentMaxB) {
      contentMaxB = bEdge;
    }
  }

  // Pass 4：绝对定位子节点
  const absCount = listLen(absChildren);
  for (let i = 0; i < absCount; i = i + 1) {
    const c = listGet(absChildren, i);
    const cs = c.style;
    const hasLeft = cs.left !== UNSET_POS;
    const hasRight = cs.right !== UNSET_POS;
    const hasTop = cs.top !== UNSET_POS;
    const hasBottom = cs.bottom !== UNSET_POS;

    let cW = finalW;
    let cDefW = false;
    if (cs.width >= 0) {
      cW = cs.width;
      cDefW = true;
    } else if (hasLeft && hasRight) {
      cW = finalW - cs.left - cs.right;
      if (cW < 0) {
        cW = 0;
      }
      cDefW = true;
    }

    let cH = finalH;
    let cDefH = false;
    if (cs.height >= 0) {
      cH = cs.height;
      cDefH = true;
    } else if (hasTop && hasBottom) {
      cH = finalH - cs.top - cs.bottom;
      if (cH < 0) {
        cH = 0;
      }
      cDefH = true;
    }

    layoutNode(c, cW, cH, cDefW, cDefH);

    if (hasLeft) {
      c.layout.x = cs.left + cs.marginLeft;
    } else if (hasRight) {
      c.layout.x = finalW - cs.right - c.layout.width - cs.marginRight;
    } else {
      c.layout.x = st.padLeft + cs.marginLeft;
    }

    if (hasTop) {
      c.layout.y = cs.top + cs.marginTop;
    } else if (hasBottom) {
      c.layout.y = finalH - cs.bottom - c.layout.height - cs.marginBottom;
    } else {
      c.layout.y = st.padTop + cs.marginTop;
    }
  }

  node.layout.width = finalW;
  node.layout.height = finalH;
  node.layout.contentWidth = contentMaxR;
  node.layout.contentHeight = contentMaxB;
  node.layoutDirty = false;
  node.lastAvailW = availW;
  node.lastAvailH = availH;
  node.lastHasDefW = hasDefW;
  node.lastHasDefH = hasDefH;
}

export function computeLayout(root: UINode, viewportW: number, viewportH: number): void {
  _stats.computedCount = 0;
  root.layout.x = 0;
  root.layout.y = 0;
  layoutNode(root, viewportW, viewportH, true, true);
}
