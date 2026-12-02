# S8.1 规格：NIR Schema 6、`Promise<T>`、`async` 函数与 `await`

> 阶段：Stage 8（`S8.1`）
> 依赖：`S8.0`（[Stage 8 实施计划](../../plans/stage-8.md)、[异步与并发语义 RFC](../../language/semantics/async-concurrency.md)）

## 1. 目标

将 NIR 演进至 Schema `6`，在 Tynel 全链路（前端适配、事实校验、能力检查、降低器、NIR 校验/迁移、Go Fork 后端、`runtime/tynelrt`）实现语言级 `Promise<T>`、`async` 函数/箭头函数/类方法、`await` 表达式，以及 `Promise.resolve` / `Promise.reject` / `Promise.all` / `Promise.race` / `Promise.allSettled`。

## 2. NIR Schema 6 协议变更

1. **`nir.SchemaVersion = 6`**，`compiler/nir/legacy.go` 保持 `v1`/`v2`/`v3`/`v4`/`v5` → `v6` 自动迁移。
2. **类型系统**：
   - `nir.TypeDef` 新增 `Kind: "promise"`，携带 `Elem: TypeID`（允许 `Elem = TypeVoid` 表示 `Promise<void>`）。
3. **函数与指令**：
   - `nir.Function` 新增 `Async bool`（`json:"async,omitempty"`）。当 `Async == true` 时，`Result` 必须为 `Kind == "promise"` 的类型 ID；函数体内部 `OpReturn` 的返回值类型必须匹配该 `Promise` 的 `Elem`（`Elem == TypeVoid` 时无返回值）。
   - `nir.Expr` 新增：
     - `OpAwait`（`"await"`）：`Value` 为 `Promise<T>`，表达式结果为 `T`（可在语句位置等待 `Promise<void>`）；
     - `OpPromiseResolve`（`"promise_resolve"`）：`ResultType` 为 `Promise<T>`，可选 `Value`（`T != void` 时必填）；
     - `OpPromiseReject`（`"promise_reject"`）：`ResultType` 为 `Promise<T>`，`Value` 为 `TypeError`；
     - `OpPromiseAll`（`"promise_all"`）：`Value` 为 `Promise<T>[]`，`ResultType` 为 `Promise<T[]>`；
     - `OpPromiseRace`（`"promise_race"`）：`Value` 为 `Promise<T>[]`，`ResultType` 为 `Promise<T>`；
     - `OpPromiseAllSettled`（`"promise_all_settled"`）：`Value` 为 `Promise<T>[]`，`ResultType` 为 `Promise<Settled<T>[]>`。
   - 顶层模块入口支持：若顶层存在 `await`（或模块顶层调用 `async` 入口函数并在程序退出前等待），`OpAwait` 可在顶层 `main` / `__init` 同步等待该 `Promise` 落定（未捕获 rejection 走 `ErrorThrow` → 退出码 `8`）。

## 3. 运行时表示（`runtime/tynelrt/promise.go`）

- 新增纯 Go 强类型、GC 可见 `Promise` 结构（`type Promise struct { done chan struct{}; val any; err *Error; once sync.Once }`）：
  - `PromiseNew() *Promise`、`PromiseResolve(p *Promise, val any)`、`PromiseReject(p *Promise, err *Error)`；
  - `PromiseGo(fn func() any) *Promise`：在受控 goroutine 中执行 `fn`，内部拦截 `throwSignal` 转为 `PromiseReject`，正常返回转为 `PromiseResolve`；非 `throwSignal` 的 Go panic 继续上抛；
  - `PromiseAwait(p *Promise) any`：等待 `<-p.done`；若 `p.err != nil` 则调用 `ErrorThrow(p.err)`，否则返回 `p.val`；
  - `PromiseResolved(val any) *Promise`、`PromiseRejected(err *Error) *Promise`；
  - `PromiseAll(items []*Promise) *Promise`、`PromiseRace(items []*Promise) *Promise`、`PromiseAllSettled(items []*Promise) *Promise`。
- 零 `unsafe.Pointer`、零 `reflect`、零 `src/runtime` 补丁，全部四目标 `CGO_ENABLED=0` 编译通过。

## 4. 前后端能力与校验边界

- **放行**：
  - `async function`、`async (...) => ...`、`async function (...) { ... }`、`class` 内 `async` 与 `static async` 方法；
  - `await` 表达式（含 `await` 放在 `try`/`catch`/`finally`、循环、条件分支与顶层 `await`）；
  - `Promise<T>` 作为参数、返回值、局部变量、对象字段、数组元素、联合类型成员与泛型类型实参；
  - `Promise.resolve`、`Promise.reject`、`Promise.all`、`Promise.race`、`Promise.allSettled`。
- **拒绝**：
  - `p.then(...)` / `p.catch(...)` / `p.finally(...)`（`cap.unsupported-syntax`）；
  - `new Promise(...)`（`cap.unsupported-syntax`）；
  - `for await...of` 与 `async function*`（`cap.unsupported-syntax`）；
  - `console.log(promise)`（`cap.bad-console-call`）；
  - `Promise.reject(nonError)`（`cap.bad-type`）。

## 5. 验收标准

1. `compiler/nir` 单元测试覆盖 Schema `6` 编解码、Verify 不变量与 v1–v5 → v6 迁移；
2. `runtime/tynelrt` 单元测试覆盖 `Promise` 单次落定、并发 `All`/`Race`/`AllSettled` 与异常传播；
3. 端到端源码测试覆盖：基础 `async`/`await`、多层嵌套 `async` 调用、`async` 箭头闭包、`class` `async` 方法、`throw` + `await` + `try`/`catch`/`finally` 异常传播、未捕获 rejection 退出码 `8`、`Promise.resolve`/`reject`/`all`/`race`/`allSettled`、`GOGC=1` 高并发压测与全部负向拒绝用例；
4. 全量测试、Go Fork 单测、`bridge/go/check`、`bridge/tsgo/check` 与四目标 `CGO_ENABLED=0` 编译全绿。
