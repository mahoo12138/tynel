// 纯 Tynel 零分配复用 Display List 二进制编码器（对接 @tynel/bytes + @tynel/gfx + @tynel/font）
import type { Bytes } from "@tynel/bytes";
import {
  bytesNew, bytesLen, bytesAppend, bytesReset, bytesEnsureCapacity,
  bytesWriteU16LE, bytesWriteU32LE, bytesWriteF32LE
} from "@tynel/bytes";
import {
  DL_MAGIC, DL_VERSION,
  OP_PUSH_CLIP, OP_POP_CLIP, OP_QUAD, OP_SHADOW, OP_GRADIENT,
  GRADIENT_LINEAR
} from "@tynel/gfx";
import { fontLayoutEmitGlyphs } from "@tynel/font";

export class SceneEncoder {
  buf: Bytes;
  cmdCount: number;

  constructor(initialCapacity: number) {
    const cap = initialCapacity > 64 ? initialCapacity : 1024;
    this.buf = bytesNew(0);
    bytesEnsureCapacity(this.buf, cap);
    this.cmdCount = 0;
  }

  _grow(extraBytes: number): number {
    const start = bytesLen(this.buf);
    bytesEnsureCapacity(this.buf, start + extraBytes);
    for (let i = 0; i < extraBytes; i = i + 1) {
      bytesAppend(this.buf, 0);
    }
    return start;
  }

  reset(clearColor: number): void {
    bytesReset(this.buf);
    this.cmdCount = 0;
    const off = this._grow(16);
    bytesWriteU32LE(this.buf, off + 0, DL_MAGIC);
    bytesWriteU16LE(this.buf, off + 4, DL_VERSION);
    bytesWriteU16LE(this.buf, off + 6, 0);
    bytesWriteU32LE(this.buf, off + 8, clearColor);
    bytesWriteU32LE(this.buf, off + 12, 0);
  }

  pushClip(x: number, y: number, w: number, h: number): void {
    const off = this._grow(20);
    bytesWriteU16LE(this.buf, off + 0, OP_PUSH_CLIP);
    bytesWriteU16LE(this.buf, off + 2, 0);
    bytesWriteF32LE(this.buf, off + 4, x);
    bytesWriteF32LE(this.buf, off + 8, y);
    bytesWriteF32LE(this.buf, off + 12, w);
    bytesWriteF32LE(this.buf, off + 16, h);
    this.cmdCount = this.cmdCount + 1;
  }

  popClip(): void {
    const off = this._grow(4);
    bytesWriteU16LE(this.buf, off + 0, OP_POP_CLIP);
    bytesWriteU16LE(this.buf, off + 2, 0);
    this.cmdCount = this.cmdCount + 1;
  }

  quad(
    x: number, y: number, w: number, h: number,
    bgColor: number, borderColor: number,
    tl: number, tr: number, br: number, bl: number,
    borderWidth: number, cornerStyle: number
  ): void {
    const off = this._grow(52);
    bytesWriteU16LE(this.buf, off + 0, OP_QUAD);
    bytesWriteU16LE(this.buf, off + 2, 0);
    bytesWriteF32LE(this.buf, off + 4, x);
    bytesWriteF32LE(this.buf, off + 8, y);
    bytesWriteF32LE(this.buf, off + 12, w);
    bytesWriteF32LE(this.buf, off + 16, h);
    bytesWriteU32LE(this.buf, off + 20, bgColor);
    bytesWriteU32LE(this.buf, off + 24, borderColor);
    bytesWriteF32LE(this.buf, off + 28, tl);
    bytesWriteF32LE(this.buf, off + 32, tr);
    bytesWriteF32LE(this.buf, off + 36, br);
    bytesWriteF32LE(this.buf, off + 40, bl);
    bytesWriteF32LE(this.buf, off + 44, borderWidth);
    bytesWriteU32LE(this.buf, off + 48, cornerStyle);
    this.cmdCount = this.cmdCount + 1;
  }

  shadow(
    x: number, y: number, w: number, h: number,
    color: number,
    tl: number, tr: number, br: number, bl: number,
    blurRadius: number, spread: number
  ): void {
    const off = this._grow(48);
    bytesWriteU16LE(this.buf, off + 0, OP_SHADOW);
    bytesWriteU16LE(this.buf, off + 2, 0);
    bytesWriteF32LE(this.buf, off + 4, x);
    bytesWriteF32LE(this.buf, off + 8, y);
    bytesWriteF32LE(this.buf, off + 12, w);
    bytesWriteF32LE(this.buf, off + 16, h);
    bytesWriteU32LE(this.buf, off + 20, color);
    bytesWriteF32LE(this.buf, off + 24, tl);
    bytesWriteF32LE(this.buf, off + 28, tr);
    bytesWriteF32LE(this.buf, off + 32, br);
    bytesWriteF32LE(this.buf, off + 36, bl);
    bytesWriteF32LE(this.buf, off + 40, blurRadius);
    bytesWriteF32LE(this.buf, off + 44, spread);
    this.cmdCount = this.cmdCount + 1;
  }

  gradient(
    x: number, y: number, w: number, h: number,
    startColor: number, endColor: number,
    tl: number, tr: number, br: number, bl: number,
    angleRad: number
  ): void {
    const off = this._grow(52);
    bytesWriteU16LE(this.buf, off + 0, OP_GRADIENT);
    bytesWriteU16LE(this.buf, off + 2, 0);
    bytesWriteF32LE(this.buf, off + 4, x);
    bytesWriteF32LE(this.buf, off + 8, y);
    bytesWriteF32LE(this.buf, off + 12, w);
    bytesWriteF32LE(this.buf, off + 16, h);
    bytesWriteU32LE(this.buf, off + 20, startColor);
    bytesWriteU32LE(this.buf, off + 24, endColor);
    bytesWriteF32LE(this.buf, off + 28, tl);
    bytesWriteF32LE(this.buf, off + 32, tr);
    bytesWriteF32LE(this.buf, off + 36, br);
    bytesWriteF32LE(this.buf, off + 40, bl);
    bytesWriteF32LE(this.buf, off + 44, angleRad);
    bytesWriteU32LE(this.buf, off + 48, GRADIENT_LINEAR);
    this.cmdCount = this.cmdCount + 1;
  }

  text(layoutHandle: number, originX: number, originY: number, colorRgba: number, scale: number): number {
    if (layoutHandle <= 0) {
      return 0;
    }
    const emitted = fontLayoutEmitGlyphs(layoutHandle, this.buf, originX, originY, colorRgba, scale);
    this.cmdCount = this.cmdCount + emitted;
    return emitted;
  }

  finish(): Bytes {
    if (bytesLen(this.buf) >= 16) {
      bytesWriteU32LE(this.buf, 12, this.cmdCount);
    }
    return this.buf;
  }
}
