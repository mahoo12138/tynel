export interface Channel<T> {
  readonly _channelBrand: string;
  readonly _id: number;
  readonly _phantom: T[];
}

export interface ChannelRecv<T> {
  readonly closed: boolean;
  readonly ok: boolean;
  readonly value: T | undefined;
}

export interface SelectCase {
  readonly _caseBrand: string;
  readonly _id: number;
}

export declare function channelNew<T>(capacity: number): Channel<T>;
export declare function channelSend<T>(ch: Channel<T>, value: T): Promise<void>;
export declare function channelTrySend<T>(ch: Channel<T>, value: T): boolean;
export declare function channelRecv<T>(ch: Channel<T>): Promise<ChannelRecv<T>>;
export declare function channelTryRecv<T>(ch: Channel<T>): ChannelRecv<T>;
export declare function channelClose<T>(ch: Channel<T>): void;
export declare function channelIsClosed<T>(ch: Channel<T>): boolean;
export declare function channelLen<T>(ch: Channel<T>): number;
export declare function channelCap<T>(ch: Channel<T>): number;
export declare function selectRecv<T>(ch: Channel<T>, onRecv: (result: ChannelRecv<T>) => void): SelectCase;
export declare function selectSend<T>(ch: Channel<T>, value: T, onSent: () => void): SelectCase;
export declare function selectTimeout(ms: number, onTimeout: () => void): SelectCase;
export declare function selectWait(cases: SelectCase[]): Promise<number>;
export declare function selectTry(cases: SelectCase[]): number;
