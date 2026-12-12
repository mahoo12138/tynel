// 持久化 UI 节点树、样式结构与交互事件模型（零 any、零 as）
import type { List } from "@tynel/collections";
import {
  listNew, listLen, listGet, listPush, listClear
} from "@tynel/collections";
import { CORNER_CIRCULAR } from "@tynel/gfx";
import { fontLayoutDestroy } from "@tynel/font";
import type { DisposeFn } from "./signal.ts";

export const DIR_ROW = 0;
export const DIR_COL = 1;

export const ALIGN_START = 0;
export const ALIGN_CENTER = 1;
export const ALIGN_END = 2;
export const ALIGN_STRETCH = 3;

export const JUSTIFY_START = 0;
export const JUSTIFY_CENTER = 1;
export const JUSTIFY_END = 2;
export const JUSTIFY_SPACE_BETWEEN = 3;
export const JUSTIFY_SPACE_AROUND = 4;

export const POS_RELATIVE = 0;
export const POS_ABSOLUTE = 1;

export const OVERFLOW_VISIBLE = 0;
export const OVERFLOW_HIDDEN = 1;

export const NODE_BOX = 0;
export const NODE_TEXT = 1;

export const POINTER_EVENTS_AUTO = 0;
export const POINTER_EVENTS_NONE = 1;
export const POINTER_EVENTS_BOX_NONE = 2;

export const AUTO_SIZE = -1;
export const UNSET_POS = -999999;

export class PaintStyle {
  bgColor: number;
  borderColor: number;
  borderWidth: number;
  radiusTL: number;
  radiusTR: number;
  radiusBR: number;
  radiusBL: number;
  cornerStyle: number;

  hasGradient: boolean;
  gradStartColor: number;
  gradEndColor: number;
  gradAngleRad: number;

  hasShadow: boolean;
  shadowColor: number;
  shadowOffsetX: number;
  shadowOffsetY: number;
  shadowBlur: number;
  shadowSpread: number;

  opacity: number;
  translateX: number;
  translateY: number;

  constructor() {
    this.bgColor = 0;
    this.borderColor = 0;
    this.borderWidth = 0;
    this.radiusTL = 0;
    this.radiusTR = 0;
    this.radiusBR = 0;
    this.radiusBL = 0;
    this.cornerStyle = CORNER_CIRCULAR;

    this.hasGradient = false;
    this.gradStartColor = 0;
    this.gradEndColor = 0;
    this.gradAngleRad = 0;

    this.hasShadow = false;
    this.shadowColor = 0;
    this.shadowOffsetX = 0;
    this.shadowOffsetY = 0;
    this.shadowBlur = 0;
    this.shadowSpread = 0;

    this.opacity = 1.0;
    this.translateX = 0;
    this.translateY = 0;
  }
}

export class TextStyle {
  fontName: string;
  fontSize: number;
  textColor: number;
  maxLines: number;
  ellipsis: boolean;

  constructor() {
    this.fontName = "";
    this.fontSize = 14;
    this.textColor = 0xFFFFFFFF;
    this.maxLines = 0;
    this.ellipsis = false;
  }
}

export class Style {
  // Flexbox 布局
  direction: number;
  alignItems: number;
  justifyContent: number;
  position: number;
  overflow: number;
  visible: boolean;

  // 尺寸约束（AUTO_SIZE 表示自动）
  width: number;
  height: number;
  minWidth: number;
  minHeight: number;
  maxWidth: number;
  maxHeight: number;
  flexGrow: number;
  flexShrink: number;
  flexBasis: number;

  // 间距与边距
  gap: number;
  padTop: number;
  padRight: number;
  padBottom: number;
  padLeft: number;
  marginTop: number;
  marginRight: number;
  marginBottom: number;
  marginLeft: number;

  // 绝对定位偏移（UNSET_POS 表示未设置）
  top: number;
  right: number;
  bottom: number;
  left: number;

  // 子样式组（绘制 / 文本）
  paint: PaintStyle;
  text: TextStyle;

  constructor() {
    this.direction = DIR_COL;
    this.alignItems = ALIGN_STRETCH;
    this.justifyContent = JUSTIFY_START;
    this.position = POS_RELATIVE;
    this.overflow = OVERFLOW_VISIBLE;
    this.visible = true;

    this.width = AUTO_SIZE;
    this.height = AUTO_SIZE;
    this.minWidth = 0;
    this.minHeight = 0;
    this.maxWidth = AUTO_SIZE;
    this.maxHeight = AUTO_SIZE;
    this.flexGrow = 0;
    this.flexShrink = 1;
    this.flexBasis = AUTO_SIZE;

    this.gap = 0;
    this.padTop = 0;
    this.padRight = 0;
    this.padBottom = 0;
    this.padLeft = 0;
    this.marginTop = 0;
    this.marginRight = 0;
    this.marginBottom = 0;
    this.marginLeft = 0;

    this.top = UNSET_POS;
    this.right = UNSET_POS;
    this.bottom = UNSET_POS;
    this.left = UNSET_POS;

    this.paint = new PaintStyle();
    this.text = new TextStyle();
  }
}

