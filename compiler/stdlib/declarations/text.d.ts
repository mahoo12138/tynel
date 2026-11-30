// Tynel 标准库模块 @tynel/text 公共类型契约（UTF-16 code unit 语义）。

declare const _tynelStringBuilderBrand: unique symbol;

export interface TextResult<T> {
  readonly ok: boolean;
  readonly value: T;
  readonly error: string;
}

export interface StringBuilder {
  readonly [_tynelStringBuilderBrand]: true;
}

export declare function slice(s: string, start: number, end: number): string;
export declare function sliceFrom(s: string, start: number): string;
export declare function substring(s: string, start: number, end: number): string;
export declare function substringFrom(s: string, start: number): string;

export declare function indexOf(s: string, search: string): number;
export declare function indexOfFrom(s: string, search: string, position: number): number;
export declare function lastIndexOf(s: string, search: string): number;
export declare function lastIndexOfFrom(s: string, search: string, position: number): number;
export declare function includes(s: string, search: string): boolean;
export declare function includesFrom(s: string, search: string, position: number): boolean;

export declare function startsWith(s: string, search: string): boolean;
export declare function startsWithAt(s: string, search: string, position: number): boolean;
export declare function endsWith(s: string, search: string): boolean;
export declare function endsWithAt(s: string, search: string, endPosition: number): boolean;

export declare function trim(s: string): string;
export declare function trimStart(s: string): string;
export declare function trimEnd(s: string): string;

export declare function charAt(s: string, index: number): string;
export declare function charCodeAt(s: string, index: number): number;
export declare function fromCharCode(code: number): string;
export declare function repeat(s: string, count: number): string;

export declare function formatNumber(value: number): string;
export declare function formatBool(value: boolean): string;
export declare function parseNumber(s: string): TextResult<number>;
export declare function parseIntRadix(s: string, radix: number): TextResult<number>;

export declare function split(s: string, sep: string): string[];
export declare function splitN(s: string, sep: string, limit: number): string[];
export declare function join(parts: string[], sep: string): string;
export declare function replace(s: string, search: string, replacement: string): string;
export declare function replaceAll(s: string, search: string, replacement: string): string;
export declare function toLowerCase(s: string): string;
export declare function toUpperCase(s: string): string;
export declare function padStart(s: string, targetLength: number, padString: string): string;
export declare function padEnd(s: string, targetLength: number, padString: string): string;

export declare function sbNew(): StringBuilder;
export declare function sbWithCapacity(capacity: number): StringBuilder;
export declare function sbAppend(sb: StringBuilder, text: string): void;
export declare function sbAppendChar(sb: StringBuilder, code: number): void;
export declare function sbLen(sb: StringBuilder): number;
export declare function sbClear(sb: StringBuilder): void;
export declare function sbToString(sb: StringBuilder): string;

export declare function utf8ByteLen(s: string): number;
export declare function utf8OffsetToUtf16(s: string, byteOffset: number): TextResult<number>;
export declare function utf16OffsetToUtf8(s: string, utf16Offset: number): TextResult<number>;
