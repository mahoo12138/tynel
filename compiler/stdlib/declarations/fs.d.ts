import type { Bytes } from "@tynel/bytes";

export interface FsStatus {
  readonly ok: boolean;
  readonly code: string;
  readonly error: string;
}

export interface FsStat {
  readonly isFile: boolean;
  readonly isDir: boolean;
  readonly size: number;
}

export interface FsResult<T> {
  readonly ok: boolean;
  readonly value: T;
  readonly code: string;
  readonly error: string;
}

export declare function readTextFile(path: string): FsResult<string>;
export declare function writeTextFile(path: string, content: string): FsStatus;
export declare function appendTextFile(path: string, content: string): FsStatus;
export declare function readBytesFile(path: string): FsResult<Bytes>;
export declare function writeBytesFile(path: string, data: Bytes): FsStatus;
export declare function exists(path: string): FsResult<boolean>;
export declare function stat(path: string): FsResult<FsStat>;
export declare function readDir(path: string): FsResult<string[]>;
export declare function mkdir(path: string): FsStatus;
export declare function mkdirAll(path: string): FsStatus;
export declare function remove(path: string): FsStatus;
export declare function removeAll(path: string): FsStatus;
export declare function rename(oldPath: string, newPath: string): FsStatus;
export declare function copyFile(src: string, dst: string): FsStatus;
export declare function realpath(path: string): FsResult<string>;
export declare function symlinkTarget(path: string): FsResult<string>;
export declare function makeTempDir(dir: string, prefix: string): FsResult<string>;
export declare function cwd(): FsResult<string>;
