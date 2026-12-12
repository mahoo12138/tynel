// 绘制遍历、HitTest/事件冒泡/Focus 树分发器与 100k 行虚拟列表（零 any、零 as）
import type { Bytes } from "@tynel/bytes";
import { floor, ceil } from "@tynel/math";
import type { List, Map, Set } from "@tynel/collections";
import {
  listNew, listLen, listGet, listPush,
  mapNew, mapGet, mapSet, mapDelete, mapKeys, mapValues,
  setNew, setAdd, setHas
} from "@tynel/collections";
import {
  EVENT_MOUSE_DOWN, EVENT_MOUSE_UP, EVENT_MOUSE_MOVE, EVENT_SCROLL,
  EVENT_KEY_DOWN, EVENT_KEY_UP, EVENT_TEXT_INPUT,
  EVENT_IME_PREEDIT, EVENT_IME_COMMIT,
  appPollEventCount, appPollEventKind, appPollEventX, appPollEventY,
  appPollEventDeltaX, appPollEventDeltaY, appPollEventButton,
  appPollEventKeyCode, appPollEventModifiers, appPollEventText,
  appPollEventPreeditStart, appPollEventPreeditEnd
} from "@tynel/app";
import type { DisposeFn } from "./signal.ts";
import { createRoot } from "./signal.ts";
import type { EventHandler } from "./node.ts";
import {
  UINode, UIEvent,
  OVERFLOW_HIDDEN, NODE_TEXT, POS_ABSOLUTE,
  POINTER_EVENTS_NONE, POINTER_EVENTS_BOX_NONE,
  getAbsoluteX, getAbsoluteY
} from "./node.ts";
import { ElementBuilder, div } from "./builder.ts";
import { SceneEncoder } from "./scene_encoder.ts";
import { clamp01, scaleColorAlpha } from "./animation.ts";

// =====================================================================
// 1. 节点树绘制遍历 → SceneEncoder（Display List）
// =====================================================================

function paintNode(node: UINode, enc: SceneEncoder, ox: number, oy: number, scale: number, parentAlpha: number): void {
  const st = node.style;
  if (!st.visible) {
    return;
  }

  const pt = st.paint;
  const effAlpha = parentAlpha * clamp01(pt.opacity);
  if (effAlpha <= 0.001) {
    node.paintDirty = false;
    return;
  }

  const ax = ox + node.layout.x + pt.translateX;
  const ay = oy + node.layout.y + pt.translateY;
  const w = node.layout.width;
  const h = node.layout.height;
  const ts = st.text;

  // 1. 阴影
  if (pt.hasShadow && pt.shadowColor !== 0 && w > 0 && h > 0) {
    enc.shadow(
      ax + pt.shadowOffsetX,
      ay + pt.shadowOffsetY,
      w, h,
      scaleColorAlpha(pt.shadowColor, effAlpha),
      pt.radiusTL, pt.radiusTR, pt.radiusBR, pt.radiusBL,
      pt.shadowBlur, pt.shadowSpread
    );
  }

  // 2. 背景渐变或圆角矩形/边框
  if (w > 0 && h > 0) {
    const borderCol = scaleColorAlpha(pt.borderColor, effAlpha);
    if (pt.hasGradient) {
      enc.gradient(
        ax, ay, w, h,
        scaleColorAlpha(pt.gradStartColor, effAlpha),
        scaleColorAlpha(pt.gradEndColor, effAlpha),
        pt.radiusTL, pt.radiusTR, pt.radiusBR, pt.radiusBL,
        pt.gradAngleRad
      );
      if (pt.borderWidth > 0 && borderCol !== 0) {
        enc.quad(
          ax, ay, w, h,
          0, borderCol,
          pt.radiusTL, pt.radiusTR, pt.radiusBR, pt.radiusBL,
          pt.borderWidth, pt.cornerStyle
        );
      }
    } else if (pt.bgColor !== 0 || (pt.borderWidth > 0 && borderCol !== 0)) {
      enc.quad(
        ax, ay, w, h,
        scaleColorAlpha(pt.bgColor, effAlpha), borderCol,
        pt.radiusTL, pt.radiusTR, pt.radiusBR, pt.radiusBL,
        pt.borderWidth, pt.cornerStyle
      );
    }
  }

  // 3. 裁剪栈
  const clipped = st.overflow === OVERFLOW_HIDDEN;
  if (clipped) {
    enc.pushClip(ax, ay, w, h);
  }

  // 4. 文本字形发射
  if (node.kind === NODE_TEXT && node.textLayoutHandle > 0 && ts.textColor !== 0) {
    enc.text(node.textLayoutHandle, ax + st.padLeft, ay + st.padTop, scaleColorAlpha(ts.textColor, effAlpha), scale);
  }

  // 5. 递归子节点（传递累积透明度与滚动/变换偏移）
  const childCount = listLen(node.children);
  const childOX = ax - node.scrollX;
  const childOY = ay - node.scrollY;
  for (let i = 0; i < childCount; i = i + 1) {
    paintNode(listGet(node.children, i), enc, childOX, childOY, scale, effAlpha);
  }

  if (clipped) {
    enc.popClip();
  }

  node.paintDirty = false;
}

