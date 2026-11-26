// Tynel 标准库模块 @tynel/test 公共类型契约（原生测试断言原语）。

export declare function fail(message: string): void;
export declare function assert(condition: boolean, message: string): void;
export declare function assertTrue(actual: boolean): void;
export declare function assertFalse(actual: boolean): void;
export declare function assertEqualNumber(actual: number, expected: number): void;
export declare function assertNotEqualNumber(actual: number, expected: number): void;
export declare function assertApprox(actual: number, expected: number, tolerance: number): void;
export declare function assertEqualString(actual: string, expected: string): void;
export declare function assertNotEqualString(actual: string, expected: string): void;
export declare function assertEqualBool(actual: boolean, expected: boolean): void;
