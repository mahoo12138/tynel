// TextInput / TextArea 组件：精确 CoreText 光标（530ms 闪烁）、选区高亮、单行水平滚动防溢出、原生 IME 下划线与不失焦右键菜单（零 any、零 as）
import type { List } from "@tynel/collections";
import { listNew, listLen, listGet, listPush, listPop, listClear } from "@tynel/collections";
import { slice, sliceFrom, replaceAll } from "@tynel/text";
import { floor, round } from "@tynel/math";
import { monotonicMs } from "@tynel/time";
import {
  fontLayoutText, fontLayoutDestroy, fontLayoutCaretX, fontLayoutHitTest
} from "@tynel/font";
import {
  appClipboardReadText, appClipboardWriteText, appWindowSetImeRect
} from "@tynel/app";
import type { Signal } from "./signal.ts";
import { createNumberSignal, createStringSignal, createBoolSignal, createEffect } from "./signal.ts";
import type { UINode } from "./node.ts";
import { getAbsoluteX, getAbsoluteY } from "./node.ts";
import { ElementBuilder, div, text, rgba, show } from "./builder.ts";
import { getTheme } from "./theme.ts";

// macOS 虚拟键码与修饰键位掩码（与 runtime/platform/darwin 对齐）
export const KEY_A_MAC = 0;
export const KEY_K_MAC = 40;
export const KEY_Z_MAC = 6;
export const KEY_X_MAC = 7;
export const KEY_C_MAC = 8;
export const KEY_V_MAC = 9;
export const KEY_RETURN_MAC = 36;
export const KEY_SPACE_MAC = 49;
export const KEY_BACKSPACE_MAC = 51;
export const KEY_ESCAPE_MAC = 53;
export const KEY_DELETE_MAC = 117;
export const KEY_LEFT_MAC = 123;
export const KEY_RIGHT_MAC = 124;
export const KEY_DOWN_MAC = 125;
export const KEY_UP_MAC = 126;

export const MOD_SHIFT = 1;
export const MOD_CTRL = 2;
export const MOD_ALT = 4;
export const MOD_CMD = 8;

const MAX_UNDO_HISTORY = 100;
const INPUT_FONT_SIZE = 14;
const INPUT_PAD_X = 10;
const CARET_BLINK_INTERVAL_MS = 530;

function hasMod(modifiers: number, mask: number): boolean {
  return (modifiers & mask) !== 0;
}

function clampPos(pos: number, maxLen: number): number {
  if (pos < 0) {
    return 0;
  }
  if (pos > maxLen) {
    return maxLen;
  }
  return pos;
}

function sanitizeSingleLine(raw: string): string {
  const noCrLf = replaceAll(raw, "\r\n", " ");
  const noCr = replaceAll(noCrLf, "\r", " ");
  return replaceAll(noCr, "\n", " ");
}

// =====================================================================
// 光标 530ms 零重排闪烁驱动器（参考 macOS / Flutter / GPUI）
// =====================================================================

class CaretBlinkState {
  lastActivityMs: number;
  focusedCount: number;

  constructor() {
    this.lastActivityMs = monotonicMs();
    this.focusedCount = 0;
  }
}

const caretBlinkState = new CaretBlinkState();
const caretBlinkVisible = createBoolSignal(true);

export function resetCaretBlink(): void {
  caretBlinkState.lastActivityMs = monotonicMs();
  caretBlinkVisible.set(true);
}

export function tickCaretBlink(): boolean {
  if (caretBlinkState.focusedCount <= 0) {
    return false;
  }
  const elapsed = monotonicMs() - caretBlinkState.lastActivityMs;
  const phase = floor(elapsed / CARET_BLINK_INTERVAL_MS);
  const shouldShow = (phase % 2) === 0;
  if (caretBlinkVisible.peek() !== shouldShow) {
    caretBlinkVisible.set(shouldShow);
    return true;
  }
  return false;
}

export function isCaretBlinkVisible(): boolean {
  return caretBlinkVisible.peek();
}

// TextInput 测量句柄现缓存于 TextInputController 实例内，避免每次按键/拖拽重复创建与销毁 CoreText 排版对象

