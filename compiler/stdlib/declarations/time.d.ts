export declare const MILLISECOND: number;
export declare const SECOND: number;
export declare const MINUTE: number;
export declare const HOUR: number;
export declare const DAY: number;

export interface UtcDateTime {
  readonly year: number;
  readonly month: number;
  readonly day: number;
  readonly hour: number;
  readonly minute: number;
  readonly second: number;
  readonly millisecond: number;
  readonly weekday: number;
}

export interface TimeResult<T> {
  readonly ok: boolean;
  readonly value: T;
  readonly error: string;
}

export declare function nowUnixMs(): number;
export declare function nowUnixSec(): number;
export declare function monotonicMs(): number;
export declare function monotonicNs(): number;
export declare function sleepMs(ms: number): void;
export declare function toUtcDateTime(unixMs: number): TimeResult<UtcDateTime>;
export declare function fromUtcDateTime(dt: UtcDateTime): TimeResult<number>;
export declare function formatUtcIso(unixMs: number): TimeResult<string>;
export declare function parseUtcIso(text: string): TimeResult<number>;
