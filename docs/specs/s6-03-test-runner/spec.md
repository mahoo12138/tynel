# S6.3 实施规格：原生测试运行器（`tynel test` 与 `@tynel/test`）

> 状态：已实现并验证（2026-11-26）
> 关联：[Stage 6 计划](../../plans/stage-6.md)、[ADR 0005](../../decisions/0005-developer-tooling-and-package-boundary.md)、[任务清单](./tasks.md)、[S6.3 验收记录](../../validation/s6-03-test-runner.md)、[CLI 参考](../../reference/cli.md)

## 1. 背景与目标

截至 S6.2 收口（`3f1e64c`），仓库自身的 Go 代码已有 `./tools/test`，但使用 Tynel 编写的用户程序与本地包尚无原生测试发现、断言库与隔离运行工具。

S6.3 在不引入 JavaScript 引擎、不破坏现有 8 个 `@tynel/*` 模块签名与退出码契约的前提下，交付完整的原生测试闭环：

1. 按 [ADR 0005](../../decisions/0005-developer-tooling-and-package-boundary.md) 第 2 条决议，保持 `tynel-stdlib/1` 主版本不变，增补第 9 个内置标准库模块 `@tynel/test`（10 个类型安全断言原语）及独立可单测的 `runtime/testrt` 包；断言失败使用专用进程退出码 `7`（与成功 `0`、编译器诊断 `1–5`、运行时数据错误 `6` 严格区分）；
2. 实现 `internal/testrunner`：支持递归发现 `*.test.ts`、基于 `frontend.Facts` 识别并校验导出的无参 `void` 测试函数（`export function test*(): void`）、按文件一次合成受验证的 NIR 分派入口（单测文件仅链接一次原生二进制）、基于内容身份缓存测试产物（`.work/test-cache/`），以及逐用例独立子进程执行、超时强杀与 `--fail-fast`；
3. 在 `cmd/tynel` 交付 `tynel test` 命令，支持 `--root`（及 `tynel.json` 自动根发现）、`--filter`、`--timeout`、`--fail-fast` 与 `--json` 结构化报告。

## 2. 内置断言模块 `@tynel/test` 与退出码契约

### 2.1 公共声明（`compiler/stdlib/declarations/test.d.ts`）

```ts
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
```

### 2.2 Native ABI 绑定与 `runtime/testrt`

新增 10 项 `EffectProcess` 原生绑定（`tynel-native-abi/1` 总绑定数由 101 增补至 111，既有 101 项签名零改动）：

| 导出函数 | Native ID | 支持函数 | 语义说明 |
| --- | --- | --- | --- |
| `fail` | `tynel.test.fail` | `tynelTestFail` | 无条件向标准错误输出断言失败原因并以退出码 `7` 终止当前测试子进程 |
| `assert` | `tynel.test.assert` | `tynelTestAssert` | `condition` 为 `false` 时输出 `message` 并退出 `7` |
| `assertTrue` | `tynel.test.assert_true` | `tynelTestAssertTrue` | `actual` 不为 `true` 时退出 `7` |
| `assertFalse` | `tynel.test.assert_false` | `tynelTestAssertFalse` | `actual` 不为 `false` 时退出 `7` |
| `assertEqualNumber` | `tynel.test.assert_equal_number` | `tynelTestAssertEqualNumber` | 按 IEEE 754 `===` 规则比较数值；不等或含 `NaN` 时打印规范化数值并退出 `7` |
| `assertNotEqualNumber` | `tynel.test.assert_not_equal_number` | `tynelTestAssertNotEqualNumber` | `actual == expected` 时退出 `7` |
| `assertApprox` | `tynel.test.assert_approx` | `tynelTestAssertApprox` | `tolerance < 0`、任一参数 `NaN` 或 `\|actual - expected\| > tolerance` 时退出 `7` |
| `assertEqualString` | `tynel.test.assert_equal_string` | `tynelTestAssertEqualString` | 按 UTF-16 码元序列（`tynelrt.StringEqual`）严格比较字符串；不等退出 `7` |
| `assertNotEqualString` | `tynel.test.assert_not_equal_string` | `tynelTestAssertNotEqualString` | 两字符串相等时退出 `7` |
| `assertEqualBool` | `tynel.test.assert_equal_bool` | `tynelTestAssertEqualBool` | 两布尔值不等时退出 `7` |

退出码分工：

