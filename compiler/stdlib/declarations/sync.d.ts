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

export declare function channelNew<T>(capacity: number): Channel<T>;
export declare function channelSend<T>(ch: Channel<T>, value: T): Promise<void>;
export declare function channelTrySend<T>(ch: Channel<T>, value: T): boolean;
export declare function channelRecv<T>(ch: Channel<T>): Promise<ChannelRecv<T>>;
export declare function channelTryRecv<T>(ch: Channel<T>): ChannelRecv<T>;
export declare function channelClose<T>(ch: Channel<T>): void;
export declare function channelIsClosed<T>(ch: Channel<T>): boolean;
export declare function channelLen<T>(ch: Channel<T>): number;
export declare function channelCap<T>(ch: Channel<T>): number;