export function paintTree(
  root: UINode,
  enc: SceneEncoder,
  scale: number,
  clearColor: number
): Bytes {
  enc.reset(clearColor);
  paintNode(root, enc, 0, 0, scale, 1.0);
  return enc.finish();
}

// =====================================================================
// 2. 逆序 HitTest + 事件冒泡 + Hover/Press + Focus 树分发器
// =====================================================================

function hitTestNode(node: UINode, x: number, y: number, ox: number, oy: number): UINode | undefined {
  const st = node.style;
  if (!st.visible || st.paint.opacity <= 0.001 || node.pointerEvents === POINTER_EVENTS_NONE) {
    return undefined;
  }

  const ax = ox + node.layout.x + st.paint.translateX;
  const ay = oy + node.layout.y + st.paint.translateY;
  const w = node.layout.width;
  const h = node.layout.height;
  const inside = x >= ax && x < ax + w && y >= ay && y < ay + h;

  if (st.overflow === OVERFLOW_HIDDEN && !inside) {
    return undefined;
  }

  // 逆序遍历子节点：后绘制（顶层）的节点优先命中
  const childCount = listLen(node.children);
  const childOX = ax - node.scrollX;
  const childOY = ay - node.scrollY;
  for (let i = childCount - 1; i >= 0; i = i - 1) {
    const hit = hitTestNode(listGet(node.children, i), x, y, childOX, childOY);
    if (hit !== undefined) {
      return hit;
    }
  }

  // POINTER_EVENTS_BOX_NONE 容器本身不吞噬事件，穿透给下层同级节点
  if (inside && node.pointerEvents !== POINTER_EVENTS_BOX_NONE) {
    return node;
  }
  return undefined;
}

export function hitTest(root: UINode, x: number, y: number): UINode | undefined {
  return hitTestNode(root, x, y, 0, 0);
}

function collectAncestors(node: UINode | undefined): List<UINode> {
  const chain = listNew<UINode>();
  let cur = node;
  while (cur !== undefined) {
    listPush(chain, cur);
    cur = cur.parent;
  }
  return chain;
}

function collectFocusable(node: UINode, out: List<UINode>): void {
  if (!node.style.visible) {
    return;
  }
  if (node.focusable) {
    listPush(out, node);
  }
  const n = listLen(node.children);
  for (let i = 0; i < n; i = i + 1) {
    collectFocusable(listGet(node.children, i), out);
  }
}

function findNearestFocusable(node: UINode | undefined): UINode | undefined {
  let cur = node;
  while (cur !== undefined) {
    if (cur.focusable && cur.style.visible) {
      return cur;
    }
    cur = cur.parent;
  }
  return undefined;
}

function shouldPreserveFocus(node: UINode | undefined): boolean {
  let cur = node;
  while (cur !== undefined) {
    if (cur.preserveFocus) {
      return true;
    }
    cur = cur.parent;
  }
  return false;
}

function isSameOrDescendant(candidate: UINode | undefined, ancestor: UINode): boolean {
  let cur = candidate;
  while (cur !== undefined) {
    if (cur.id === ancestor.id) {
      return true;
    }
    cur = cur.parent;
  }
  return false;
}

