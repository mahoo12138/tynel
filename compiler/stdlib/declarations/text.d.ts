// Tynel 标准库模块 @tynel/text 公共类型契约（UTF-16 code unit 语义）。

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
