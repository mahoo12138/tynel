# S8.1 任务清单：NIR Schema 6、`Promise<T>`、`async` 函数与 `await`

- [x] M1：扩展 `runtime/tynelrt/promise.go` 与 `compiler/nir`（Schema 6、`KindPromise`、`Function.Async`、`OpAwait`、`OpPromise*`、`legacy.go` 迁移与 Verify），通过 `runtime/tynelrt` 与 `compiler/nir` 单元测试
- [x] M2：扩展 Go Fork 后端（`toolchain/go/overlay/cmd/compile/internal/tynel` 与 `bridge/go/support`）支持 `Promise`、`Async` 函数、`OpAwait` 与 `OpPromise*`，同步重编 Go Fork 并通过 `--test-fork` 与 `./bridge/go/check`
- [x] M3：扩展前端适配与事实层（`compiler/frontend` 与 `bridge/tsgo/_adapter`：`KindPromise`、`Declaration.Async`、`AwaitExpression`、`Promise.*`），同步前端宿主并验证
- [x] M4：扩展能力检查（`compiler/capability`）与降低器（`compiler/lower`），通过全量 `compiler/...` 测试
- [x] M5：补充 S8.1 端到端测试（正向、异常传播、组合原语、类/闭包 `async`、`GOGC=1`、负向拒绝），完成全量回归、验收报告并本地提交
