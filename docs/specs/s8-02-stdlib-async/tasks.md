# S8.2 任务清单：`@tynel/async` 结构化并发与异步定时/取消

- [x] M1：编写 S8.2 规格文档，扩展 `runtime/tynelrt/promise.go` 只读通道观察辅助，并实现 `runtime/async` 及单元测试
- [x] M2：扩展 `compiler/natives`（`promise<T>`、`error` 模式与 15 项 `tynel.async.*` 绑定）、`compiler/stdlib`（`@tynel/async` 与 `declarations/async.d.ts`）以及 `compiler/{nir,merge,capability,lower,docgen}`
- [x] M3：扩展 `bridge/go/support/support.go` 与 Go Fork 后端支持 `tynel.async.*` 原生绑定，重编 Go Fork 并通过 `--test-fork` 与 `./bridge/go/check`
- [x] M4：编写 `tests/source/stdlib_async_test.go` 端到端与 `GOGC=1` 压测，通过全量回归、四目标编译、编写验收报告并本地提交 S8.2