function bubbleEvent(
  target: UINode | undefined,
  ev: UIEvent,
  getHandler: (n: UINode) => EventHandler
): void {
  ev.target = target;
  if (target === undefined) {
    return;
  }
  let curAbsX = getAbsoluteX(target);
  let curAbsY = getAbsoluteY(target);
  let cur: UINode | undefined = target;
  while (cur !== undefined && !ev.propagationStopped) {
    const handler = getHandler(cur);
    ev.currentTarget = cur;
    ev.localX = ev.x - curAbsX;
    ev.localY = ev.y - curAbsY;
    handler(ev);
    const parent: UINode | undefined = cur.parent;
    if (parent !== undefined) {
      curAbsX = curAbsX - cur.layout.x - cur.style.paint.translateX + parent.scrollX;
      curAbsY = curAbsY - cur.layout.y - cur.style.paint.translateY + parent.scrollY;
    }
    cur = parent;
  }
}

export const KEY_TAB_MAC = 48;
export const KEY_TAB_ASCII = 9;

export class EventDispatcher {
  root: UINode;
  hoveredNode: UINode | undefined;
  pressedNode: UINode | undefined;
  focusedNode: UINode | undefined;

  constructor(root: UINode) {
    this.root = root;
    this.hoveredNode = undefined;
    this.pressedNode = undefined;
    this.focusedNode = undefined;
  }

  focus(node: UINode | undefined): void {
    const prev = this.focusedNode;
    if (prev !== undefined && node !== undefined && prev.id === node.id) {
      return;
    }
    if (prev === undefined && node === undefined) {
      return;
    }
    if (prev !== undefined) {
      prev.focused = false;
      const onBlur = prev.handlers.onBlur;
      const blurEv = new UIEvent(EVENT_KEY_UP);
      blurEv.target = prev;
      blurEv.currentTarget = prev;
      onBlur(blurEv);
    }
    this.focusedNode = node;
    if (node !== undefined) {
      node.focused = true;
      const onFocus = node.handlers.onFocus;
      const focusEv = new UIEvent(EVENT_KEY_DOWN);
      focusEv.target = node;
      focusEv.currentTarget = node;
      onFocus(focusEv);
    }
  }

  focusNext(): UINode | undefined {
    const list = listNew<UINode>();
    collectFocusable(this.root, list);
    const n = listLen(list);
    if (n === 0) {
      this.focus(undefined);
      return undefined;
    }
    if (this.focusedNode === undefined) {
      const first = listGet(list, 0);
      this.focus(first);
      return first;
    }
    const curId = this.focusedNode.id;
    let nextIdx = 0;
    for (let i = 0; i < n; i = i + 1) {
      if (listGet(list, i).id === curId) {
        nextIdx = (i + 1) % n;
        break;
      }
    }
    const nextNode = listGet(list, nextIdx);
    this.focus(nextNode);
    return nextNode;
  }

  dispatchMouseMove(x: number, y: number): void {
    const target = hitTest(this.root, x, y);
    const prevChain = collectAncestors(this.hoveredNode);
    const nextChain = collectAncestors(target);

    const prevIds = setNew<number>();
    const prevLen = listLen(prevChain);
    for (let i = 0; i < prevLen; i = i + 1) {
      setAdd(prevIds, listGet(prevChain, i).id);
    }

    const nextIds = setNew<number>();
    const nextLen = listLen(nextChain);
    for (let i = 0; i < nextLen; i = i + 1) {
      setAdd(nextIds, listGet(nextChain, i).id);
    }

    // 触发离场链 onMouseLeave
    for (let i = 0; i < prevLen; i = i + 1) {
      const n = listGet(prevChain, i);
      if (!setHas(nextIds, n.id)) {
        n.hovered = false;
        const onLeave = n.handlers.onMouseLeave;
        const ev = new UIEvent(EVENT_MOUSE_MOVE);
        ev.x = x;
        ev.y = y;
        ev.target = n;
        ev.currentTarget = n;
        ev.localX = x - getAbsoluteX(n);
        ev.localY = y - getAbsoluteY(n);
        onLeave(ev);
      }
    }

    // 触发入场链 onMouseEnter
    for (let i = nextLen - 1; i >= 0; i = i - 1) {
      const n = listGet(nextChain, i);
      if (!setHas(prevIds, n.id)) {
        n.hovered = true;
        const onEnter = n.handlers.onMouseEnter;
        const ev = new UIEvent(EVENT_MOUSE_MOVE);
        ev.x = x;
        ev.y = y;
        ev.target = n;
        ev.currentTarget = n;
        ev.localX = x - getAbsoluteX(n);
        ev.localY = y - getAbsoluteY(n);
        onEnter(ev);
      }
    }

    this.hoveredNode = target;

    const moveEv = new UIEvent(EVENT_MOUSE_MOVE);
    moveEv.x = x;
    moveEv.y = y;
    bubbleEvent(target, moveEv, (n) => n.handlers.onMouseMove);
  }

