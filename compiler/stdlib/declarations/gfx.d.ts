// @tynel/gfx — Tynel 原生 GPU 批处理渲染与 Display List 契约（Tier 1: darwin/arm64 零 cgo Metal + CPU 参考光栅器）

import type { Bytes } from "@tynel/bytes";

export declare const DL_MAGIC: number;
export declare const DL_VERSION: number;
export declare const DL_HEADER_SIZE: number;
export declare const OP_PUSH_CLIP: number;
export declare const OP_POP_CLIP: number;
export declare const OP_QUAD: number;
export declare const OP_SHADOW: number;
export declare const OP_GRADIENT: number;
export declare const OP_GLYPH_RUN: number;
export declare const OP_IMAGE: number;
export declare const CORNER_CIRCULAR: number;
export declare const CORNER_SQUIRCLE: number;
export declare const GRADIENT_LINEAR: number;

export declare function gfxCreateRenderer(): number;
export declare function gfxDestroyRenderer(rendererId: number): void;
export declare function gfxRendererBackend(rendererId: number): string;
export declare function gfxPresentLayer(rendererId: number, layerPtr: number, displayList: Bytes, physWidth: number, physHeight: number, scale: number, syncTransaction: boolean): boolean;
export declare function gfxRenderOffscreen(rendererId: number, displayList: Bytes, physWidth: number, physHeight: number, scale: number): Bytes;
export declare function gfxLastDrawCallCount(rendererId: number): number;
export declare function gfxLastInstanceCount(rendererId: number): number;
export declare function gfxLastFrameTimeUs(rendererId: number): number;
export declare function gfxPackRgba(r: number, g: number, b: number, a: number): number;
