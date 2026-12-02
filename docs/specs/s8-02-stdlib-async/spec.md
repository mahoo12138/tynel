# S8.2 规格：`@tynel/async` 结构化并发与异步定时/取消

> 阶段：Stage 8（`S8.2`）
> 依赖：`S8.1`（`eaebfbd`，NIR Schema 6、`Promise<T>`、`async` 函数与 `await`）

## 1. 目标

在 `tynel-stdlib/1` 下向后兼容增补第 13 个内置标准库模块 `@tynel/async`，提供不暴露 goroutine 或 Go channel 的受控异步调度、超时控制、协作式取消令牌、类型安全 `Deferred<T>` 与受限并发映射 `mapConcurrent<T, R>`，全部保持 100% Go GC 可见与四目标 `CGO_ENABLED=0` 交叉编译通过。

## 2. 公共 TypeScript API（`@tynel/async`）

- **类型导出**：
  - `CancellationSource`：持有内部不可变取消信号的取消源；
  - `CancellationToken`：只读取消令牌（不可由消费方反向触发取消）；
  - `Deferred<T>`：显式延迟落定容器（替代裸 `new Promise((res, rej) => ...)` 回调执行器）。
- **函数导出（13 项 Native ABI 绑定）**：
  1. `sleep(ms: number): Promise<void>`：异步非阻塞休眠指定毫秒数（负数、`NaN`、无穷大或越限以 `RangeError` 拒绝）；
  2. `sleepCancellable(ms: number, token: CancellationToken): Promise<void>`：支持取消令牌的异步休眠，取消时提前结束并以取消原因 `Error` 拒绝；
  3. `yieldNow(): Promise<void>`：主动让出调度时间片一次；
  4. `withTimeout<T>(promise: Promise<T>, ms: number): Promise<T>`：为目标 `Promise<T>` 附加超时上限；超时未落定时释放定时器并以 `Error("timeout")` 拒绝；
  5. `cancelSourceNew(): CancellationSource`：创建新的未取消源；
  6. `cancelSourceToken(src: CancellationSource): CancellationToken`：获取与 `src` 绑定的只读取消令牌；
  7. `cancelSourceCancel(src: CancellationSource, reason: string): void`：幂等触发取消（空原因默认 `"cancelled"`，构造 `Error` 名为 `"AbortError"`）；
  8. `cancelTokenIsCancelled(token: CancellationToken): boolean`：非阻塞查询是否已取消；
  9. `cancelTokenReason(token: CancellationToken): string | undefined`：若已取消返回取消原因文本，否则返回 `undefined`；
  10. `cancelTokenThrowIfCancelled(token: CancellationToken): void`：若已取消立即抛出取消 `Error`（`AbortError`）；
  11. `deferredNew<T>(): Deferred<T>`：创建新的 `pending` 状态 `Deferred<T>`；
  12. `deferredPromise<T>(d: Deferred<T>): Promise<T>`：获取 `Deferred<T>` 关联的 `Promise<T>`；
  13. `deferredResolve<T>(d: Deferred<T>, value: T): void`：幂等落定成功值；
  14. `deferredReject<T>(d: Deferred<T>, err: Error): void`：幂等以 `Error` 拒绝；
  15. `mapConcurrent<T, R>(items: T[], limit: number, fn: (item: T) => Promise<R>): Promise<R[]>`：以最大并发度 `limit`（必须为正整数，否则以 `RangeError` 拒绝）执行 `fn(item)`，保序返回 `R[]`；任一项失败时等待在途任务收尾并以首个失败错误拒绝。

## 3. 实现与内存布局策略

- **零新增 NIR 类型种类**：沿用 NIR Schema `6` 的 `TypeKindPromise`、`TypeKindError` 与 `TypeKindObject`：
  - `CancellationSource` 与 `CancellationToken` 在 NIR 侧表示为带单个 `_signal: Promise<void>` 字段的结构体（在 `.d.ts` 中通过独立品牌字段区分二者，避免互相混传），100% 由 Go GC 追踪回收，零全局句柄表泄漏；
  - `Deferred<T>` 在 NIR 侧表示为 `{ _promise: Promise<T> }`，复用底层 `*tynelrt.Promise`，零额外堆泄漏；
- **`compiler/natives` 模式扩展**：新增 `promise<T>`（允许 `T` 为 `void` 或任意值类型）与 `error` 两种类型模式，完全向后兼容既有 196 项绑定。

## 4. 验收标准

1. `runtime/async` 单元测试覆盖 `Sleep`、`SleepCancellable`、`YieldNow`、`WithTimeout`、取消令牌、`Deferred` 与 `MapConcurrent`（含并发度上限实测、异常传播与非法参数边界）；
2. `compiler/natives`、`compiler/stdlib` 与 `compiler/nir` 单元测试通过；
3. Go Fork 单测、`./bridge/go/check` 与 `./bridge/tsgo/check` 全绿；
4. `tests/source/stdlib_async_test.go` 端到端覆盖全部 15 项 API 及 `GOGC=1` 高并发压测；
5. 四目标 `CGO_ENABLED=0` 编译 `./runtime/...` 全部通过。
