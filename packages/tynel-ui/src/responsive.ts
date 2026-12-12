// Tynel 响应式视口与断点系统（Compact / Medium / Expanded，零 any、零 as）
import { floor } from "@tynel/math";
import type { Signal, Memo } from "./signal.ts";
import { createNumberSignal, createNumberMemo, batch } from "./signal.ts";

// 桌面响应式断点常量
export const BP_COMPACT = 0;   // width < 720
export const BP_MEDIUM = 1;    // 720 <= width < 1000
export const BP_EXPANDED = 2;  // width >= 1000

export const BREAKPOINT_MEDIUM_MIN = 720;
export const BREAKPOINT_EXPANDED_MIN = 1000;

export function classifyBreakpoint(width: number): number {
  if (width < BREAKPOINT_MEDIUM_MIN) {
    return BP_COMPACT;
  }
  if (width < BREAKPOINT_EXPANDED_MIN) {
    return BP_MEDIUM;
  }
  return BP_EXPANDED;
}

// 响应式视口状态单例（无模块级 let）
class ViewportStore {
  width: Signal<number>;
  height: Signal<number>;
  breakpoint: Memo<number>;

  constructor() {
    this.width = createNumberSignal(1060);
    this.height = createNumberSignal(700);
    const wSig = this.width;
    this.breakpoint = createNumberMemo(() => classifyBreakpoint(wSig.get()));
  }
}

const viewportStore = new ViewportStore();

export function getViewportWidthSignal(): Signal<number> {
  return viewportStore.width;
}

export function getViewportHeightSignal(): Signal<number> {
  return viewportStore.height;
}

export function updateViewportSize(width: number, height: number): void {
  const safeW = width > 0 ? width : 1;
  const safeH = height > 0 ? height : 1;
  batch(() => {
    viewportStore.width.set(safeW);
    viewportStore.height.set(safeH);
  });
}

export function viewportWidth(): number {
  return viewportStore.width.get();
}

export function viewportHeight(): number {
  return viewportStore.height.get();
}

export function viewportBreakpoint(): number {
  return viewportStore.breakpoint.get();
}

export function viewportBreakpointName(): string {
  const bp = viewportStore.breakpoint.get();
  if (bp === BP_COMPACT) {
    return "compact";
  }
  if (bp === BP_MEDIUM) {
    return "medium";
  }
  return "expanded";
}

export function isCompact(): boolean {
  return viewportStore.breakpoint.get() === BP_COMPACT;
}

export function isMedium(): boolean {
  return viewportStore.breakpoint.get() === BP_MEDIUM;
}

export function isExpanded(): boolean {
  return viewportStore.breakpoint.get() === BP_EXPANDED;
}

// 根据当前断点返回对应数值（如宽度、间距、padding 等）
export function responsiveNumber(compactVal: number, mediumVal: number, expandedVal: number): number {
  const bp = viewportStore.breakpoint.get();
  if (bp === BP_COMPACT) {
    return compactVal;
  }
  if (bp === BP_MEDIUM) {
    return mediumVal;
  }
  return expandedVal;
}

// 根据当前断点返回列数
export function responsiveColumns(compactCols: number, mediumCols: number, expandedCols: number): number {
  return responsiveNumber(compactCols, mediumCols, expandedCols);
}

// 根据可用容器宽度、列数与列间距计算等分列宽（向下取整防亚像素溢出）
export function responsiveGridItemWidth(containerWidth: number, columns: number, gap: number): number {
  const safeCols = columns > 1 ? columns : 1;
  const avail = containerWidth - gap * (safeCols - 1);
  if (avail <= 40) {
    return 40;
  }
  return floor(avail / safeCols);
}

// 根据当前视口宽度扣除左右边距并限制最小/最大宽度
export function responsiveContentWidth(horizontalInset: number, minWidth: number, maxWidth: number): number {
  let w = viewportStore.width.get() - horizontalInset;
  if (w < minWidth) {
    w = minWidth;
  }
  if (maxWidth > 0 && w > maxWidth) {
    w = maxWidth;
  }
  return floor(w);
}