- 子进程退出 `0`：当前测试用例通过；
- 子进程退出 `7`（`testrt.ExitAssertionFailed`）：断言失败（标准错误输出 `tynel: 断言失败：<详情>`）；
- 子进程退出 `6`（`tynelrt.ExitData`）：运行时数据错误（如数组越界、非法索引），被测试运行器捕获并标记为 `data-error`，不影响其他测试用例继续执行；
- `tynel test` 主进程：全部匹配用例通过退出 `0`；任一测试文件编译失败或任一用例失败/超时退出 `1`；参数错误、无测试文件或 `--filter` 空匹配退出 `2`；环境缺失或锁文件不匹配退出 `4`。

## 3. 测试发现、合成 NIR 分派、缓存与隔离执行

### 3.1 测试发现与签名校验

- 目标路径为目录（或省略路径时自动定位 `tynel.json` 根目录 / `--root` 目录）时，按字典序递归收集普通 `*.test.ts` 文件（跳过 `.git`、`.work`、`out`、`bin`、`dist`、`node_modules`）；显式传入文件时允许任意 `.ts` 文件（不含 `.d.ts`）；
- 每个测试文件通过项目解析器（支持 `tynel.json` 本地包与归档包依赖！）完成依赖图加载、TypeScript 类型检查、能力检查与模块符号检查；
- 从入口 `frontend.Facts` 提取所有命名导出中名字以 `test` 开头的声明：
  - 必须为无类型参数、无形参（`len(Parameters) == 0`）且返回类型为 `void` 的顶层具名函数，否则报源码错误 `test.bad-signature`；
  - 若文件未导出任何 `test*` 函数，报源码错误 `test.no-cases`。

### 3.2 单文件一次编译与 `.work/test-cache/` 缓存

- 同一测试文件的多个 `test*` 函数只合并降低并编译一次：在合并后的 `*nir.Module` 中将原模块入口重命名为 `__tynel_suite_init`，并注入受 `nir.Verify` 校验的合成测试分派入口 `main`（先调用 `__tynel_suite_init` 完成顶层初始化，再读取命令行首参数 `tynel.process.arg_at(0)` 精确分派至 `m0$<caseName>()`）；
- 以 NIR 字节摘要、依赖图哈希、`lockSha256` 与后端编译器/运行时摘要共同构成缓存键，将原生测试二进制缓存于 `<repoRoot>/.work/test-cache/<key>/suite`；源码、依赖与工具链未变化时跳过后端重复链接（记录 `cached: true`）。

### 3.3 子进程隔离与 CLI 参数

```text
tynel test [<file.ts|目录>...] [--root <目录>] [--filter <模式>] [--timeout <时长>] [--fail-fast] [--json]
```

- 每个匹配的用例以 `<suiteBinary> <caseName>` 在独立子进程和受控 `context.WithTimeout`（默认 `30s`）下运行，分别捕获 `stdout`、`stderr`、耗时与退出码；
- `--filter <模式>` 按子串匹配 `<相对路径>::<函数名>`、`<相对路径>` 或 `<函数名>`；过滤后无匹配用例的文件跳过原生编译；全局零匹配报 `test.no-match`（退出 `2`）；
- `--fail-fast` 在首个编译失败或用例失败后立即停止后续执行。

## 4. 验收标准

### 正向验收
1. `runtime/testrt`、`compiler/natives`（111 项绑定）、`compiler/stdlib`（9 个模块）及 Go Fork `cmd/compile/internal/tynel` 单元测试全绿，黄金快照同步更新并通过一致性校验；
2. 多文件与跨包原生测试（测试文件导入本地 `path`/`archive` 依赖与 `@tynel/test` 全部 10 个断言原语）通过 `tynel test` 执行，验证二次运行命中构建缓存（`cached: true`）、`--filter` 精准筛选与 `--json` 机器可读报告；
3. 故障隔离测试：同一测试文件或套件内，用例 A 断言失败（退出 `7`）、用例 B 触发数组越界数据错误（退出 `6`）、用例 C 正常通过时，三个用例互不干扰，汇总报告准确区分 `failed`、`data-error` 与 `passed` 并以退出码 `1` 收尾。

### 负向验收
1. 测试函数带参数或非 `void` 返回值报 `test.bad-signature`；测试文件无 `test*` 导出报 `test.no-cases`；测试文件存在 TS 类型错误或能力越界准确归类为 `compile-error`（退出 `1`）；
2. 死循环测试用例在 `--timeout 150ms` 下被可靠终止并标记为 `timeout`（退出 `1`），无残留子进程；
3. 无 `*.test.ts` 目录、`--filter` 空匹配、非法 `--timeout` 值按用法错误退出 `2`。
