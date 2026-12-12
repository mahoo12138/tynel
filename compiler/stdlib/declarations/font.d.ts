// @tynel/font — Tynel 原生文本排版、CoreText 字体回退、光标命中与字形图集契约（Tier 1: darwin/arm64 零 cgo）

import type { Bytes } from "@tynel/bytes";

export declare function fontLayoutText(text: string, fontName: string, fontSize: number, maxWidth: number, maxLines: number, ellipsis: boolean): number;
export declare function fontLayoutDestroy(handle: number): void;
export declare function fontLayoutBackend(handle: number): string;
export declare function fontLayoutWidth(handle: number): number;
export declare function fontLayoutHeight(handle: number): number;
export declare function fontLayoutLineCount(handle: number): number;
export declare function fontLayoutHitTest(handle: number, x: number, y: number): number;
export declare function fontLayoutCaretX(handle: number, utf16Offset: number): number;
export declare function fontLayoutCaretY(handle: number, utf16Offset: number): number;
export declare function fontLayoutCaretHeight(handle: number, utf16Offset: number): number;
export declare function fontLayoutSelectionCount(handle: number, startUtf16: number, endUtf16: number): number;
export declare function fontLayoutSelectionX(handle: number, startUtf16: number, endUtf16: number, index: number): number;
export declare function fontLayoutSelectionY(handle: number, startUtf16: number, endUtf16: number, index: number): number;
export declare function fontLayoutSelectionWidth(handle: number, startUtf16: number, endUtf16: number, index: number): number;
export declare function fontLayoutSelectionHeight(handle: number, startUtf16: number, endUtf16: number, index: number): number;
export declare function fontLayoutEmitGlyphs(handle: number, displayList: Bytes, originX: number, originY: number, colorRgba: number, scale: number): number;
export declare function fontAtlasR8Count(): number;
export declare function fontAtlasColorCount(): number;
export declare function fontAtlasRevision(): number;
