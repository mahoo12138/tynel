// GPUI 风格流式 Builder + MyGo 1.0 细粒度响应式绑定与控制流（零 any、零 as）
import type { List, Map, Set } from "@tynel/collections";
import {
  listNew, listLen, listGet, listPush,
  mapNew, mapGet, mapSet, mapDelete, mapKeys, mapValues,
  setNew, setAdd, setHas
} from "@tynel/collections";
import { CORNER_CIRCULAR, CORNER_SQUIRCLE, gfxPackRgba } from "@tynel/gfx";
import type { DisposeFn } from "./signal.ts";
import { createEffect, createRoot } from "./signal.ts";
import type { EventHandler } from "./node.ts";
import {
  UINode, Style, PaintStyle,
  DIR_ROW, DIR_COL,
  ALIGN_START, ALIGN_CENTER, ALIGN_END, ALIGN_STRETCH,
  JUSTIFY_START, JUSTIFY_CENTER, JUSTIFY_END, JUSTIFY_SPACE_BETWEEN, JUSTIFY_SPACE_AROUND,
  POS_RELATIVE, POS_ABSOLUTE,
  OVERFLOW_VISIBLE, OVERFLOW_HIDDEN,
  NODE_BOX, NODE_TEXT,
  POINTER_EVENTS_NONE, POINTER_EVENTS_BOX_NONE
} from "./node.ts";

export function rgba(r: number, g: number, b: number, a: number): number {
  return gfxPackRgba(r, g, b, a);
}

export class ElementBuilder {
  node: UINode;

  constructor(node: UINode) {
    this.node = node;
  }

  build(): UINode {
    return this.node;
  }

  // 元信息
  key(k: string): ElementBuilder {
    this.node.key = k;
    return this;
  }

  tag(t: string): ElementBuilder {
    this.node.tag = t;
    return this;
  }

  focusable(on: boolean): ElementBuilder {
    this.node.focusable = on;
    return this;
  }

  preserveFocus(on: boolean): ElementBuilder {
    this.node.preserveFocus = on;
    return this;
  }

  pointerEvents(mode: number): ElementBuilder {
    this.node.pointerEvents = mode;
    return this;
  }

  ignorePointer(): ElementBuilder {
    this.node.pointerEvents = POINTER_EVENTS_NONE;
    return this;
  }

  passthroughContainer(): ElementBuilder {
    this.node.pointerEvents = POINTER_EVENTS_BOX_NONE;
    return this;
  }

  // Flexbox 方向与对齐
  flexRow(): ElementBuilder {
    this.node.style.direction = DIR_ROW;
    return this;
  }

  flexCol(): ElementBuilder {
    this.node.style.direction = DIR_COL;
    return this;
  }

  itemsStart(): ElementBuilder {
    this.node.style.alignItems = ALIGN_START;
    return this;
  }

  itemsCenter(): ElementBuilder {
    this.node.style.alignItems = ALIGN_CENTER;
    return this;
  }

  itemsEnd(): ElementBuilder {
    this.node.style.alignItems = ALIGN_END;
    return this;
  }

  itemsStretch(): ElementBuilder {
    this.node.style.alignItems = ALIGN_STRETCH;
    return this;
  }

  justifyStart(): ElementBuilder {
    this.node.style.justifyContent = JUSTIFY_START;
    return this;
  }

  justifyCenter(): ElementBuilder {
    this.node.style.justifyContent = JUSTIFY_CENTER;
    return this;
  }

  justifyEnd(): ElementBuilder {
    this.node.style.justifyContent = JUSTIFY_END;
    return this;
  }

  justifyBetween(): ElementBuilder {
    this.node.style.justifyContent = JUSTIFY_SPACE_BETWEEN;
    return this;
  }

  justifyAround(): ElementBuilder {
    this.node.style.justifyContent = JUSTIFY_SPACE_AROUND;
    return this;
  }

  // 尺寸与弹性
  w(v: number): ElementBuilder {
    this.node.style.width = v;
    return this;
  }

  h(v: number): ElementBuilder {
    this.node.style.height = v;
    return this;
  }

  size(width: number, height: number): ElementBuilder {
    this.node.style.width = width;
    this.node.style.height = height;
    return this;
  }

  minW(v: number): ElementBuilder {
    this.node.style.minWidth = v;
    return this;
  }

  minH(v: number): ElementBuilder {
    this.node.style.minHeight = v;
    return this;
  }

  maxW(v: number): ElementBuilder {
    this.node.style.maxWidth = v;
    return this;
  }

