# S7.1 NIR Schema 5、内置 Error 与 try/catch/finally/throw 实施规格

> 状态：规格已起草（2026-12-01，待确认后动工）
> 依赖：`S7.0`（ADR 0007 与 Stage 7 实施计划已落地）
> 目标工作包：[Stage 7 实施计划](../../plans/stage-7.md) `S7.1`
> 语义依据：[错误模型与栈展开 RFC](../../language/semantics/errors.md)

## 1. 目标

1. **演进 NIR 至 Schema `5`**：
   - 将 `compiler/nir.SchemaVersion` 从 `4` 升级至 `5`，在 `compiler/nir/version.go` 与 `compiler/nir/legacy.go` 保留 `v1` → `v2` → `v3` → `v4` → `v5` 无损自动迁移路径。
   - 新增内置错误类型表示（`TypeError` 或等价受控内置类型 ID）以及显式异常控制流节点：`OpThrow`（`"throw"`）、`OpNewError`（`"newError"`）与 `OpTry`（`"try"`，承载 `body`、`catchName`、`catchBody`、`finallyBody`）。
2. **开放语言级 `Error` 与 `try`/`catch`/`finally`/`throw` 首切片**：
   - 支持 `new Error(msg?)` 构造内置 `Error` 值，开放只读属性 `err.name`、`err.message`、`err.stack`；
   - 支持 `throw err`（限定 `Error` 类型，非 `Error` 抛出报 `cap.throw-non-error`）；
   - 支持 `try`/`catch`/`finally` 全组合、嵌套、无绑定 `catch {}`、`return`/`break`/`continue` 穿越 `finally` 的严格 ECMA-262 暂存与覆盖语义；
   - 未捕获异常向 `stderr` 输出规范化错误诊断并以退出码 **`8`** 终止，与数据错误退出码 `6` 和测试断言退出码 `7` 严格隔离。
3. **守住零 `src/runtime` 补丁与零泄漏红线**：
   - 仅在受控 `runtime/errors`（或 `runtime/tynelerr`）与 Go Fork `toolchain/go/overlay/cmd/compile/internal/tynel` 中实现受控栈展开；
   - 使用私有未导出哨兵包装类型传递 Tynel 异常，确保 Go 运行时原生 `panic` 绝不被用户 `catch` 吞掉。

## 2. 非目标

- 不支持抛出非 `Error` 任意值（如 `throw "msg"`、`throw 42`），编译期报 `cap.throw-non-error`。
- 不改变既有 `tynel-stdlib/1` 12 个模块的 `*Result<T>` 返回签名，也不将数据错误退出 `6` 改为可捕获异常。
- 不在本包实现 `class MyError extends Error` 与 `instanceof`（归属 `S7.4`），也不在本包做 DWARF 完整行号回溯映射与跨闭包压测收口（归属 `S7.2`）。
- 不修改上游 Go `src/runtime`、`cmd/link` 或 `cmd/asm`。

## 3. NIR Schema 5 变更

文件：`compiler/nir/{nir.go,types.go,version.go,codec.go,verify.go}`

- `SchemaVersion = 5`；`CanRead` 接受 `1..5`；`Migrate` 补齐 `v4 → v5` 迁移。
- **内置 `Error` 类型**：在 `nir.TypeKind` 新增 `TypeError`（不可伪造为普通对象字面量，字段读取仅限 `name`/`message`/`stack` 三个 `string` 只读属性）。
- **新增表达式**：
  - `OpNewError = "newError"`：接收可选 `message`（`string` 表达式，缺省为空字符串），返回 `TypeError`。
- **新增语句**：
  - `OpThrow = "throw"`：要求 `value` 类型为 `TypeError`；不允许出现在 `prelude`。
  - `OpTry = "try"`：包含 `body []Stmt`（必填）、`hasCatch bool`、`catchName string`（可空）、`catchBody []Stmt`、`hasFinally bool`、`finallyBody []Stmt`；要求 `hasCatch || hasFinally` 至少为真。