export class LayoutBox {
  x: number;
  y: number;
  width: number;
  height: number;
  contentWidth: number;
  contentHeight: number;

  constructor() {
    this.x = 0;
    this.y = 0;
    this.width = 0;
    this.height = 0;
    this.contentWidth = 0;
    this.contentHeight = 0;
  }
}

export class UIEvent {
  kind: number;
  x: number;
  y: number;
  localX: number;
  localY: number;
  deltaX: number;
  deltaY: number;
  button: number;
  keyCode: number;
  modifiers: number;
  text: string;
  preeditStart: number;
  preeditEnd: number;
  target: UINode | undefined;
  currentTarget: UINode | undefined;
  propagationStopped: boolean;

  constructor(kind: number) {
    this.kind = kind;
    this.x = 0;
    this.y = 0;
    this.localX = 0;
    this.localY = 0;
    this.deltaX = 0;
    this.deltaY = 0;
    this.button = 0;
    this.keyCode = 0;
    this.modifiers = 0;
    this.text = "";
    this.preeditStart = 0;
    this.preeditEnd = 0;
    this.target = undefined;
    this.currentTarget = undefined;
    this.propagationStopped = false;
  }

  stopPropagation(): void {
    this.propagationStopped = true;
  }
}

export type EventHandler = (ev: UIEvent) => void;

export function noopEventHandler(_ev: UIEvent): void {}

export class EventHandlers {
  onClick: EventHandler;
  onMouseDown: EventHandler;
  onMouseUp: EventHandler;
  onMouseMove: EventHandler;
  onMouseEnter: EventHandler;
  onMouseLeave: EventHandler;
  onScroll: EventHandler;
  onKeyDown: EventHandler;
  onKeyUp: EventHandler;
  onTextInput: EventHandler;
  onImePreedit: EventHandler;
  onImeCommit: EventHandler;
  onFocus: EventHandler;
  onBlur: EventHandler;

  constructor() {
    this.onClick = noopEventHandler;
    this.onMouseDown = noopEventHandler;
    this.onMouseUp = noopEventHandler;
    this.onMouseMove = noopEventHandler;
    this.onMouseEnter = noopEventHandler;
    this.onMouseLeave = noopEventHandler;
    this.onScroll = noopEventHandler;
    this.onKeyDown = noopEventHandler;
    this.onKeyUp = noopEventHandler;
    this.onTextInput = noopEventHandler;
    this.onImePreedit = noopEventHandler;
    this.onImeCommit = noopEventHandler;
    this.onFocus = noopEventHandler;
    this.onBlur = noopEventHandler;
  }
}

class NodeIdCounter {
  next: number;
  constructor() {
    this.next = 1;
  }
}

const _nodeIds = new NodeIdCounter();

export function allocNodeId(): number {
  const id = _nodeIds.next;
  _nodeIds.next = _nodeIds.next + 1;
  return id;
}

export class MeasureCache {
  valid: boolean;
  availW: number;
  availH: number;
  hasDefW: boolean;
  hasDefH: boolean;
  width: number;
  height: number;

  constructor() {
    this.valid = false;
    this.availW = -999999;
    this.availH = -999999;
    this.hasDefW = false;
    this.hasDefH = false;
    this.width = 0;
    this.height = 0;
  }
}

export class UINode {
  id: number;
  kind: number;
  key: string;
  tag: string;
  style: Style;
  layout: LayoutBox;

  // 文本与排版缓存
  text: string;
  textLayoutHandle: number;
  textLayoutDirty: boolean;
  textLayoutMaxW: number;

  // 树结构
  parent: UINode | undefined;
  children: List<UINode>;

  // 脏子树标记与双槽布局缓存约束（Slot 0: 最终布局；Slot 1: Pass 1 测量缓存）
  layoutDirty: boolean;
  paintDirty: boolean;
  lastAvailW: number;
  lastAvailH: number;
  lastHasDefW: boolean;
  lastHasDefH: boolean;
  meas: MeasureCache;

  // 滚动偏移
  scrollX: number;
  scrollY: number;