  dispatchMouseDown(x: number, y: number, button: number): void {
    const target = hitTest(this.root, x, y);
    if (this.pressedNode !== undefined) {
      this.pressedNode.pressed = false;
    }
    this.pressedNode = target;
    if (target !== undefined) {
      target.pressed = true;
    }

    if (!shouldPreserveFocus(target)) {
      const focusTarget = findNearestFocusable(target);
      this.focus(focusTarget);
    }

    const ev = new UIEvent(EVENT_MOUSE_DOWN);
    ev.x = x;
    ev.y = y;
    ev.button = button;
    bubbleEvent(target, ev, (n) => n.handlers.onMouseDown);
  }

  dispatchMouseUp(x: number, y: number, button: number): void {
    const target = hitTest(this.root, x, y);
    const prevPressed = this.pressedNode;
    if (prevPressed !== undefined) {
      prevPressed.pressed = false;
    }
    this.pressedNode = undefined;

    const upEv = new UIEvent(EVENT_MOUSE_UP);
    upEv.x = x;
    upEv.y = y;
    upEv.button = button;
    bubbleEvent(target, upEv, (n) => n.handlers.onMouseUp);

    if (prevPressed !== undefined && target !== undefined) {
      if (isSameOrDescendant(target, prevPressed) || isSameOrDescendant(prevPressed, target)) {
        const clickEv = new UIEvent(EVENT_MOUSE_UP);
        clickEv.x = x;
        clickEv.y = y;
        clickEv.button = button;
        bubbleEvent(target, clickEv, (n) => n.handlers.onClick);
      }
    }
  }

  dispatchScroll(x: number, y: number, deltaX: number, deltaY: number): void {
    const target = hitTest(this.root, x, y);
    const ev = new UIEvent(EVENT_SCROLL);
    ev.x = x;
    ev.y = y;
    ev.deltaX = deltaX;
    ev.deltaY = deltaY;
    bubbleEvent(target, ev, (n) => n.handlers.onScroll);
  }

  dispatchKeyDown(keyCode: number, modifiers: number): void {
    const target = this.focusedNode !== undefined ? this.focusedNode : this.root;
    const ev = new UIEvent(EVENT_KEY_DOWN);
    ev.keyCode = keyCode;
    ev.modifiers = modifiers;
    bubbleEvent(target, ev, (n) => n.handlers.onKeyDown);

    if (!ev.propagationStopped && (keyCode === KEY_TAB_MAC || keyCode === KEY_TAB_ASCII)) {
      this.focusNext();
    }
  }

  dispatchKeyUp(keyCode: number, modifiers: number): void {
    const target = this.focusedNode !== undefined ? this.focusedNode : this.root;
    const ev = new UIEvent(EVENT_KEY_UP);
    ev.keyCode = keyCode;
    ev.modifiers = modifiers;
    bubbleEvent(target, ev, (n) => n.handlers.onKeyUp);
  }

  dispatchTextInput(text: string): void {
    const target = this.focusedNode !== undefined ? this.focusedNode : this.root;
    const ev = new UIEvent(EVENT_TEXT_INPUT);
    ev.text = text;
    bubbleEvent(target, ev, (n) => n.handlers.onTextInput);
  }