  maxH(v: number): ElementBuilder {
    this.node.style.maxHeight = v;
    return this;
  }

  flexGrow(v: number): ElementBuilder {
    this.node.style.flexGrow = v;
    return this;
  }

  flexShrink(v: number): ElementBuilder {
    this.node.style.flexShrink = v;
    return this;
  }

  flexBasis(v: number): ElementBuilder {
    this.node.style.flexBasis = v;
    return this;
  }

  // 间距与边距
  gap(v: number): ElementBuilder {
    this.node.style.gap = v;
    return this;
  }

  p(v: number): ElementBuilder {
    const s = this.node.style;
    s.padTop = v;
    s.padRight = v;
    s.padBottom = v;
    s.padLeft = v;
    return this;
  }

  px(v: number): ElementBuilder {
    this.node.style.padLeft = v;
    this.node.style.padRight = v;
    return this;
  }

  py(v: number): ElementBuilder {
    this.node.style.padTop = v;
    this.node.style.padBottom = v;
    return this;
  }

  pt(v: number): ElementBuilder {
    this.node.style.padTop = v;
    return this;
  }

  pr(v: number): ElementBuilder {
    this.node.style.padRight = v;
    return this;
  }

  pb(v: number): ElementBuilder {
    this.node.style.padBottom = v;
    return this;
  }

  pl(v: number): ElementBuilder {
    this.node.style.padLeft = v;
    return this;
  }

  m(v: number): ElementBuilder {
    const s = this.node.style;
    s.marginTop = v;
    s.marginRight = v;
    s.marginBottom = v;
    s.marginLeft = v;
    return this;
  }

  mt(v: number): ElementBuilder {
    this.node.style.marginTop = v;
    return this;
  }

  mr(v: number): ElementBuilder {
    this.node.style.marginRight = v;
    return this;
  }

  mb(v: number): ElementBuilder {
    this.node.style.marginBottom = v;
    return this;
  }

  ml(v: number): ElementBuilder {
    this.node.style.marginLeft = v;
    return this;
  }

  // 定位与裁剪
  relative(): ElementBuilder {
    this.node.style.position = POS_RELATIVE;
    return this;
  }

  absolute(): ElementBuilder {
    this.node.style.position = POS_ABSOLUTE;
    return this;
  }

  top(v: number): ElementBuilder {
    this.node.style.top = v;
    return this;
  }

  right(v: number): ElementBuilder {
    this.node.style.right = v;
    return this;
  }

  bottom(v: number): ElementBuilder {
    this.node.style.bottom = v;
    return this;
  }

  left(v: number): ElementBuilder {
    this.node.style.left = v;
    return this;
  }

  overflowHidden(): ElementBuilder {
    this.node.style.overflow = OVERFLOW_HIDDEN;
    return this;
  }

  overflowVisible(): ElementBuilder {
    this.node.style.overflow = OVERFLOW_VISIBLE;
    return this;
  }

  visible(v: boolean): ElementBuilder {
    this.node.style.visible = v;
    return this;
  }

  // 视觉样式
  bg(color: number): ElementBuilder {
    this.node.style.paint.bgColor = color;
    return this;
  }

  border(width: number, color: number): ElementBuilder {
    this.node.style.paint.borderWidth = width;
    this.node.style.paint.borderColor = color;
    return this;
  }

  rounded(r: number): ElementBuilder {
    const p = this.node.style.paint;
    p.radiusTL = r;
    p.radiusTR = r;
    p.radiusBR = r;
    p.radiusBL = r;
    return this;
  }

  roundedCorners(tl: number, tr: number, br: number, bl: number): ElementBuilder {
    const p = this.node.style.paint;
    p.radiusTL = tl;
    p.radiusTR = tr;
    p.radiusBR = br;
    p.radiusBL = bl;
    return this;
  }

  squircle(): ElementBuilder {
    this.node.style.paint.cornerStyle = CORNER_SQUIRCLE;
    return this;
  }

  circular(): ElementBuilder {
    this.node.style.paint.cornerStyle = CORNER_CIRCULAR;
    return this;
  }

  shadow(color: number, offsetX: number, offsetY: number, blur: number, spread: number): ElementBuilder {
    const p = this.node.style.paint;
    p.hasShadow = true;
    p.shadowColor = color;
    p.shadowOffsetX = offsetX;
    p.shadowOffsetY = offsetY;
    p.shadowBlur = blur;
    p.shadowSpread = spread;
    return this;
  }

