# S8.2 验收报告：`@tynel/async` 结构化并发与异步定时/取消

> 阶段：Stage 8（`S8.2`）
> 对应规格：[s8-02-stdlib-async/spec.md](../specs/s8-02-stdlib-async/spec.md)

## 1. 交付摘要

1. **纯 Go 受控异步运行时（`runtime/async`）**：
   - 在 `runtime/tynelrt/promise.go` 增补只读 `Done()` 与 `Peek()` 内部方法；
   - 新增 `runtime/async/async.go` 与 `async_test.go`，实现 `Sleep`、`SleepCancellable`、`YieldNow`、`WithTimeout`、`CancelSourceNew`、`CancelSourceCancel`、`CancelTokenIsCancelled`、`CancelTokenReason`、`CancelTokenThrowIfCancelled` 与 `MapConcurrentRaw`，零 `reflect`、零 `unsafe.Pointer`、零 Go `chan`/goroutine 公共语言面暴露。
2. **标准库与 Native ABI 契约（向后兼容增补）**：
   - `compiler/natives` 新增 `promise<T>` 与 `error` 模式，向后兼容增补 15 项 `tynel.async.*` 绑定（`tynel-native-abi/1` 总数由 `196` 增至 `211`），刷新 `compiler/natives/testdata/native-abi-v1.json`；
   - `compiler/stdlib` 新增第 13 个内置模块 `@tynel/async` 与 `declarations/async.d.ts`（导出 `CancellationSource`、`CancellationToken`、`Deferred<T>` 与 15 项函数），刷新 `compiler/stdlib/testdata/stdlib-v1.json`；
   - `compiler/{frontend,merge,nir,capability,lower,docgen}` 完整支持 `promise<T>`/`error` 原生模式与 `withTimeout<void>`。
3. **Go Fork 后端与支持层**：
   - `bridge/go/support/support.go` 与 `toolchain/go/overlay/cmd/compile/internal/tynel/{types.go,natives.go,promises.go,lower.go,tynel_test.go}` 完成 3 项直接绑定 + 12 项静态 Go IR 包装助手（总分派数 `211`），重编 Go Fork 并通过全部 9 项 Go Fork 单测与 `./bridge/go/check`。
4. **端到端与 `GOGC=1` 压测**：
   - `tests/source/stdlib_async_test.go` 覆盖全部 15 项 API（含超时、协作取消、幂等 `Deferred<T>`、受限并发保序 `mapConcurrent` 与异常传播）及 `GOGC=1 GOMAXPROCS=2` 高并发压测。

## 2. 验证结果

| 验证项 | 命令 | 结果 |
| --- | --- | --- |
| 编译期与运行时单元测试 | `go test -count=1 ./compiler/... ./runtime/...` | 全部通过 |
| Go Fork 单测与桥接检查 | `./tools/toolchain/build-fork --test-fork && ./bridge/go/check` | 9/9 单测与全部桥接检查通过 |
| 前端桥接与能力/源码测试 | `./bridge/tsgo/check` | 全部通过 |
| S8.2 端到端与 `GOGC=1` 压测 | `go test -v -count=1 ./tests/source -run TestS82` | 2/2 组全部通过 |
| 四目标 `CGO_ENABLED=0` 编译 | `darwin/arm64`、`darwin/amd64`、`linux/amd64`、`linux/arm64` 编译 `./runtime/...` | 4/4 目标全部通过 |