class HistorySnapshot {
  text: string;
  cursor: number;

  constructor(textVal: string, cursorPos: number) {
    this.text = textVal;
    this.cursor = cursorPos;
  }
}

export class TextInputController {
  value: Signal<string>;
  preedit: Signal<string>;
  preeditStart: Signal<number>;
  preeditEnd: Signal<number>;
  cursor: Signal<number>;
  anchor: Signal<number>;
  focused: Signal<boolean>;
  scrollOffsetX: Signal<number>;
  multiline: boolean;
  windowId: number;
  _viewportWidth: number;
  _undoStack: List<HistorySnapshot>;
  _redoStack: List<HistorySnapshot>;
  _hostNode: UINode | undefined;
  _measureText: string;
  _measureHandle: number;

  constructor(valueSignal: Signal<string>, multiline: boolean) {
    const rawInit = valueSignal.peek();
    const initial = multiline ? rawInit : sanitizeSingleLine(rawInit);
    if (initial !== rawInit) {
      valueSignal.set(initial);
    }
    this.value = valueSignal;
    this.preedit = createStringSignal("");
    this.preeditStart = createNumberSignal(0);
    this.preeditEnd = createNumberSignal(0);
    this.cursor = createNumberSignal(initial.length);
    this.anchor = createNumberSignal(initial.length);
    this.focused = createBoolSignal(false);
    this.scrollOffsetX = createNumberSignal(0);
    this.multiline = multiline;
    this.windowId = 0;
    this._viewportWidth = 240;
    this._undoStack = listNew<HistorySnapshot>();
    this._redoStack = listNew<HistorySnapshot>();
    this._hostNode = undefined;
    this._measureText = "";
    this._measureHandle = 0;
  }

  _ensureMeasureHandle(content: string): number {
    if (this._measureHandle > 0 && this._measureText === content) {
      return this._measureHandle;
    }
    if (this._measureHandle > 0) {
      fontLayoutDestroy(this._measureHandle);
      this._measureHandle = 0;
    }
    this._measureText = content;
    if (content.length === 0) {
      return 0;
    }
    this._measureHandle = fontLayoutText(content, "", INPUT_FONT_SIZE, 0, 1, false);
    return this._measureHandle;
  }

  measureCaretX(content: string, offset: number): number {
    if (content.length === 0 || offset <= 0) {
      return 0;
    }
    const safeOffset = clampPos(offset, content.length);
    const handle = this._ensureMeasureHandle(content);
    if (handle <= 0) {
      return safeOffset * INPUT_FONT_SIZE * 0.55;
    }
    const x = fontLayoutCaretX(handle, safeOffset);
    return x > 0 ? x : 0;
  }

  hitTestOffset(content: string, localX: number): number {
    if (content.length === 0 || localX <= 0) {
      return 0;
    }
    const handle = this._ensureMeasureHandle(content);
    if (handle <= 0) {
      return content.length;
    }
    const offset = fontLayoutHitTest(handle, localX, INPUT_FONT_SIZE * 0.5);
    return clampPos(offset, content.length);
  }

  _releaseMeasureCache(): void {
    if (this._measureHandle > 0) {
      fontLayoutDestroy(this._measureHandle);
      this._measureHandle = 0;
    }
    this._measureText = "";
  }

  attachWindow(windowId: number): void {
    this.windowId = windowId;
  }

  getSelectionStart(): number {
    const c = this.cursor.peek();
    const a = this.anchor.peek();
    return c < a ? c : a;
  }

  getSelectionEnd(): number {
    const c = this.cursor.peek();
    const a = this.anchor.peek();
    return c > a ? c : a;
  }

  hasSelection(): boolean {
    return this.cursor.peek() !== this.anchor.peek();
  }

  canUndo(): boolean {
    return listLen(this._undoStack) > 0;
  }

  canRedo(): boolean {
    return listLen(this._redoStack) > 0;
  }

  getSelectedText(): string {
    const s = this.getSelectionStart();
    const e = this.getSelectionEnd();
    if (s === e) {
      return "";
    }
    return slice(this.value.peek(), s, e);
  }

