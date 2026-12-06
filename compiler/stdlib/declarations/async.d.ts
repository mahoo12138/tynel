declare const _tynelTaskGroupBrand: unique symbol;
declare const _tynelTimerBrand: unique symbol;
declare const _tynelTickerBrand: unique symbol;

export interface CancellationSource {
  readonly _cancelSourceBrand: string;
  readonly _signal: Promise<void>;
}

export interface CancellationToken {
  readonly _cancelTokenBrand: string;
  readonly _signal: Promise<void>;
}

export interface Deferred<T> {
  readonly _promise: Promise<T>;
}

export interface Task<T> {
  readonly _promise: Promise<T>;
  readonly _signal: Promise<void>;
  readonly _taskBrand: string;
}

export interface TaskGroup {
  readonly [_tynelTaskGroupBrand]: "task-group";
}

export interface Timer {
  readonly [_tynelTimerBrand]: "timer";
}

export interface Ticker {
  readonly [_tynelTickerBrand]: "ticker";
}

export interface RuntimeStats {
  readonly activeTasks: number;
  readonly cpuCount: number;
  readonly gcCount: number;
  readonly heapAllocBytes: number;
  readonly heapObjects: number;
}

export declare function sleep(ms: number): Promise<void>;
export declare function sleepCancellable(ms: number, token: CancellationToken): Promise<void>;
export declare function yieldNow(): Promise<void>;
export declare function withTimeout<T>(promise: Promise<T>, ms: number): Promise<T>;
export declare function cancelSourceNew(): CancellationSource;
export declare function cancelSourceToken(src: CancellationSource): CancellationToken;
export declare function cancelSourceCancel(src: CancellationSource, reason: string): void;
export declare function cancelTokenIsCancelled(token: CancellationToken): boolean;
export declare function cancelTokenReason(token: CancellationToken): string | undefined;
export declare function cancelTokenThrowIfCancelled(token: CancellationToken): void;
export declare function deferredNew<T>(): Deferred<T>;
export declare function deferredPromise<T>(d: Deferred<T>): Promise<T>;
export declare function deferredResolve<T>(d: Deferred<T>, value: T): void;
export declare function deferredReject<T>(d: Deferred<T>, err: Error): void;
export declare function mapConcurrent<T, R>(items: T[], limit: number, fn: (item: T) => Promise<R>): Promise<R[]>;
export declare function taskSpawn<T>(fn: (token: CancellationToken) => Promise<T>): Task<T>;
export declare function taskSpawnWithToken<T>(parent: CancellationToken, fn: (token: CancellationToken) => Promise<T>): Task<T>;
export declare function taskAwait<T>(task: Task<T>): Promise<T>;
export declare function taskCancel<T>(task: Task<T>, reason: string): void;
export declare function taskIsDone<T>(task: Task<T>): boolean;
export declare function taskIsCancelled<T>(task: Task<T>): boolean;
export declare function taskGroupNew(limit: number): TaskGroup;
export declare function taskGroupWithToken(limit: number, parent: CancellationToken): TaskGroup;
export declare function taskGroupToken(group: TaskGroup): CancellationToken;
export declare function taskGroupCancel(group: TaskGroup, reason: string): void;
export declare function taskGroupSpawn(group: TaskGroup, fn: (token: CancellationToken) => Promise<void>): void;
export declare function taskGroupWait(group: TaskGroup): Promise<void>;
export declare function timerNew(ms: number): Timer;
export declare function timerWait(timer: Timer): Promise<boolean>;
export declare function timerReset(timer: Timer, ms: number): boolean;
export declare function timerStop(timer: Timer): boolean;
export declare function timerDestroy(timer: Timer): void;
export declare function tickerNew(intervalMs: number): Ticker;
export declare function tickerNext(ticker: Ticker): Promise<boolean>;
export declare function tickerStop(ticker: Ticker): void;
export declare function tickerDestroy(ticker: Ticker): void;
export declare function runtimeStats(): RuntimeStats;
export declare function runtimeGc(): void;
