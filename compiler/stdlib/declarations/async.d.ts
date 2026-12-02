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
