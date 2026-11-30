// Tynel 标准库模块 @tynel/process 公共类型契约（参数、环境变量、工作目录、退出与受控子进程）。

export interface ProcessResult<T> {
  readonly ok: boolean;
  readonly value: T;
  readonly error: string;
}

export interface ExecOptions {
  readonly program: string;
  readonly args: string[];
  readonly cwd: string;
  readonly env: string[];
  readonly clearEnv: boolean;
  readonly stdin: string;
  readonly timeoutMs: number;
}

export interface ExecResult {
  readonly ok: boolean;
  readonly exitCode: number;
  readonly stdout: string;
  readonly stderr: string;
  readonly timedOut: boolean;
  readonly errorMessage: string;
}

export declare function argCount(): number;
export declare function argAt(index: number): string;
export declare function args(): string[];
export declare function getEnv(name: string): string | undefined;
export declare function envKeys(): string[];
export declare function cwd(): ProcessResult<string>;
export declare function exec(options: ExecOptions): ExecResult;
export declare function exit(code: number): void;
