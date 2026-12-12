// Tynel 标准库模块 @tynel/bytes 公共类型契约（GC 可见可变字节缓冲）。

declare const _tynelBytesBrand: unique symbol;

export interface BytesResult<T> {
  readonly ok: boolean;
  readonly value: T;
  readonly error: string;
}

export interface Bytes {
  readonly [_tynelBytesBrand]: true;
}

export declare function bytesNew(length: number): Bytes;
export declare function bytesFromUtf8(s: string): Bytes;
export declare function bytesToUtf8(b: Bytes): BytesResult<string>;
export declare function bytesFromHex(hex: string): BytesResult<Bytes>;
export declare function bytesToHex(b: Bytes): string;

export declare function bytesLen(b: Bytes): number;
export declare function bytesGet(b: Bytes, index: number): number;
export declare function bytesSet(b: Bytes, index: number, value: number): void;
export declare function bytesSlice(b: Bytes, start: number, end: number): Bytes;
export declare function bytesAppend(b: Bytes, value: number): number;
export declare function bytesConcat(a: Bytes, b: Bytes): Bytes;
export declare function bytesEqual(a: Bytes, b: Bytes): boolean;

export declare function bytesReadU32LE(b: Bytes, offset: number): number;
export declare function bytesWriteU32LE(b: Bytes, offset: number, value: number): void;
export declare function bytesReadU32BE(b: Bytes, offset: number): number;
export declare function bytesWriteU32BE(b: Bytes, offset: number, value: number): void;
export declare function bytesReadU16LE(b: Bytes, offset: number): number;
export declare function bytesWriteU16LE(b: Bytes, offset: number, value: number): void;
export declare function bytesReadF32LE(b: Bytes, offset: number): number;
export declare function bytesWriteF32LE(b: Bytes, offset: number, value: number): void;
export declare function bytesEnsureCapacity(b: Bytes, capacity: number): void;
export declare function bytesReset(b: Bytes): void;
