export declare const SEP: string;
export declare const DELIMITER: string;

export interface ParsedPath {
  readonly root: string;
  readonly dir: string;
  readonly base: string;
  readonly ext: string;
  readonly name: string;
}

export declare function join(a: string, b: string): string;
export declare function joinAll(parts: string[]): string;
export declare function normalize(p: string): string;
export declare function isAbsolute(p: string): boolean;
export declare function dirname(p: string): string;
export declare function basename(p: string): string;
export declare function basenameWithoutExt(p: string, ext: string): string;
export declare function extname(p: string): string;
export declare function relative(from: string, to: string): string;
export declare function resolveFrom(base: string, target: string): string;
export declare function parse(p: string): ParsedPath;
export declare function format(parsed: ParsedPath): string;
