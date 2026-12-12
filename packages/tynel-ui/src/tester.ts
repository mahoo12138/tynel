// 无头测试驱动器（UITester）：在 tynel test 中端到端驱动布局、交互、IME 与离屏像素断言（零 any、零 as）
import type { Bytes } from "@tynel/bytes";
import { bytesGet } from "@tynel/bytes";
import { listLen, listGet } from "@tynel/collections";
import {
  gfxCreateRenderer, gfxDestroyRenderer, gfxRenderOffscreen
} from "@tynel/gfx";
import type { UINode } from "./node.ts";
import { getAbsoluteX, getAbsoluteY } from "./node.ts";
import { computeLayout } from "./layout.ts";
import { SceneEncoder } from "./scene_encoder.ts";
import { EventDispatcher, paintTree } from "./runtime.ts";
import { updateViewportSize } from "./responsive.ts";
import { advanceAnimations } from "./animation.ts";

function findNodeByTagRec(node: UINode, tag: string): UINode | undefined {
  if (!node.style.visible) {
    return undefined;
  }
  if (node.tag === tag) {
    return node;
  }
  const n = listLen(node.children);
  for (let i = 0; i < n; i = i + 1) {
    const found = findNodeByTagRec(listGet(node.children, i), tag);
    if (found !== undefined) {
      return found;
    }
  }
  return undefined;
}

export class UITester {
  root: UINode;
  dispatcher: EventDispatcher;
  encoder: SceneEncoder;
  width: number;
  height: number;
  scale: number;
  clearColor: number;
  rendererId: number;

  constructor(root: UINode, width: number, height: number, clearColor: number) {
    this.root = root;
    this.dispatcher = new EventDispatcher(root);
    this.encoder = new SceneEncoder(8192);
    this.width = width;
    this.height = height;
    this.scale = 1.0;
    this.clearColor = clearColor;
    this.rendererId = 0;
    updateViewportSize(width, height);
    this.layout();
  }

  resize(width: number, height: number): void {
    this.width = width;
    this.height = height;
    updateViewportSize(width, height);
    this.root.style.width = width;
    this.root.style.height = height;
    this.root.markLayoutDirty();
    this.layout();
  }

  layout(): void {
    computeLayout(this.root, this.width, this.height);
  }

  advanceTime(deltaMs: number): boolean {
    const changed = advanceAnimations(deltaMs);
    this.layout();
    return changed;
  }

  findByTag(tag: string): UINode | undefined {
    return findNodeByTagRec(this.root, tag);
  }

  centerX(node: UINode): number {
    return getAbsoluteX(node) + node.layout.width * 0.5;
  }

  centerY(node: UINode): number {
    return getAbsoluteY(node) + node.layout.height * 0.5;
  }

  hover(tag: string): boolean {
    this.layout();
    const target = this.findByTag(tag);
    if (target === undefined) {
      return false;
    }
    this.dispatcher.dispatchMouseMove(this.centerX(target), this.centerY(target));
    this.layout();
    return true;
  }

  moveTo(x: number, y: number): void {
    this.dispatcher.dispatchMouseMove(x, y);
  }

  click(tag: string): boolean {
    this.layout();
    const target = this.findByTag(tag);
    if (target === undefined) {
      return false;
    }
    const cx = this.centerX(target);
    const cy = this.centerY(target);
    this.dispatcher.dispatchMouseMove(cx, cy);
    this.dispatcher.dispatchMouseDown(cx, cy, 0);
    this.dispatcher.dispatchMouseUp(cx, cy, 0);
    this.layout();
    return true;
  }

  clickAt(x: number, y: number): void {
    this.layout();
    this.dispatcher.dispatchMouseMove(x, y);
    this.dispatcher.dispatchMouseDown(x, y, 0);
    this.dispatcher.dispatchMouseUp(x, y, 0);
    this.layout();
  }

  pressKey(keyCode: number, modifiers: number): void {
    this.dispatcher.dispatchKeyDown(keyCode, modifiers);
    this.dispatcher.dispatchKeyUp(keyCode, modifiers);
    this.layout();
  }

  typeText(content: string): void {
    this.dispatcher.dispatchTextInput(content);
    this.layout();
  }

  imePreedit(marked: string, selStart: number, selEnd: number): void {
    this.dispatcher.dispatchImePreedit(marked, selStart, selEnd);
    this.layout();
  }

  imeCommit(committed: string): void {
    this.dispatcher.dispatchImeCommit(committed);
    this.layout();
  }

  scroll(tag: string, deltaY: number): boolean {
    this.layout();
    const target = this.findByTag(tag);
    if (target === undefined) {
      return false;
    }
    this.dispatcher.dispatchScroll(this.centerX(target), this.centerY(target), 0, deltaY);
    this.layout();
    return true;
  }

  focusedTag(): string {
    const f = this.dispatcher.focusedNode;
    return f !== undefined ? f.tag : "";
  }

  paint(): Bytes {
    this.layout();
    return paintTree(this.root, this.encoder, this.scale, this.clearColor);
  }

  renderOffscreen(): Bytes {
    if (this.rendererId === 0) {
      this.rendererId = gfxCreateRenderer();
    }
    const dl = this.paint();
    return gfxRenderOffscreen(this.rendererId, dl, this.width, this.height, this.scale);
  }

  pixelChannel(pixels: Bytes, x: number, y: number, channel: number): number {
    const off = (y * this.width + x) * 4;
    return bytesGet(pixels, off + channel);
  }

  dispose(): void {
    if (this.rendererId > 0) {
      gfxDestroyRenderer(this.rendererId);
      this.rendererId = 0;
    }
    this.root.dispose();
  }
}