  // 参考 Flutter / MyGo / GPUI：组合态直接内联渲染原文，绝不注入方括号，通过独立下划线指示器标识 preedit 区间
  getDisplayText(): string {
    const base = this.value.get();
    const comp = this.preedit.get();
    if (comp.length === 0) {
      return base;
    }
    const pos = clampPos(this.cursor.get(), base.length);
    const before = slice(base, 0, pos);
    const after = sliceFrom(base, pos);
    return before + comp + after;
  }

  _getDisplayTextPeek(): string {
    const base = this.value.peek();
    const comp = this.preedit.peek();
    if (comp.length === 0) {
      return base;
    }
    const pos = clampPos(this.cursor.peek(), base.length);
    const before = slice(base, 0, pos);
    const after = sliceFrom(base, pos);
    return before + comp + after;
  }

  _pushUndo(): void {
    const snap = new HistorySnapshot(this.value.peek(), this.cursor.peek());
    listPush(this._undoStack, snap);
    if (listLen(this._undoStack) > MAX_UNDO_HISTORY) {
      const trimmed = listNew<HistorySnapshot>();
      const n = listLen(this._undoStack);
      for (let i = 1; i < n; i = i + 1) {
        listPush(trimmed, listGet(this._undoStack, i));
      }
      this._undoStack = trimmed;
    }
    listClear(this._redoStack);
  }

  _syncScrollAndIme(): void {
    resetCaretBlink();
    const display = this._getDisplayTextPeek();
    const baseLen = this.value.peek().length;
    const baseCursor = clampPos(this.cursor.peek(), baseLen);
    const comp = this.preedit.peek();
    const visualOffset = comp.length > 0 ? baseCursor + this.preeditEnd.peek() : baseCursor;
    const caretPx = this.measureCaretX(display, visualOffset);

    let scrollX = this.scrollOffsetX.peek();
    const viewW = this._viewportWidth > 20 ? this._viewportWidth : 200;
    const totalPx = this.measureCaretX(display, display.length);
    const maxScroll = totalPx > viewW - 6 ? totalPx - (viewW - 6) : 0;

    if (caretPx - scrollX > viewW - 6) {
      scrollX = caretPx - (viewW - 6);
    } else if (caretPx < scrollX) {
      scrollX = caretPx;
    }
    if (scrollX > maxScroll) {
      scrollX = maxScroll;
    }
    if (scrollX < 0) {
      scrollX = 0;
    }
    this.scrollOffsetX.set(round(scrollX));

    if (this.windowId <= 0 || this._hostNode === undefined) {
      return;
    }
    const n = this._hostNode;
    const ax = getAbsoluteX(n);
    const ay = getAbsoluteY(n);
    const imeAnchorPx = this.measureCaretX(display, baseCursor) - scrollX;
    const clampedAnchor = imeAnchorPx < 0 ? 0 : (imeAnchorPx > viewW ? viewW : imeAnchorPx);
    appWindowSetImeRect(this.windowId, ax + INPUT_PAD_X + clampedAnchor, ay + 6, 2, 22);
  }

  setSelection(anchorPos: number, cursorPos: number): void {
    const len = this.value.peek().length;
    this.anchor.set(clampPos(anchorPos, len));
    this.cursor.set(clampPos(cursorPos, len));
    this._syncScrollAndIme();
  }

  selectAll(): void {
    const len = this.value.peek().length;
    this.anchor.set(0);
    this.cursor.set(len);
    this._syncScrollAndIme();
  }

  insertText(input: string): void {
    if (input.length === 0) {
      return;
    }
    const clean = this.multiline ? input : sanitizeSingleLine(input);
    if (clean.length === 0) {
      return;
    }
    this._pushUndo();
    const cur = this.value.peek();
    const s = clampPos(this.getSelectionStart(), cur.length);
    const e = clampPos(this.getSelectionEnd(), cur.length);
    const next = slice(cur, 0, s) + clean + sliceFrom(cur, e);
    const nextPos = s + clean.length;
    this.preedit.set("");
    this.preeditStart.set(0);
    this.preeditEnd.set(0);
    this.value.set(next);
    this.cursor.set(nextPos);
    this.anchor.set(nextPos);
    this._syncScrollAndIme();
  }