  // 交互与焦点状态
  focusable: boolean;
  preserveFocus: boolean;
  pointerEvents: number;
  hovered: boolean;
  pressed: boolean;
  focused: boolean;

  // 事件处理器与生命周期清理
  handlers: EventHandlers;
  disposers: List<DisposeFn>;
  disposed: boolean;

  constructor(kind: number) {
    this.id = allocNodeId();
    this.kind = kind;
    this.key = "";
    this.tag = "";
    this.style = new Style();
    this.layout = new LayoutBox();

    this.text = "";
    this.textLayoutHandle = 0;
    this.textLayoutDirty = true;
    this.textLayoutMaxW = -1;

    this.parent = undefined;
    this.children = listNew<UINode>();

    this.layoutDirty = true;
    this.paintDirty = true;
    this.lastAvailW = -999999;
    this.lastAvailH = -999999;
    this.lastHasDefW = false;
    this.lastHasDefH = false;
    this.meas = new MeasureCache();

    this.scrollX = 0;
    this.scrollY = 0;

    this.focusable = false;
    this.preserveFocus = false;
    this.pointerEvents = POINTER_EVENTS_AUTO;
    this.hovered = false;
    this.pressed = false;
    this.focused = false;

    this.handlers = new EventHandlers();
    this.disposers = listNew<DisposeFn>();
    this.disposed = false;
  }

  appendChild(child: UINode): void {
    if (child.parent !== undefined) {
      child.parent.removeChild(child);
    }
    child.parent = this;
    listPush(this.children, child);
    this.markLayoutDirty();
  }

  removeChild(child: UINode): void {
    const n = listLen(this.children);
    const next = listNew<UINode>();
    let found = false;
    for (let i = 0; i < n; i = i + 1) {
      const cur = listGet(this.children, i);
      if (cur.id === child.id) {
        found = true;
      } else {
        listPush(next, cur);
      }
    }
    if (found) {
      this.children = next;
      child.parent = undefined;
      this.markLayoutDirty();
    }
  }

  replaceChildren(nextChildren: List<UINode>): void {
    const oldLen = listLen(this.children);
    for (let i = 0; i < oldLen; i = i + 1) {
      listGet(this.children, i).parent = undefined;
    }
    listClear(this.children);
    const newLen = listLen(nextChildren);
    for (let i = 0; i < newLen; i = i + 1) {
      const c = listGet(nextChildren, i);
      c.parent = this;
      listPush(this.children, c);
    }
    this.markLayoutDirty();
  }

  markLayoutDirty(): void {
    let cur: UINode | undefined = this;
    while (cur !== undefined) {
      if (cur.layoutDirty && cur.paintDirty && !cur.meas.valid) {
        break;
      }
      cur.layoutDirty = true;
      cur.paintDirty = true;
      cur.meas.valid = false;
      cur = cur.parent;
    }
  }

  markPaintDirty(): void {
    let cur: UINode | undefined = this;
    while (cur !== undefined) {
      if (cur.paintDirty) {
        break;
      }
      cur.paintDirty = true;
      cur = cur.parent;
    }
  }

  addDisposer(fn: DisposeFn): void {
    if (this.disposed) {
      fn();
      return;
    }
    listPush(this.disposers, fn);
  }

  releaseTextLayout(): void {
    if (this.textLayoutHandle > 0) {
      fontLayoutDestroy(this.textLayoutHandle);
      this.textLayoutHandle = 0;
    }
    this.textLayoutDirty = true;
  }

  dispose(): void {
    if (this.disposed) {
      return;
    }
    this.disposed = true;
    const childLen = listLen(this.children);
    for (let i = 0; i < childLen; i = i + 1) {
      const c = listGet(this.children, i);
      c.parent = undefined;
      c.dispose();
    }
    listClear(this.children);

    const dLen = listLen(this.disposers);
    for (let i = 0; i < dLen; i = i + 1) {
      const fn = listGet(this.disposers, i);
      fn();
    }
    listClear(this.disposers);
    this.releaseTextLayout();
  }
}

export function getAbsoluteX(node: UINode): number {
  let x = node.layout.x + node.style.paint.translateX;
  let cur = node.parent;
  while (cur !== undefined) {
    x = x + cur.layout.x + cur.style.paint.translateX - cur.scrollX;
    cur = cur.parent;
  }
  return x;
}

export function getAbsoluteY(node: UINode): number {
  let y = node.layout.y + node.style.paint.translateY;
  let cur = node.parent;
  while (cur !== undefined) {
    y = y + cur.layout.y + cur.style.paint.translateY - cur.scrollY;
    cur = cur.parent;
  }
  return y;
}