  gradient(startColor: number, endColor: number, angleRad: number): ElementBuilder {
    const p = this.node.style.paint;
    p.hasGradient = true;
    p.gradStartColor = startColor;
    p.gradEndColor = endColor;
    p.gradAngleRad = angleRad;
    return this;
  }

  opacity(v: number): ElementBuilder {
    this.node.style.paint.opacity = v;
    return this;
  }

  translate(dx: number, dy: number): ElementBuilder {
    this.node.style.paint.translateX = dx;
    this.node.style.paint.translateY = dy;
    return this;
  }

  translateX(dx: number): ElementBuilder {
    this.node.style.paint.translateX = dx;
    return this;
  }

  translateY(dy: number): ElementBuilder {
    this.node.style.paint.translateY = dy;
    return this;
  }

  // 文本属性
  font(name: string): ElementBuilder {
    this.node.style.text.fontName = name;
    this.node.textLayoutDirty = true;
    return this;
  }

  fontSize(size: number): ElementBuilder {
    this.node.style.text.fontSize = size;
    this.node.textLayoutDirty = true;
    return this;
  }

  textColor(color: number): ElementBuilder {
    this.node.style.text.textColor = color;
    return this;
  }

  maxLines(n: number): ElementBuilder {
    this.node.style.text.maxLines = n;
    this.node.textLayoutDirty = true;
    return this;
  }

  ellipsis(on: boolean): ElementBuilder {
    this.node.style.text.ellipsis = on;
    this.node.textLayoutDirty = true;
    return this;
  }

  // 事件绑定
  onClick(fn: EventHandler): ElementBuilder {
    this.node.handlers.onClick = fn;
    return this;
  }

  onMouseDown(fn: EventHandler): ElementBuilder {
    this.node.handlers.onMouseDown = fn;
    return this;
  }

  onMouseUp(fn: EventHandler): ElementBuilder {
    this.node.handlers.onMouseUp = fn;
    return this;
  }

  onMouseMove(fn: EventHandler): ElementBuilder {
    this.node.handlers.onMouseMove = fn;
    return this;
  }

  onMouseEnter(fn: EventHandler): ElementBuilder {
    this.node.handlers.onMouseEnter = fn;
    return this;
  }

  onMouseLeave(fn: EventHandler): ElementBuilder {
    this.node.handlers.onMouseLeave = fn;
    return this;
  }

  onScroll(fn: EventHandler): ElementBuilder {
    this.node.handlers.onScroll = fn;
    return this;
  }

  onKeyDown(fn: EventHandler): ElementBuilder {
    this.node.handlers.onKeyDown = fn;
    return this;
  }

  onKeyUp(fn: EventHandler): ElementBuilder {
    this.node.handlers.onKeyUp = fn;
    return this;
  }

  onTextInput(fn: EventHandler): ElementBuilder {
    this.node.handlers.onTextInput = fn;
    return this;
  }

  onImePreedit(fn: EventHandler): ElementBuilder {
    this.node.handlers.onImePreedit = fn;
    return this;
  }

  onImeCommit(fn: EventHandler): ElementBuilder {
    this.node.handlers.onImeCommit = fn;
    return this;
  }

  onFocus(fn: EventHandler): ElementBuilder {
    this.node.handlers.onFocus = fn;
    return this;
  }

  onBlur(fn: EventHandler): ElementBuilder {
    this.node.handlers.onBlur = fn;
    return this;
  }

  // 子节点挂载
  child(c: ElementBuilder): ElementBuilder {
    this.node.appendChild(c.node);
    return this;
  }

  childNode(n: UINode): ElementBuilder {
    this.node.appendChild(n);
    return this;
  }

  children(list: ElementBuilder[]): ElementBuilder {
    const n = list.length;
    for (let i = 0; i < n; i = i + 1) {
      this.node.appendChild(list[i].node);
    }
    return this;
  }

  // =====================================================================
  // MyGo 1.0 细粒度响应式属性绑定（Views Run Once，无 VDOM）
  // =====================================================================

  // 纯绘制属性：只触发 markPaintDirty()，零重排！
  bindBg(fn: () => number): ElementBuilder {
    const node = this.node;
    const eff = createEffect(() => {
      const next = fn();
      if (node.style.paint.bgColor !== next) {
        node.style.paint.bgColor = next;
        node.markPaintDirty();
      }
    });
    node.addDisposer(() => {
      eff.dispose();
    });
    return this;
  }