  backspace(): void {
    const cur = this.value.peek();
    const s = clampPos(this.getSelectionStart(), cur.length);
    const e = clampPos(this.getSelectionEnd(), cur.length);
    if (s === e && s === 0) {
      return;
    }
    this._pushUndo();
    const delStart = s === e ? s - 1 : s;
    const next = slice(cur, 0, delStart) + sliceFrom(cur, e);
    this.value.set(next);
    this.cursor.set(delStart);
    this.anchor.set(delStart);
    this._syncScrollAndIme();
  }

  deleteForward(): void {
    const cur = this.value.peek();
    const s = clampPos(this.getSelectionStart(), cur.length);
    const e = clampPos(this.getSelectionEnd(), cur.length);
    if (s === e && e >= cur.length) {
      return;
    }
    this._pushUndo();
    const delEnd = s === e ? e + 1 : e;
    const next = slice(cur, 0, s) + sliceFrom(cur, delEnd);
    this.value.set(next);
    this.cursor.set(s);
    this.anchor.set(s);
    this._syncScrollAndIme();
  }

  moveLeft(extendSelection: boolean): void {
    const cur = this.value.peek();
    const c = clampPos(this.cursor.peek(), cur.length);
    if (!extendSelection && this.hasSelection()) {
      const s = this.getSelectionStart();
      this.cursor.set(s);
      this.anchor.set(s);
      this._syncScrollAndIme();
      return;
    }
    const next = c > 0 ? c - 1 : 0;
    this.cursor.set(next);
    if (!extendSelection) {
      this.anchor.set(next);
    }
    this._syncScrollAndIme();
  }

  moveRight(extendSelection: boolean): void {
    const cur = this.value.peek();
    const c = clampPos(this.cursor.peek(), cur.length);
    if (!extendSelection && this.hasSelection()) {
      const e = this.getSelectionEnd();
      this.cursor.set(e);
      this.anchor.set(e);
      this._syncScrollAndIme();
      return;
    }
    const next = c < cur.length ? c + 1 : cur.length;
    this.cursor.set(next);
    if (!extendSelection) {
      this.anchor.set(next);
    }
    this._syncScrollAndIme();
  }

  undo(): boolean {
    if (listLen(this._undoStack) === 0) {
      return false;
    }
    const currentSnap = new HistorySnapshot(this.value.peek(), this.cursor.peek());
    listPush(this._redoStack, currentSnap);
    const prev = listPop(this._undoStack);
    this.preedit.set("");
    this.preeditStart.set(0);
    this.preeditEnd.set(0);
    this.value.set(prev.text);
    const pos = clampPos(prev.cursor, prev.text.length);
    this.cursor.set(pos);
    this.anchor.set(pos);
    this._syncScrollAndIme();
    return true;
  }

  redo(): boolean {
    if (listLen(this._redoStack) === 0) {
      return false;
    }
    const currentSnap = new HistorySnapshot(this.value.peek(), this.cursor.peek());
    listPush(this._undoStack, currentSnap);
    const next = listPop(this._redoStack);
    this.preedit.set("");
    this.preeditStart.set(0);
    this.preeditEnd.set(0);
    this.value.set(next.text);
    const pos = clampPos(next.cursor, next.text.length);
    this.cursor.set(pos);
    this.anchor.set(pos);
    this._syncScrollAndIme();
    return true;
  }

  copy(): void {
    const sel = this.getSelectedText();
    if (sel.length > 0) {
      appClipboardWriteText(sel);
    }
  }

  cut(): void {
    const sel = this.getSelectedText();
    if (sel.length === 0) {
      return;
    }
    appClipboardWriteText(sel);
    this.backspace();
  }

  paste(): void {
    const clip = appClipboardReadText();
    if (clip.length > 0) {
      this.insertText(clip);
    }
  }