  dispatchImePreedit(text: string, selStart: number, selEnd: number): void {
    const target = this.focusedNode !== undefined ? this.focusedNode : this.root;
    const ev = new UIEvent(EVENT_IME_PREEDIT);
    ev.text = text;
    ev.preeditStart = selStart;
    ev.preeditEnd = selEnd;
    bubbleEvent(target, ev, (n) => n.handlers.onImePreedit);
  }

  dispatchImeCommit(text: string): void {
    const target = this.focusedNode !== undefined ? this.focusedNode : this.root;
    const ev = new UIEvent(EVENT_IME_COMMIT);
    ev.text = text;
    bubbleEvent(target, ev, (n) => n.handlers.onImeCommit);
  }

  processAppEvents(): number {
    const count = appPollEventCount();
    for (let i = 0; i < count; i = i + 1) {
      const kind = appPollEventKind(i);
      if (kind === EVENT_MOUSE_MOVE) {
        this.dispatchMouseMove(appPollEventX(i), appPollEventY(i));
      } else if (kind === EVENT_MOUSE_DOWN) {
        this.dispatchMouseDown(appPollEventX(i), appPollEventY(i), appPollEventButton(i));
      } else if (kind === EVENT_MOUSE_UP) {
        this.dispatchMouseUp(appPollEventX(i), appPollEventY(i), appPollEventButton(i));
      } else if (kind === EVENT_SCROLL) {
        this.dispatchScroll(
          appPollEventX(i), appPollEventY(i),
          appPollEventDeltaX(i), appPollEventDeltaY(i)
        );
      } else if (kind === EVENT_KEY_DOWN) {
        this.dispatchKeyDown(appPollEventKeyCode(i), appPollEventModifiers(i));
      } else if (kind === EVENT_KEY_UP) {
        this.dispatchKeyUp(appPollEventKeyCode(i), appPollEventModifiers(i));
      } else if (kind === EVENT_TEXT_INPUT) {
        this.dispatchTextInput(appPollEventText(i));
      } else if (kind === EVENT_IME_PREEDIT) {
        this.dispatchImePreedit(
          appPollEventText(i),
          appPollEventPreeditStart(i),
          appPollEventPreeditEnd(i)
        );
      } else if (kind === EVENT_IME_COMMIT) {
        this.dispatchImeCommit(appPollEventText(i));
      }
    }
    return count;
  }
}

// =====================================================================
// 3. O(visible) 100,000 行虚拟列表（VirtualList）
// =====================================================================

class VirtualRowEntry {
  node: UINode;
  disposeScope: DisposeFn;

  constructor(node: UINode, disposeScope: DisposeFn) {
    this.node = node;
    this.disposeScope = disposeScope;
  }
}

export class VirtualList<T> {
  builder: ElementBuilder;
  root: UINode;
  _items: T[];
  _rowHeight: number;
  _viewportHeight: number;
  _overscan: number;
  _scrollY: number;
  _renderRow: (item: T, index: number) => ElementBuilder;
  _activeRows: Map<number, VirtualRowEntry>;
  _rangeStart: number;
  _rangeEnd: number;

  constructor(
    items: T[],
    rowHeight: number,
    viewportHeight: number,
    overscan: number,
    renderRow: (item: T, index: number) => ElementBuilder
  ) {
    this._items = items;
    this._rowHeight = rowHeight > 1 ? rowHeight : 1;
    this._viewportHeight = viewportHeight > 0 ? viewportHeight : 100;
    this._overscan = overscan >= 0 ? overscan : 2;
    this._scrollY = 0;
    this._renderRow = renderRow;
    this._activeRows = mapNew<number, VirtualRowEntry>();
    this._rangeStart = 0;
    this._rangeEnd = -1;

    const self = this;
    this.builder = div()
      .h(this._viewportHeight)
      .overflowHidden()
      .onScroll((ev) => {
        self.scrollBy(ev.deltaY);
      });
    this.root = this.builder.node;
    this.root.addDisposer(() => {
      self._disposeAllRows();
    });

    this.syncWindow();
  }

