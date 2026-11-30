// Tynel 标准库模块 @tynel/io 公共类型契约（UTF-8 标准流读写与原始字节输入）。
import type { Bytes } from "@tynel/bytes";

export interface IoResult<T> {
  readonly ok: boolean;
  readonly value: T;
  readonly eof: boolean;
  readonly error: string;
}

export declare function writeStdout(text: string): void;
export declare function writeStdoutLine(text: string): void;
export declare function writeStderr(text: string): void;
export declare function writeStderrLine(text: string): void;
export declare function readStdinAll(): IoResult<string>;
export declare function readStdinLine(): IoResult<string>;
export declare function readStdinBytes(): IoResult<Bytes>;