  bindBorderColor(fn: () => number): ElementBuilder {
    const node = this.node;
    const eff = createEffect(() => {
      const next = fn();
      if (node.style.paint.borderColor !== next) {
        node.style.paint.borderColor = next;
        node.markPaintDirty();
      }
    });
    node.addDisposer(() => {
      eff.dispose();
    });
    return this;
  }

  bindTextColor(fn: () => number): ElementBuilder {
    const node = this.node;
    const eff = createEffect(() => {
      const next = fn();
      if (node.style.text.textColor !== next) {
        node.style.text.textColor = next;
        node.markPaintDirty();
      }
    });
    node.addDisposer(() => {
      eff.dispose();
    });
    return this;
  }

  bindShadowColor(fn: () => number): ElementBuilder {
    const node = this.node;
    const eff = createEffect(() => {
      const next = fn();
      if (node.style.paint.shadowColor !== next) {
        node.style.paint.shadowColor = next;
        node.markPaintDirty();
      }
    });
    node.addDisposer(() => {
      eff.dispose();
    });
    return this;
  }

  bindGradient(startFn: () => number, endFn: () => number, angleRad: number): ElementBuilder {
    const node = this.node;
    const eff = createEffect(() => {
      const s = startFn();
      const e = endFn();
      const p = node.style.paint;
      if (!p.hasGradient || p.gradStartColor !== s || p.gradEndColor !== e || p.gradAngleRad !== angleRad) {
        p.hasGradient = true;
        p.gradStartColor = s;
        p.gradEndColor = e;
        p.gradAngleRad = angleRad;
        node.markPaintDirty();
      }
    });
    node.addDisposer(() => {
      eff.dispose();
    });
    return this;
  }

  bindOpacity(fn: () => number): ElementBuilder {
    const node = this.node;
    const eff = createEffect(() => {
      const next = fn();
      if (node.style.paint.opacity !== next) {
        node.style.paint.opacity = next;
        node.markPaintDirty();
      }
    });
    node.addDisposer(() => {
      eff.dispose();
    });
    return this;
  }

  bindTranslateX(fn: () => number): ElementBuilder {
    const node = this.node;
    const eff = createEffect(() => {
      const next = fn();
      if (node.style.paint.translateX !== next) {
        node.style.paint.translateX = next;
        node.markPaintDirty();
      }
    });
    node.addDisposer(() => {
      eff.dispose();
    });
    return this;
  }

  bindTranslateY(fn: () => number): ElementBuilder {
    const node = this.node;
    const eff = createEffect(() => {
      const next = fn();
      if (node.style.paint.translateY !== next) {
        node.style.paint.translateY = next;
        node.markPaintDirty();
      }
    });
    node.addDisposer(() => {
      eff.dispose();
    });
    return this;
  }

  // 批量绘制属性绑定：单次 Effect 同步更新位移/颜色/透明度，零重排且大幅降低大规模 2D 动画开销
  bindPaint(fn: (p: PaintStyle) => void): ElementBuilder {
    const node = this.node;
    const eff = createEffect(() => {
      fn(node.style.paint);
      node.markPaintDirty();
    });
    node.addDisposer(() => {
      eff.dispose();
    });
    return this;
  }

  // 布局属性：精确标脏对应节点及其祖先路径
  bindDirection(fn: () => number): ElementBuilder {
    const node = this.node;
    const eff = createEffect(() => {
      const next = fn();
      if (node.style.direction !== next) {
        node.style.direction = next;
        node.markLayoutDirty();
      }
    });
    node.addDisposer(() => {
      eff.dispose();
    });
    return this;
  }

  bindGap(fn: () => number): ElementBuilder {
    const node = this.node;
    const eff = createEffect(() => {
      const next = fn();
      if (node.style.gap !== next) {
        node.style.gap = next;
        node.markLayoutDirty();
      }
    });
    node.addDisposer(() => {
      eff.dispose();
    });
    return this;
  }

  bindText(fn: () => string): ElementBuilder {
    const node = this.node;
    const eff = createEffect(() => {
      const next = fn();
      if (node.text !== next) {
        node.text = next;
        node.textLayoutDirty = true;
        node.markLayoutDirty();
      }
    });
    node.addDisposer(() => {
      eff.dispose();
    });
    return this;
  }

  bindVisible(fn: () => boolean): ElementBuilder {
    const node = this.node;
    const eff = createEffect(() => {
      const next = fn();
      if (node.style.visible !== next) {
        node.style.visible = next;
        node.markLayoutDirty();
      }
    });
    node.addDisposer(() => {
      eff.dispose();
    });
    return this;
  }

