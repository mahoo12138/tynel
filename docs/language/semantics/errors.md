# Tynel 错误模型与栈展开 RFC

> 状态：RFC 草案（2026-12-01，对应 Stage 7 `S7.1`–`S7.2`）
> 关联：[ADR 0007](../../decisions/0007-defer-bootstrap-and-language-completeness-roadmap.md)、[Stage 7 实施计划](../../plans/stage-7.md)、[S7.1 实施规格](../../specs/s7-01-errors-and-unwinding/spec.md)、[语言语义索引](README.md)、[诊断协议](../../reference/diagnostics.md)

## 1. 背景与定位

Stage 0 至 Stage 6B 期间，Tynel 尚未提供语言级异常处理机制：所有预期可能失败的标准库调用（如 `@tynel/fs`、`@tynel/json`、`@tynel/text` 解析、`@tynel/process`）均通过扁平的 `*Result<T>` 结构体显式返回错误；而数组越界、非法容量等运行时契约违例则以数据错误退出状态 `6` 直接终止进程。

这一设计在工程工具链和同步 CLI 中足够简洁，但在编写复杂业务程序、类构造函数以及 Stage 8 的 `async`/`await` 与 `Promise` 拒绝传播时存在明显短板。本 RFC 定义 Tynel 的语言级错误模型（`try` / `catch` / `finally` / `throw` 与内置 `Error`），并明确它与既有 `*Result<T>` 和数据错误退出状态 `6` 之间的边界。

## 2. 源码范围（`S7.1` 首切片与 `S7.2` 扩展）

### `S7.1` 纳入范围

- 抛出语句：`throw expr;`
  - 首切片要求 `expr` 必须是内置 `Error` 类型（含 `new Error(message)` 构造出的值或从 `catch` 捕获并重新抛出的 `Error`）；
  - 禁止抛出任意原始值（如 `throw 1`、`throw "boom"`、`throw null`），编译期报 `cap.throw-non-error`。
- 捕获与收尾语句：
  - `try { ... } catch (err) { ... }`
  - `try { ... } catch { ... }`（无绑定省略写法）
  - `try { ... } finally { ... }`
  - `try { ... } catch (err) { ... } finally { ... }`
- 内置错误值 `Error`：
  - 构造：`new Error(message?: string)`（省略时 `message` 默认为空字符串 `""`）；
  - 只读字段：`err.name: string`（默认 `"Error"`）、`err.message: string`、`err.stack: string`（在构造点采集的源码映射调用栈）。
- `catch (err)` 绑定类型：在 Tynel 强类型且零 `any`/`unknown` 边界下，`catch (err)` 中的 `err` 静态类型为 `Error`（不需要 `unknown` 断言逃逸）。

### `S7.2` 扩展范围（本 RFC 预留契约）

- 跨模块、跨词法闭包回调与高阶函数（如 `listSort` 比较器）的异常栈展开；
- `err.stack` 通过 DWARF / 源码位置表还原为 `.ts` 文件路径与行列号；
- 配合 `S7.4` 落地 `class MyError extends Error` 及 `catch` 内 `err instanceof MyError` 缩窄。

## 3. 可观察行为与求值顺序

1. **正常路径**：执行 `try` 块；若未发生异常且存在 `finally` 块，则执行 `finally` 块后继续后续语句。
2. **异常路径**：`throw expr` 先按源码顺序求值 `expr`，随后立即中止当前语句块，沿调用栈逐帧向外展开：
   - 遇到包含 `catch` 的最近外层 `try` 时，先进入 `catch` 块（若声明了绑定变量 `err`，其作用域仅限该 `catch` 块内部）；
   - `catch` 块正常结束或再次抛出前，若该 `try` 带有 `finally` 块，必须执行 `finally` 块；
   - 若遇到仅有 `finally` 的 `try`，必须先执行 `finally` 块，再继续向外传播原异常。
3. **控制流穿透（`return` / `break` / `continue`）与 `finally` 交互**：
   - 在 `try` 或 `catch` 中执行 `return expr` 时，**先求值 `expr` 并暂存返回值**，再执行 `finally` 块；若 `finally` 正常结束，则以暂存值返回；
   - 在循环内的 `try` 或 `catch` 中执行 `break` / `continue`（含带标签跳转）时，先执行 `finally` 块再完成跳转；
   - **覆盖规则（遵循 ECMA-262）**：若 `finally` 块自身执行了 `return`、`throw`、`break` 或 `continue`，则覆盖原先挂起的返回值、跳转或异常。
