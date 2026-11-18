declare const _tynelListBrand: unique symbol;

export interface List<T> {
  readonly [_tynelListBrand]: (value: T) => T;
}

export declare function listNew<T>(): List<T>;
export declare function listWithCapacity<T>(capacity: number): List<T>;
export declare function listFromArray<T>(items: T[]): List<T>;
export declare function listLen<T>(list: List<T>): number;
export declare function listCap<T>(list: List<T>): number;
export declare function listGet<T>(list: List<T>, index: number): T;
export declare function listSet<T>(list: List<T>, index: number, value: NoInfer<T>): void;
export declare function listPush<T>(list: List<T>, item: NoInfer<T>): number;
export declare function listPop<T>(list: List<T>): T;
export declare function listClear<T>(list: List<T>): void;
export declare function listToArray<T>(list: List<T>): T[];

export declare function arrayFilled<T>(count: number, value: T): T[];
export declare function arrayRange(start: number, end: number): number[];
export declare function arrayAppend<T>(items: T[], item: NoInfer<T>): T[];
export declare function arrayConcat<T>(left: T[], right: T[]): T[];
export declare function arraySlice<T>(items: T[], start: number, end: number): T[];
export declare function arraySliceFrom<T>(items: T[], start: number): T[];