  setImePreedit(marked: string, selStart: number, selEnd: number): void {
    this.preedit.set(marked);
    this.preeditStart.set(clampPos(selStart, marked.length));
    this.preeditEnd.set(clampPos(selEnd, marked.length));
    this._syncScrollAndIme();
  }

  commitIme(committed: string): void {
    this.preedit.set("");
    this.preeditStart.set(0);
    this.preeditEnd.set(0);
    if (committed.length > 0) {
      this.insertText(committed);
    } else {
      this._syncScrollAndIme();
    }
  }

  handleKeyDown(keyCode: number, modifiers: number): boolean {
    // 组合态期间不直接修改已提交文本，交由系统 IME 维护 preedit
    if (this.preedit.peek().length > 0) {
      return true;
    }

    const cmdOrCtrl = hasMod(modifiers, MOD_CMD) || hasMod(modifiers, MOD_CTRL);
    const shift = hasMod(modifiers, MOD_SHIFT);

    if (cmdOrCtrl) {
      if (keyCode === KEY_A_MAC) {
        this.selectAll();
        return true;
      }
      if (keyCode === KEY_C_MAC) {
        this.copy();
        return true;
      }
      if (keyCode === KEY_X_MAC) {
        this.cut();
        return true;
      }
      if (keyCode === KEY_V_MAC) {
        this.paste();
        return true;
      }
      if (keyCode === KEY_Z_MAC) {
        if (shift) {
          this.redo();
        } else {
          this.undo();
        }
        return true;
      }
    }

    if (keyCode === KEY_BACKSPACE_MAC) {
      this.backspace();
      return true;
    }
    if (keyCode === KEY_DELETE_MAC) {
      this.deleteForward();
      return true;
    }
    if (keyCode === KEY_LEFT_MAC) {
      this.moveLeft(shift);
      return true;
    }
    if (keyCode === KEY_RIGHT_MAC) {
      this.moveRight(shift);
      return true;
    }
    if (keyCode === KEY_RETURN_MAC && this.multiline) {
      this.insertText("\n");
      return true;
    }
    return false;
  }
}

// =====================================================================
// 全局 TextInput 右键上下文菜单（preserveFocus 不抢焦：Cut/Copy/Paste/Select All/Undo/Redo）
// =====================================================================

class ContextMenuState {
  target: TextInputController | undefined;

  constructor() {
    this.target = undefined;
  }
}

const ctxMenuOpen = createBoolSignal(false);
const ctxMenuX = createNumberSignal(0);
const ctxMenuY = createNumberSignal(0);
const ctxMenuState = new ContextMenuState();

export function openTextInputContextMenu(ctrl: TextInputController, x: number, y: number): void {
  ctxMenuState.target = ctrl;
  ctxMenuX.set(x);
  ctxMenuY.set(y);
  ctxMenuOpen.set(true);
}

export function closeTextInputContextMenu(): void {
  ctxMenuOpen.set(false);
}

export function isTextInputContextMenuOpen(): boolean {
  return ctxMenuOpen.peek();
}

function menuRow(
  label: string,
  shortcut: string,
  enabled: boolean,
  onSelect: () => void,
  tagName: string
): ElementBuilder {
  const hovered = createBoolSignal(false);
  const bgIdle = rgba(0, 0, 0, 0);

  return div()
    .w(176)
    .h(28)
    .px(10)
    .rounded(6)
    .flexRow()
    .itemsCenter()
    .justifyBetween()
    .preserveFocus(true)
    .tag(tagName)
    .bindBg(() => (enabled && hovered.get() ? getTheme().accent : bgIdle))
    .onMouseEnter((_ev) => {
      hovered.set(true);
    })
    .onMouseLeave((_ev) => {
      hovered.set(false);
    })
    .onClick((ev) => {
      ev.stopPropagation();
      if (enabled) {
        onSelect();
      }
      closeTextInputContextMenu();
    })
    .child(
      text(label)
        .fontSize(13)
        .bindTextColor(() => {
          const th = getTheme();
          if (!enabled) {
            return th.textMuted;
          }
          return hovered.get() ? th.textOnAccent : th.textPrimary;
        })
    )
    .child(
      text(shortcut)
        .fontSize(11)
        .bindTextColor(() => {
          const th = getTheme();
          if (!enabled) {
            return th.textMuted;
          }
          return hovered.get() ? th.textOnAccent : th.textSecondary;
        })
    );
}