- **Verify 不变量**：
  - `OpThrow` 视为终止语句；`OpTry` 的路径穷尽性按 `body` + `catchBody` / `finallyBody` 规则验证；
  - `catchName` 仅在 `catchBody` 作用域内有效，类型为 `TypeError`。

## 4. 前端、能力检查与降低

### 4.1 前端与能力检查（`bridge/tsgo/_adapter`、`compiler/frontend`、`compiler/capability`）
- 识别内置全局 `Error` 类型与 `new Error(...)` 构造表达式；拒绝无 `new` 的 `Error(...)` 或超过 1 个参数。
- 识别 `ThrowStatement` 与 `TryStatement`（含 `CatchClause`、`FinallyBlock`）：
  - `ThrowStatement` 校验操作数为 `KindError`，否则报 `cap.throw-non-error`；
  - `CatchClause` 若带绑定标识符，校验其无类型注解或注解为 `Error`（在 TS 严格模式下允许 `catch (e)` 默认映射为 Tynel `Error`，拒绝 `catch (e: any)`）；
  - 更新返回路径分析（`returns.go`）与循环跳转检查（支持循环内 `try/finally` 的 `break`/`continue` 与带标签跳转）。

### 4.2 降低（`compiler/lower`）
- 将 `new Error(msg)` 降低为 `OpNewError`（参数缺省时填 `""`）；
- 将 `err.name` / `err.message` / `err.stack` 降低为受控字段读取；
- 将 `throw expr` 降低为先求值 `expr` 再发射 `OpThrow`；
- 将 `try`/`catch`/`finally` 降低为 `OpTry`，确保 `try`/`catch` 内的 `return expr` 先求值 `expr` 到临时槽再触发 `finally` 收尾。

## 5. 运行时与 Go Fork 后端适配

- **新增运行时包**：`runtime/errors`（纯 Go，零 cgo，通过四目标交叉编译），定义：
  - `type Error struct { Name string; Message string; Stack string }`（所有字段对 Go GC 可见）；
  - 私有未导出异常信号包装类型与 `Throw(*Error)` / `Catch(recovered any) (*Error, bool)` / `HandleUncaught(recovered any)` 辅助函数；
  - 未捕获异常打印到 `stderr` 并调用 `os.Exit(8)`。
- **Go Fork 适配**：`toolchain/go/overlay/cmd/compile/internal/tynel/{nir.go,types.go,lower.go}`
  - 支持解码 schema `1..5`；
  - `OpTry` 通过局部闭合函数 + 受控 `defer`/`recover`（仅匹配 `runtime/errors.Catch`）实现栈展开与 `finally` 必执行，并通过显式控制流状态变量准确还原穿透 `finally` 的 `return`、`break`、`continue`（含带标签循环跳转）与 `finally` 覆盖语义；
  - 入口包装（`main`）顶层挂载 `HandleUncaught`，确保未捕获 Tynel 异常稳定退出码 `8`。

## 6. 验收标准

- **正向验收**：
  - `v1`–`v4` 历史 NIR 夹具无损升级至 `v5` 并通过 `Verify` 与回放；
  - 基本 `throw`/`catch`、无绑定 `catch {}`、深层递归跨帧展开、嵌套 `try/catch/finally`、`return`/`break`/`continue` 穿越 `finally`（含带标签循环）、`finally` 覆盖 `return` 与异常、未捕获异常 `stderr` 输出与退出码 `8`，与 Node.js 行为差分一致。
- **负向验收**：
  - `throw 1`、`throw "x"`、`throw null` 报 `cap.throw-non-error`；
  - `catch (e)` 绑定变量在 `catch` 块外访问被拒绝；
  - 数组越界触发的数据错误退出码 `6` 不被 `try/catch` 捕获；
  - 缺少返回路径的 `try/catch` 函数在编译期拒绝。
- **全量回归**：`./tools/toolchain/build-fork`、`./tools/test`、四目标 `CGO_ENABLED=0` 编译 `./runtime/...`、`./bridge/go/check`、`./bridge/tsgo/check` 全绿。
