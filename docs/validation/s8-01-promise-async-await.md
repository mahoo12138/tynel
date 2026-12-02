# S8.1 验收报告：NIR Schema 6、`Promise<T>`、`async` 函数与 `await`

> 阶段：Stage 8（`S8.1`）
> 对应规格：[s8-01-promise-async-await/spec.md](../specs/s8-01-promise-async-await/spec.md)

## 1. 交付摘要

1. **NIR Schema `6` 与运行时原语**：
   - `runtime/tynelrt/promise.go` 新增纯 Go 强类型、GC 可见的 `Promise` 原语（`PromiseNew`、`PromiseResolve`、`PromiseReject`、`PromiseResolved`、`PromiseRejected`、`PromiseGo`、`PromiseAwait`、`PromiseAllRaw`、`PromiseRaceRaw`、`PromiseAllSettledRaw`、`PromiseSettledItem`），零 `reflect`、零 `unsafe.Pointer`、零上游 `src/runtime` 补丁。
   - `compiler/nir` 升级至 `SchemaVersion = 6`，新增 `TypeKindPromise`、`Function.Async` 与 `OpAwait` / `OpPromiseResolve` / `OpPromiseReject` / `OpPromiseAll` / `OpPromiseRace` / `OpPromiseAllSettled`，保留 `v1`–`v5` → `v6` 自动迁移与完整 `Verify` 不变量检查。
2. **Go Fork 后端与支持层**：
   - `bridge/go/support/support.go` 与 `toolchain/go/overlay/cmd/compile/internal/tynel/{goir_adapter.go,nir.go,types.go,errors.go,lower.go,promises.go}` 完成 `Promise`、`Function.Async`（`tynelPromiseGo` 包装与异常捕获）、`OpAwait` 以及 `Promise.resolve` / `reject` / `all` / `race` / `allSettled` 的 Go IR 直接降低，同步刷新 `manifest.json` 与 `tools/toolchain/go.lock.json` 并重编 Go Fork。
3. **前端、能力检查与降低器**：
   - `compiler/frontend` 与 `bridge/tsgo/_adapter` 新增 `KindPromise`、`Declaration.Async`、`AwaitExpression` 与 `Promise.*` 事实提取。
   - `compiler/capability` 与 `compiler/lower` 支持 `async` 函数/箭头闭包/类方法（含 `static async`）、`await`（含模块顶层 `await` 与非 `Promise` 透传）、`try`/`catch`/`finally` 异步异常传播与 `Error` 子类识别，并按退出码 `3` 明确拒绝 `new Promise(...)`、`.then`/`.catch`/`.finally`、`for await...of`、`function*`/`async function*`、`Promise.reject(nonError)` 与 `console.log(promise)`。
   - `tests/bootstrap/nir_checker/main.ts` 同步升级支持 NIR Schema `6` 与 `promise` 类型校验。

## 2. 验证结果

| 验证项 | 命令 | 结果 |
| --- | --- | --- |
| 编译期与运行时单元测试 | `go test -count=1 ./compiler/... ./runtime/...` | 全部通过 |
| Go Fork 单测与桥接检查 | `./tools/toolchain/build-fork --test-fork && ./bridge/go/check` | 9/9 单测与全部桥接检查通过 |
| 前端桥接与能力/源码测试 | `./bridge/tsgo/check` | 全部通过 |
| S8.1 端到端与 `GOGC=1` 压测 | `go test -v -count=1 ./tests/source -run TestS81` | 5/5 组（含 8 项负向拒绝与 Node.js 差分）全部通过 |
| 全量源码、原生与自举回归 | `go test -p 1 -count=1 ./tests/source ./tests/native ./tests/bootstrap` | 全部通过 |
| 四目标 `CGO_ENABLED=0` 编译 | `darwin/arm64`、`darwin/amd64`、`linux/amd64`、`linux/arm64` 编译 `./runtime/...` | 4/4 目标全部通过 |