export function textInputContextMenuHost(): ElementBuilder {
  return show(
    () => ctxMenuOpen.get(),
    () => {
      const target = ctxMenuState.target;
      const hasSel = target !== undefined ? target.hasSelection() : false;
      const hasText = target !== undefined ? target.value.peek().length > 0 : false;
      const canUndo = target !== undefined ? target.canUndo() : false;
      const canRedo = target !== undefined ? target.canRedo() : false;
      const mx = ctxMenuX.peek();
      const my = ctxMenuY.peek();

      const menuCard = div()
        .absolute()
        .left(mx)
        .top(my)
        .w(188)
        .p(6)
        .gap(2)
        .flexCol()
        .rounded(10)
        .squircle()
        .bindBg(() => getTheme().bgCard)
        .border(1, getTheme().borderDefault)
        .bindBorderColor(() => getTheme().borderDefault)
        .shadow(getTheme().shadowOverlay, 0, 10, 24, 0)
        .bindShadowColor(() => getTheme().shadowOverlay)
        .preserveFocus(true)
        .tag("ti-ctx-menu")
        .onMouseDown((ev) => {
          ev.stopPropagation();
        })
        .onClick((ev) => {
          ev.stopPropagation();
        })
        .child(menuRow("Cut", "Cmd+X", hasSel, () => {
          if (target !== undefined) {
            target.cut();
          }
        }, "ti-ctx-cut"))
        .child(menuRow("Copy", "Cmd+C", hasSel, () => {
          if (target !== undefined) {
            target.copy();
          }
        }, "ti-ctx-copy"))
        .child(menuRow("Paste", "Cmd+V", true, () => {
          if (target !== undefined) {
            target.paste();
          }
        }, "ti-ctx-paste"))
        .child(menuRow("Select All", "Cmd+A", hasText, () => {
          if (target !== undefined) {
            target.selectAll();
          }
        }, "ti-ctx-select-all"))
        .child(div().w(176).h(1).bg(rgba(51, 65, 85, 255)))
        .child(menuRow("Undo", "Cmd+Z", canUndo, () => {
          if (target !== undefined) {
            target.undo();
          }
        }, "ti-ctx-undo"))
        .child(menuRow("Redo", "Shift+Cmd+Z", canRedo, () => {
          if (target !== undefined) {
            target.redo();
          }
        }, "ti-ctx-redo"));

      return div()
        .absolute()
        .left(0)
        .top(0)
        .right(0)
        .bottom(0)
        .tag("ti-ctx-backdrop")
        .onMouseDown((_ev) => {
          closeTextInputContextMenu();
        })
        .onKeyDown((ev) => {
          if (ev.keyCode === KEY_ESCAPE_MAC) {
            closeTextInputContextMenu();
            ev.stopPropagation();
          }
        })
        .child(menuCard);
    }
  )
    .absolute()
    .left(0)
    .top(0)
    .right(0)
    .bottom(0)
    .bindVisible(() => ctxMenuOpen.get());
}

// =====================================================================
// TextInput 视图构建器（含 530ms 闪烁光标、选区高亮、水平防溢出裁剪、IME 下划线与右键菜单）
// =====================================================================

export function createTextInput(
  valueSignal: Signal<string>,
  placeholder: string,
  width: number,
  tagName: string
): ElementBuilder {
  const ctrl = new TextInputController(valueSignal, false);
  return buildTextInputView(ctrl, placeholder, width, 36, tagName);
}

export function createTextInputWithController(
  ctrl: TextInputController,
  placeholder: string,
  width: number,
  height: number,
  tagName: string
): ElementBuilder {
  return buildTextInputView(ctrl, placeholder, width, height, tagName);
}

