declare const _tynelChannelBrand: unique symbol;
declare const _tynelSelectCaseBrand: unique symbol;
declare const _tynelMutexBrand: unique symbol;
declare const _tynelRWMutexBrand: unique symbol;
declare const _tynelWaitGroupBrand: unique symbol;
declare const _tynelOnceBrand: unique symbol;
declare const _tynelSemaphoreBrand: unique symbol;
declare const _tynelCondBrand: unique symbol;
declare const _tynelAtomicIntBrand: unique symbol;
declare const _tynelAtomicBoolBrand: unique symbol;

export interface Channel<T> {
  readonly [_tynelChannelBrand]: (value: T) => T;
}

export interface ChannelRecv<T> {
  readonly closed: boolean;
  readonly ok: boolean;
  readonly value: T | undefined;
}

export interface SelectCase {
  readonly [_tynelSelectCaseBrand]: "select-case";
}

export interface Mutex {
  readonly [_tynelMutexBrand]: "mutex";
}

export interface RWMutex {
  readonly [_tynelRWMutexBrand]: "rw-mutex";
}

export interface WaitGroup {
  readonly [_tynelWaitGroupBrand]: "wait-group";
}

export interface Once {
  readonly [_tynelOnceBrand]: "once";
}

export interface Semaphore {
  readonly [_tynelSemaphoreBrand]: "semaphore";
}

export interface Cond {
  readonly [_tynelCondBrand]: "cond";
}

export interface AtomicInt {
  readonly [_tynelAtomicIntBrand]: "atomic-int";
}

export interface AtomicBool {
  readonly [_tynelAtomicBoolBrand]: "atomic-bool";
}

export declare function channelNew<T>(capacity: number): Channel<T>;
export declare function channelSend<T>(ch: Channel<T>, value: T): Promise<void>;
export declare function channelTrySend<T>(ch: Channel<T>, value: T): boolean;
export declare function channelRecv<T>(ch: Channel<T>): Promise<ChannelRecv<T>>;
export declare function channelTryRecv<T>(ch: Channel<T>): ChannelRecv<T>;
export declare function channelClose<T>(ch: Channel<T>): void;
export declare function channelDestroy<T>(ch: Channel<T>): void;
export declare function channelIsClosed<T>(ch: Channel<T>): boolean;
export declare function channelLen<T>(ch: Channel<T>): number;
export declare function channelCap<T>(ch: Channel<T>): number;
export declare function selectRecv<T>(ch: Channel<T>, onRecv: (result: ChannelRecv<T>) => void): SelectCase;
export declare function selectSend<T>(ch: Channel<T>, value: T, onSent: () => void): SelectCase;
export declare function selectTimeout(ms: number, onTimeout: () => void): SelectCase;
export declare function selectWait(cases: SelectCase[]): Promise<number>;
export declare function selectTry(cases: SelectCase[]): number;
export declare function mutexNew(): Mutex;
export declare function mutexLock(m: Mutex): Promise<void>;
export declare function mutexTryLock(m: Mutex): boolean;
export declare function mutexUnlock(m: Mutex): void;
export declare function mutexDestroy(m: Mutex): void;
export declare function rwMutexNew(): RWMutex;
export declare function rwMutexRLock(rw: RWMutex): Promise<void>;
export declare function rwMutexTryRLock(rw: RWMutex): boolean;
export declare function rwMutexRUnlock(rw: RWMutex): void;
export declare function rwMutexLock(rw: RWMutex): Promise<void>;
export declare function rwMutexTryLock(rw: RWMutex): boolean;
export declare function rwMutexUnlock(rw: RWMutex): void;
export declare function rwMutexDestroy(rw: RWMutex): void;
export declare function waitGroupNew(): WaitGroup;
export declare function waitGroupAdd(wg: WaitGroup, delta: number): void;
export declare function waitGroupDone(wg: WaitGroup): void;
export declare function waitGroupWait(wg: WaitGroup): Promise<void>;
export declare function waitGroupDestroy(wg: WaitGroup): void;
export declare function onceNew(): Once;
export declare function onceDo(once: Once, fn: () => void): void;
export declare function onceIsDone(once: Once): boolean;
export declare function onceDestroy(once: Once): void;
export declare function semaphoreNew(permits: number): Semaphore;
export declare function semaphoreAcquire(sem: Semaphore, n: number): Promise<void>;
export declare function semaphoreTryAcquire(sem: Semaphore, n: number): boolean;
export declare function semaphoreRelease(sem: Semaphore, n: number): void;
export declare function semaphoreAvailable(sem: Semaphore): number;
export declare function semaphoreDestroy(sem: Semaphore): void;
export declare function condNew(m: Mutex): Cond;
export declare function condWait(c: Cond): Promise<void>;
export declare function condSignal(c: Cond): void;
export declare function condBroadcast(c: Cond): void;
export declare function condDestroy(c: Cond): void;
export declare function atomicIntNew(initial: number): AtomicInt;
export declare function atomicIntLoad(a: AtomicInt): number;
export declare function atomicIntStore(a: AtomicInt, value: number): void;
export declare function atomicIntAdd(a: AtomicInt, delta: number): number;
export declare function atomicIntSwap(a: AtomicInt, newVal: number): number;
export declare function atomicIntCompareAndSwap(a: AtomicInt, oldVal: number, newVal: number): boolean;
export declare function atomicIntDestroy(a: AtomicInt): void;
export declare function atomicBoolNew(initial: boolean): AtomicBool;
export declare function atomicBoolLoad(a: AtomicBool): boolean;
export declare function atomicBoolStore(a: AtomicBool, value: boolean): void;
export declare function atomicBoolSwap(a: AtomicBool, newVal: boolean): boolean;
export declare function atomicBoolCompareAndSwap(a: AtomicBool, oldVal: boolean, newVal: boolean): boolean;
export declare function atomicBoolDestroy(a: AtomicBool): void;
