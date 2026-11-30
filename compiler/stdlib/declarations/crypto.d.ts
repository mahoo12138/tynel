// Tynel 标准库模块 @tynel/crypto 公共类型契约（纯 Go SHA-256 摘要原语）。

import type { Bytes } from "@tynel/bytes";

export declare function sha256Hex(data: Bytes): string;
export declare function sha256StringHex(s: string): string;
export declare function sha256Bytes(data: Bytes): Bytes;