function buildTextInputView(
  ctrl: TextInputController,
  placeholder: string,
  width: number,
  height: number,
  tagName: string
): ElementBuilder {
  const selBg = rgba(59, 130, 246, 110);
  const preeditBg = rgba(59, 130, 246, 38);

  const innerWidth = width - INPUT_PAD_X * 2 > 20 ? width - INPUT_PAD_X * 2 : 20;
  ctrl._viewportWidth = innerWidth;

  const caretHeight = 18;
  const caretTop = round((height - caretHeight) / 2);
  let selectingDrag = false;

  // 1. 选区高亮层（位于裁剪视口内部，随 scrollOffsetX 同步平移）
  const selectionBar = div()
    .absolute()
    .top(caretTop)
    .h(caretHeight)
    .rounded(3)
    .bg(selBg)
    .tag(tagName + "-selection")
    .bindVisible(() => {
      const hasSel = ctrl.cursor.get() !== ctrl.anchor.get();
      const hasComp = ctrl.preedit.get().length > 0;
      return ctrl.focused.get() && hasSel && !hasComp;
    })
    .bindStyle((s) => {
      const base = ctrl.value.get();
      const c = clampPos(ctrl.cursor.get(), base.length);
      const a = clampPos(ctrl.anchor.get(), base.length);
      const start = c < a ? c : a;
      const end = c > a ? c : a;
      const sx = ctrl.measureCaretX(base, start);
      const ex = ctrl.measureCaretX(base, end);
      const w = ex - sx;
      s.left = round(sx);
      s.width = w > 2 ? round(w) : 0;
    });

  // 2. IME 组合态背景高亮与原生下划线
  const preeditHighlight = div()
    .absolute()
    .top(caretTop)
    .h(caretHeight)
    .rounded(2)
    .bg(preeditBg)
    .bindVisible(() => ctrl.preedit.get().length > 0)
    .bindStyle((s) => {
      const comp = ctrl.preedit.get();
      const display = ctrl.getDisplayText();
      const pos = clampPos(ctrl.cursor.get(), ctrl.value.get().length);
      const sx = ctrl.measureCaretX(display, pos);
      const ex = ctrl.measureCaretX(display, pos + comp.length);
      const w = ex - sx;
      s.left = round(sx);
      s.width = w > 2 ? round(w) : 0;
    });

  const preeditUnderline = div()
    .absolute()
    .top(caretTop + caretHeight)
    .h(2)
    .bindBg(() => getTheme().accent)
    .tag(tagName + "-preedit-underline")
    .bindVisible(() => ctrl.preedit.get().length > 0)
    .bindStyle((s) => {
      const comp = ctrl.preedit.get();
      const display = ctrl.getDisplayText();
      const pos = clampPos(ctrl.cursor.get(), ctrl.value.get().length);
      const sx = ctrl.measureCaretX(display, pos);
      const ex = ctrl.measureCaretX(display, pos + comp.length);
      const w = ex - sx;
      s.left = round(sx);
      s.width = w > 2 ? round(w) : 0;
    });

  // 3. 单行防折行文本层（绝对定位 + 不受容器宽度折行，由裁剪视口负责溢出裁剪与水平平移）
  const textEl = text("")
    .absolute()
    .left(0)
    .top(caretTop)
    .fontSize(INPUT_FONT_SIZE)
    .bindText(() => {
      const shown = ctrl.getDisplayText();
      return shown.length > 0 ? shown : placeholder;
    })
    .bindTextColor(() => {
      const shown = ctrl.getDisplayText();
      const th = getTheme();
      return shown.length > 0 ? th.textPrimary : th.textMuted;
    });
  if (!ctrl.multiline) {
    textEl.maxLines(1);
  }

  // 4. 530ms 零重排闪烁光标（bindBg 只标脏重绘，不触发重排）
  const caretBar = div()
    .absolute()
    .top(caretTop)
    .w(2)
    .h(caretHeight)
    .rounded(1)
    .bindBg(() => (caretBlinkVisible.get() ? getTheme().accent : 0))
    .tag(tagName + "-caret")
    .bindVisible(() => ctrl.focused.get())
    .bindStyle((s) => {
      const display = ctrl.getDisplayText();
      const baseLen = ctrl.value.get().length;
      const baseCursor = clampPos(ctrl.cursor.get(), baseLen);
      const comp = ctrl.preedit.get();
      const visualOffset = comp.length > 0 ? baseCursor + ctrl.preeditEnd.get() : baseCursor;
      const x = ctrl.measureCaretX(display, visualOffset);
      s.left = round(x);
    });

  // 5. 内部水平裁剪与平移视口（保证文本/选区/光标永不溢出输入框边框）
  const clipViewport = div()
    .w(innerWidth)
    .h(height)
    .overflowHidden()
    .child(selectionBar)
    .child(preeditHighlight)
    .child(textEl)
    .child(preeditUnderline)
    .child(caretBar);

  const clipNode = clipViewport.node;
  const scrollEff = createEffect(() => {
    const sx = ctrl.scrollOffsetX.get();
    if (clipNode.scrollX !== sx) {
      clipNode.scrollX = sx;
      clipNode.markPaintDirty();
    }
  });
  clipNode.addDisposer(() => {
    scrollEff.dispose();
  });

  const box = div()
    .w(width)
    .h(height)
    .px(INPUT_PAD_X)
    .flexRow()
    .itemsCenter()
    .overflowHidden()
    .rounded(7)
    .squircle()
    .bindBg(() => getTheme().bgInset)
    .border(1, getTheme().borderDefault)
    .focusable(true)
    .tag(tagName)
    .bindBorderColor(() => (ctrl.focused.get() ? getTheme().accent : getTheme().borderDefault))
    .onMouseDown((ev) => {
      if (ev.button === 2) {
        openTextInputContextMenu(ctrl, ev.x, ev.y);
        ev.stopPropagation();
        return;
      }
      closeTextInputContextMenu();
      const base = ctrl.value.peek();
      const contentX = ev.localX - INPUT_PAD_X + ctrl.scrollOffsetX.peek();
      const offset = ctrl.hitTestOffset(base, contentX);
      selectingDrag = true;
      ctrl.setSelection(offset, offset);
    })
    .onMouseMove((ev) => {
      if (!selectingDrag) {
        return;
      }
      const base = ctrl.value.peek();
      const contentX = ev.localX - INPUT_PAD_X + ctrl.scrollOffsetX.peek();
      const offset = ctrl.hitTestOffset(base, contentX);
      ctrl.setSelection(ctrl.anchor.peek(), offset);
    })
    .onMouseUp((_ev) => {
      selectingDrag = false;
    })
    .onFocus((_ev) => {
      if (!ctrl.focused.peek()) {
        caretBlinkState.focusedCount = caretBlinkState.focusedCount + 1;
      }
      ctrl.focused.set(true);
      ctrl._syncScrollAndIme();
    })
    .onBlur((_ev) => {
      if (ctrl.focused.peek() && caretBlinkState.focusedCount > 0) {
        caretBlinkState.focusedCount = caretBlinkState.focusedCount - 1;
      }
      selectingDrag = false;
      ctrl.focused.set(false);
      ctrl.preedit.set("");
      ctrl.preeditStart.set(0);
      ctrl.preeditEnd.set(0);
    })
    .onKeyDown((ev) => {
      if (ctrl.handleKeyDown(ev.keyCode, ev.modifiers)) {
        ev.stopPropagation();
      }
    })
    .onTextInput((ev) => {
      ctrl.insertText(ev.text);
      ev.stopPropagation();
    })
    .onImePreedit((ev) => {
      ctrl.setImePreedit(ev.text, ev.preeditStart, ev.preeditEnd);
      ev.stopPropagation();
    })
    .onImeCommit((ev) => {
      ctrl.commitIme(ev.text);
      ev.stopPropagation();
    })
    .child(clipViewport);

  box.node.addDisposer(() => {
    if (ctrl.focused.peek() && caretBlinkState.focusedCount > 0) {
      caretBlinkState.focusedCount = caretBlinkState.focusedCount - 1;
    }
    ctrl._releaseMeasureCache();
  });

  ctrl._hostNode = box.node;
  return box;
}