4. **未捕获异常**：
   - 当异常一直展开到程序入口仍未被捕获时，运行时向 `stderr` 输出固定格式诊断（包含 `err.name`、`err.message` 与 `err.stack`），并以专用退出码 **`8`** 终止进程。

## 4. 四类错误边界（绝不混淆）

Tynel 严格区分以下四类运行时终止/失败路径：

| 类别 | 触发方式 | 能否被 `try/catch` 捕获 | 未处理退出码 |
| --- | --- | --- | --- |
| 显式结果值 `*Result<T>` | 现有 `tynel-stdlib/1` 同步模块（`fs`/`json`/`text`/`process` 等） | 不适用（正常返回值） | 由调用方决定 |
| 语言级异常 `Error` | 用户 `throw new Error(...)` 及未来标注会抛出的 API | **可以** | **`8`** |
| 数据错误 | 数组越界、非法容量、`exit` 非法退出码、联合 tag 越界 | **不可以**（保持 Stage 2–6B 既定契约） | **`6`** |
| 测试断言失败 | `@tynel/test` 断言失败 | **不可以**（`tynel test` 专用信号） | **`7`** |
| 内部故障 / Go panic | 编译器或运行时内部缺陷、栈溢出 | **不可以**（原样上抛为内部故障） | 非零内部故障码 |

## 5. 与现有特性的组合规则

- **返回路径分析**：
  - `try` 与 `catch` 均必然结束（`return` 或 `throw`），或 `finally` 必然结束，则整个 `try` 语句视为必然结束；
  - `try { return 1; } catch { ... }` 中若 `catch` 未结束且 `finally` 未结束，有值函数仍须在 `try` 语句后补齐返回路径。
- **作用域与闭包捕获**：
  - `catch (err)` 声明的 `err` 仅在 `catch` 块内可见，允许被 `catch` 块内定义的闭包捕获（按 `S6B.7` 堆单元规则装箱）。
- **模块顶层初始化（`__init$N`）**：
  - 模块顶层不支持裸 `try` 语句（延续 [兼容性矩阵](../compatibility.md) 顶层控制流限制），但模块顶层 `const` 初始化调用的函数内部可以使用 `try`/`catch`/`finally`；若初始化调用抛出未捕获异常，按退出码 `8` 终止，后续模块不再执行。

## 6. 正向、负向与运行时验收用例

- **正向用例**：基本 `throw`/`catch`、无绑定 `catch {}`、深层递归跨帧展开、嵌套 `try/catch/finally`、`return` 返回值暂存与 `finally` 副作用顺序、`finally` 覆盖 `return` 与异常、循环内 `try/finally` + `break`/`continue`、未捕获异常格式与退出码 `8`，全部与 Node.js 差分验证。
- **负向用例**：`throw 1` / `throw "err"`（`cap.throw-non-error`）、`catch` 变量泄露到外层作用域、数据错误（数组越界退出 `6`）尝试被 `try/catch` 捕获时仍直接按状态 `6` 终止、缺失返回路径拒绝。
- **运行时与 GC 用例**：`GOGC=1` 下高频抛接循环零泄漏、未捕获异常不泄漏 Go 内部符号名或包路径。

## 7. 非语言契约的实现说明

- **NIR 表示**：NIR schema `5` 通过显式 `OpThrow` 与 `OpTry`（含 `body`、`catchName`、`catchBody`、`finallyBody`）表达异常控制流，不将 Go `panic`/`defer`/`recover` 概念写入 NIR。
- **Go Fork 降低策略**：后端可使用私有未导出哨兵结构（如 `tynelThrowSignal`）配合受控 `defer`/`recover` 或显式状态机实现栈展开；只有匹配该私有哨兵的异常才会被 `catch` 拦截，任何 Go 运行时原生 `panic` 必须继续上抛。此降低机制属于后端实现细节，未来切换至非 Go 后端（Stage 10）或独立表驱动栈展开时，语言可观察行为保持完全一致。
