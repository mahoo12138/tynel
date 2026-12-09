# 异步与结构化并发语义规范

> 状态：**已定义（Stage 24 冻结基线）**
> 生效版本：`tynel-lang/1.0` · NIR Schema `7` · Runtime ABI `v4`
> 关联：[并发内存模型规范](memory-model.md)、[组合语义规范](compositional-semantics.md)、[错误模型与栈展开 RFC](errors.md)、[ADR 0007](../../decisions/0007-defer-bootstrap-and-language-completeness-roadmap.md)

## 1. 设计原则

1. **TypeScript 语法优先**：用户使用标准的 `async` / `await` 与 `Promise<T>` 编写异步程序，不引入 Go 风格的 `go` 关键字或 `chan` 语法。
2. **与 Stage 7 错误模型统一**：`Promise<T>` 的失败原因严格限定为受控 `Error`（含内置与用户自定义子类）；`async` 函数体抛出的 `Error` 自动使返回的 `Promise<T>` 变为 rejected；`await` 一个 rejected `Promise<T>` 在当前 `async` 帧重新抛出该 `Error`，可直接被 `try` / `catch` / `finally` 捕获。
3. **单次落定与不可变结果**：每个 `Promise<T>` 只能从 `pending` 转移至 `fulfilled(T)` 或 `rejected(Error)` 一次，之后多次 `await` 同一 `Promise<T>` 始终返回相同结果或重新抛出相同 `Error`（引用身份不变）。
4. **Go 调度器作为内部实现而非语言契约**：当前后端借用 Go 运行时调度器与通道完成异步任务执行与等待，全部 `Promise<T>` 字段与结果值均对 Go GC 可见；不得假设特定线程亲和性或暴露 goroutine ID。

## 2. `Promise<T>` 类型与值模型

- `Promise<T>` 是受控参数化引用类型（类型参数 `T` 可以是任意 Tynel 可执行值类型或 `void`）。
- 两个 `Promise<T>` 值的 `===` / `!==` 比较对象引用身份，不比较内部状态。
- `console.log(p)` 拒绝直接打印 `Promise<T>`（沿用 `cap.bad-console-call`）。
- 禁止 `Promise<Promise<T>>` 在首版隐式自动扁平化绕过类型检查：由 TypeScript 类型系统保证 `async function f(): Promise<T>` 内部 `return` `T` 或 `Promise<T>` 的类型一致性。

## 3. `async` 函数与 `await` 表达式

### 3.1 `async` 声明形式
- 顶层 `async function f(...): Promise<T>`（含 `export` 与 `export default`、`generic` 泛型异步函数）；
- `async` 箭头函数 `async (...): Promise<T> => ...`（支持词法闭包捕获）与匿名 `async function (...): Promise<T> { ... }`；
- `class` 中的 `async` 实例方法与 `static async` 方法（支持继承重写与 `super.m()`）。

### 3.2 执行与错误传播语义
- 调用 `async` 函数立即返回一个 `Promise<T>` 句柄，并在受控后台任务中执行函数体。
- 函数体正常 `return val`（或 `Promise<void>` 正常结束）时，将返回的 `Promise<T>` 置为 `fulfilled(val)`。
- 函数体中任何未被内部 `try/catch` 捕获的 `throw err`（包括 `await` 传播出来的异常）都会被异步边界捕获，并将该 `Promise<T>` 置为 `rejected(err)`，不会导致 Go panic 崩溃。
- `await expr` 仅允许出现在 `async` 函数体内部（非 `async` 函数中由 TypeScript 诊断拒绝）：
  - 若 `expr` 类型为 `Promise<T>`，挂起当前异步任务直到其落定；若为 `fulfilled(v)` 则表达式求值为 `v`，若为 `rejected(err)` 则在当前帧执行 `ErrorThrow(err)`；
  - 若 `expr` 为非 `Promise` 具体值 `T`（合法 TS 写法），直接求值并返回 `expr`。

### 3.3 顶层异步入口与未捕获拒绝
- 若程序入口需要执行异步逻辑，支持在 `main` / 模块顶层通过受控 `runAsync` 或顶层 `await`（在 `S8.1` 先支持调用 `async` 函数后经 `Promise` 组合或在 `async function main(): Promise<void>` / 模块显式等待）；具体以 `S8.1` 规格为准。
- 当顶层等待的 `Promise` 最终为 `rejected(err)` 且未被捕获时，向 `stderr` 输出与 Stage 7 一致的 `Uncaught <Error>` 栈信息，触发退出钩子并以退出码 `8` 终止进程。

## 4. `Promise` 静态组合原语

`S8.1` 内置以下静态原语：
- `Promise.resolve<T>(value: T): Promise<T>`（及无参 `Promise.resolve(): Promise<void>`）
- `Promise.reject<T>(err: Error): Promise<T>`
- `Promise.all<T>(items: Promise<T>[]): Promise<T[]>`：等待全部落定，保持与输入数组一致的顺序；任一项 rejected 时立即以首个错误 reject。
- `Promise.race<T>(items: Promise<T>[]): Promise<T>`：以最先落定项的结果或错误落定（空数组保持阻塞或按能力边界明确说明）。
- `Promise.allSettled<T>(items: Promise<T>[]): Promise<PromiseSettledResult<T>[]>`：等待全部落定，返回 `{ status: "fulfilled", value: T } | { status: "rejected", reason: Error }` 判别联合数组。

## 5. 结构化并发（`@tynel/async`，`S8.2`）

- 提供 `sleep(ms: number): Promise<void>`、`yieldNow(): Promise<void>`、`withTimeout<T>(p: Promise<T>, ms: number): Promise<T>`（超时以 `Error("timeout")` reject）。
- 提供不变品牌 `CancellationSource` 与 `CancellationToken`：`cancelSourceNew()`、`cancelSourceToken(src)`、`cancelSourceCancel(src, reason?)`、`cancelTokenIsCancelled(tok)`、`cancelTokenThrowIfCancelled(tok)`，用于显式协作式取消，不向用户暴露 Go `context.Context`。
- 提供受限并发映射 `mapConcurrent<T, R>(items: T[], limit: number, fn: (item: T) => Promise<R>): Promise<R[]>`，保持输出顺序与输入一致。

## 6. 明确拒绝边界（Stage 8 首版）

- 拒绝 `Promise.prototype.then` / `.catch` / `.finally` 链式回调（鼓励使用 `async`/`await` + `try`/`catch`/`finally`）；
- 拒绝 `new Promise((resolve, reject) => ...)` 裸执行器回调（`S8.2` 通过 `@tynel/async` 的类型安全 `Deferred<T>` 提供等价能力）；
- 拒绝 `for await...of` 与 `async function*` 异步生成器；
- 拒绝 `Promise.reject(nonError)` 抛非 `Error` 标量/任意对象（与 Stage 7 错误模型一致）。
