# S8.5 任务清单：`@tynel/net` 基础（异步 DNS、TCP 与 TLS）

- [x] M1：编写规格文档并实现 `runtime/net`（DNS、TCP、TLS）及单元测试
- [x] M2：注册 `compiler/natives`（9 项 `tynel.net.*`）、`compiler/stdlib`（第 16 模块 `@tynel/net` 与 `declarations/net.d.ts`）与 `compiler/docgen`，刷新契约快照
- [x] M3：扩展 `bridge/go/support/support.go` 与 Go Fork 后端（`netAsyncHelper`）支持 9 项异步 `tynel.net.*` 绑定，重编 Go Fork 并验证 `--test-fork` 与 `./bridge/go/check`
- [x] M4：编写 `tests/source/stdlib_net_test.go` 端到端并发 TCP/TLS 与 `GOGC=1` 压测，完成回归、四目标编译、验收报告并本地提交 S8.5