  setItems(items: T[]): void {
    this._disposeAllRows();
    this._items = items;
    this.scrollTo(this._scrollY);
  }

  getScrollY(): number {
    return this._scrollY;
  }

  getTotalHeight(): number {
    return this._items.length * this._rowHeight;
  }

  getMaterializedCount(): number {
    return listLen(this.root.children);
  }

  getVisibleRangeStart(): number {
    return this._rangeStart;
  }

  getVisibleRangeEnd(): number {
    return this._rangeEnd;
  }

  scrollBy(deltaY: number): void {
    this.scrollTo(this._scrollY + deltaY);
  }

  scrollTo(nextY: number): void {
    const maxScroll = this.getTotalHeight() - this._viewportHeight;
    let clamped = nextY;
    if (clamped < 0) {
      clamped = 0;
    }
    if (maxScroll <= 0) {
      clamped = 0;
    } else if (clamped > maxScroll) {
      clamped = maxScroll;
    }
    this._scrollY = clamped;
    this.syncWindow();
  }

  syncWindow(): void {
    const total = this._items.length;
    if (total === 0) {
      this._disposeAllRows();
      this._rangeStart = 0;
      this._rangeEnd = -1;
      this.root.replaceChildren(listNew<UINode>());
      return;
    }

    const rawStart = floor(this._scrollY / this._rowHeight) - this._overscan;
    const rawEnd = ceil((this._scrollY + this._viewportHeight) / this._rowHeight) + this._overscan;
    const start = rawStart < 0 ? 0 : rawStart;
    const end = rawEnd >= total ? total - 1 : rawEnd;

    this._rangeStart = start;
    this._rangeEnd = end;

    // 1. 淘汰离开可见窗口的行（零内存与订阅泄漏）
    const existingKeys = mapKeys(this._activeRows);
    const ekLen = existingKeys.length;
    for (let i = 0; i < ekLen; i = i + 1) {
      const idx = existingKeys[i];
      if (idx < start || idx > end) {
        const old = mapGet(this._activeRows, idx);
        if (old !== undefined) {
          const ds = old.disposeScope;
          ds();
          old.node.dispose();
        }
        mapDelete(this._activeRows, idx);
      }
    }

    // 2. 复用存活行（仅更新 top 偏移，内部子树零重排），按需物化新进入行
    const nextChildren = listNew<UINode>();
    const renderRow = this._renderRow;
    for (let idx = start; idx <= end; idx = idx + 1) {
      const yOffset = idx * this._rowHeight - this._scrollY;
      const existing = mapGet(this._activeRows, idx);
      if (existing !== undefined) {
        existing.node.style.top = yOffset;
        listPush(nextChildren, existing.node);
      } else {
        let scopeDispose: DisposeFn = () => {};
        const item = this._items[idx];
        const rowNode = createRoot<UINode>((dispose) => {
          scopeDispose = dispose;
          const rowBuilder = renderRow(item, idx);
          const n = rowBuilder.node;
          n.style.position = POS_ABSOLUTE;
          n.style.left = 0;
          n.style.right = 0;
          n.style.top = yOffset;
          n.style.height = this._rowHeight;
          return n;
        });
        mapSet(this._activeRows, idx, new VirtualRowEntry(rowNode, scopeDispose));
        listPush(nextChildren, rowNode);
      }
    }

    this.root.replaceChildren(nextChildren);
  }

  _disposeAllRows(): void {
    const vals = mapValues(this._activeRows);
    const n = vals.length;
    for (let i = 0; i < n; i = i + 1) {
      const ds = vals[i].disposeScope;
      ds();
      vals[i].node.dispose();
    }
    const keys = mapKeys(this._activeRows);
    for (let i = 0; i < keys.length; i = i + 1) {
      mapDelete(this._activeRows, keys[i]);
    }
  }

  dispose(): void {
    this.root.dispose();
  }
}

export function createVirtualList<T>(
  items: T[],
  rowHeight: number,
  viewportHeight: number,
  overscan: number,
  renderRow: (item: T, index: number) => ElementBuilder
): VirtualList<T> {
  return new VirtualList<T>(items, rowHeight, viewportHeight, overscan, renderRow);
}
