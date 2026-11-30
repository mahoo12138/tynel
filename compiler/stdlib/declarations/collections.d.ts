declare const _tynelListBrand: unique symbol;
declare const _tynelMapBrand: unique symbol;
declare const _tynelSetBrand: unique symbol;

export interface List<T> {
  readonly [_tynelListBrand]: (value: T) => T;
}

export interface Map<K extends string | number | boolean, V> {
  readonly [_tynelMapBrand]: (key: K, value: V) => [K, V];
}

export interface Set<T extends string | number | boolean> {
  readonly [_tynelSetBrand]: (value: T) => T;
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
export declare function listReverse<T>(list: List<T>): void;
export declare function listSlice<T>(list: List<T>, start: number, end: number): List<T>;
export declare function listExtend<T>(list: List<T>, items: NoInfer<T>[]): number;
export declare function listSort<T>(list: List<T>, compare: (a: NoInfer<T>, b: NoInfer<T>) => number): void;

export declare function mapNew<K extends string | number | boolean, V>(): Map<K, V>;
export declare function mapSet<K extends string | number | boolean, V>(map: Map<K, V>, key: NoInfer<K>, value: NoInfer<V>): void;
export declare function mapGet<K extends string | number | boolean, V>(map: Map<K, V>, key: NoInfer<K>): V | undefined;
export declare function mapHas<K extends string | number | boolean, V>(map: Map<K, V>, key: NoInfer<K>): boolean;
export declare function mapDelete<K extends string | number | boolean, V>(map: Map<K, V>, key: NoInfer<K>): boolean;
export declare function mapSize<K extends string | number | boolean, V>(map: Map<K, V>): number;
export declare function mapClear<K extends string | number | boolean, V>(map: Map<K, V>): void;
export declare function mapKeys<K extends string | number | boolean, V>(map: Map<K, V>): K[];
export declare function mapValues<K extends string | number | boolean, V>(map: Map<K, V>): V[];

export declare function setNew<T extends string | number | boolean>(): Set<T>;
export declare function setAdd<T extends string | number | boolean>(set: Set<T>, value: NoInfer<T>): boolean;
export declare function setHas<T extends string | number | boolean>(set: Set<T>, value: NoInfer<T>): boolean;
export declare function setDelete<T extends string | number | boolean>(set: Set<T>, value: NoInfer<T>): boolean;
export declare function setSize<T extends string | number | boolean>(set: Set<T>): number;
export declare function setClear<T extends string | number | boolean>(set: Set<T>): void;
export declare function setValues<T extends string | number | boolean>(set: Set<T>): T[];

export declare function arrayFilled<T>(count: number, value: T): T[];
export declare function arrayRange(start: number, end: number): number[];
export declare function arrayAppend<T>(items: T[], item: NoInfer<T>): T[];
export declare function arrayConcat<T>(left: T[], right: T[]): T[];
export declare function arraySlice<T>(items: T[], start: number, end: number): T[];
export declare function arraySliceFrom<T>(items: T[], start: number): T[];
export declare function arraySort<T>(items: T[], compare: (a: NoInfer<T>, b: NoInfer<T>) => number): T[];