  bindWidth(fn: () => number): ElementBuilder {
    const node = this.node;
    const eff = createEffect(() => {
      const next = fn();
      if (node.style.width !== next) {
        node.style.width = next;
        node.markLayoutDirty();
      }
    });
    node.addDisposer(() => {
      eff.dispose();
    });
    return this;
  }

  bindHeight(fn: () => number): ElementBuilder {
    const node = this.node;
    const eff = createEffect(() => {
      const next = fn();
      if (node.style.height !== next) {
        node.style.height = next;
        node.markLayoutDirty();
      }
    });
    node.addDisposer(() => {
      eff.dispose();
    });
    return this;
  }

  bindStyle(fn: (s: Style) => void): ElementBuilder {
    const node = this.node;
    const eff = createEffect(() => {
      fn(node.style);
      node.markLayoutDirty();
    });
    node.addDisposer(() => {
      eff.dispose();
    });
    return this;
  }
}

export function div(): ElementBuilder {
  return new ElementBuilder(new UINode(NODE_BOX));
}

export function text(content: string): ElementBuilder {
  const n = new UINode(NODE_TEXT);
  n.text = content;
  return new ElementBuilder(n);
}

// =====================================================================
// 响应式控制流：show / each（Keyed 节点复用 + 确定性清理）
// =====================================================================

function noopDispose(): void {}

class ShowSlot {
  active: boolean;
  childNode: UINode | undefined;
  disposeScope: DisposeFn;

  constructor() {
    this.active = false;
    this.childNode = undefined;
    this.disposeScope = noopDispose;
  }
}

export function show(when: () => boolean, render: () => ElementBuilder): ElementBuilder {
  const container = div();
  const host = container.node;
  const slot = new ShowSlot();

  const teardown = (): void => {
    const ds = slot.disposeScope;
    ds();
    slot.disposeScope = noopDispose;
    if (slot.childNode !== undefined) {
      host.removeChild(slot.childNode);
      slot.childNode.dispose();
      slot.childNode = undefined;
    }
  };

  const eff = createEffect(() => {
    const cond = when();
    if (cond === slot.active) {
      return;
    }
    slot.active = cond;
    if (cond) {
      const built = createRoot<UINode>((dispose) => {
        slot.disposeScope = dispose;
        return render().node;
      });
      slot.childNode = built;
      host.appendChild(built);
    } else {
      teardown();
    }
  });

  host.addDisposer(() => {
    eff.dispose();
    teardown();
  });

  return container;
}

class EachEntry {
  node: UINode;
  disposeScope: DisposeFn;

  constructor(node: UINode, disposeScope: DisposeFn) {
    this.node = node;
    this.disposeScope = disposeScope;
  }
}

export function each<T>(
  items: () => T[],
  keyOf: (item: T) => string,
  render: (item: T) => ElementBuilder
): ElementBuilder {
  const container = div();
  const host = container.node;
  const entries = mapNew<string, EachEntry>();

  const eff = createEffect(() => {
    const list = items();
    const len = list.length;
    const seenKeys = setNew<string>();
    const nextNodes = listNew<UINode>();

    for (let i = 0; i < len; i = i + 1) {
      const item = list[i];
      const k = keyOf(item);
      setAdd(seenKeys, k);

      const existing = mapGet(entries, k);
      if (existing !== undefined) {
        listPush(nextNodes, existing.node);
      } else {
        let scopeDispose: DisposeFn = () => {};
        const created = createRoot<UINode>((dispose) => {
          scopeDispose = dispose;
          const b = render(item);
          b.node.key = k;
          return b.node;
        });
        mapSet(entries, k, new EachEntry(created, scopeDispose));
        listPush(nextNodes, created);
      }
    }

    // 清理已移除 key 对应的作用域与节点
    const allKeys = mapKeys(entries);
    const keyCount = allKeys.length;
    for (let i = 0; i < keyCount; i = i + 1) {
      const k = allKeys[i];
      if (!setHas(seenKeys, k)) {
        const old = mapGet(entries, k);
        if (old !== undefined) {
          const ds = old.disposeScope;
          ds();
          old.node.dispose();
        }
        mapDelete(entries, k);
      }
    }

    host.replaceChildren(nextNodes);
  });

  host.addDisposer(() => {
    eff.dispose();
    const vals = mapValues(entries);
    const n = vals.length;
    for (let i = 0; i < n; i = i + 1) {
      const ds = vals[i].disposeScope;
      ds();
      vals[i].node.dispose();
    }
  });

  return container;
}
