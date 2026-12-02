# S8.6 任务清单：`@tynel/net` HTTP Client 与异步 HTTP Server

- [x] M1：编写规格文档并实现 `runtime/net/http.go` 及单元测试
- [x] M2：扩展 `compiler/natives`（+5 项 `tynel.net.http_*`，总数 249）、`compiler/stdlib`（`@tynel/net` 25 项导出）与 `compiler/docgen`，刷新契约快照
- [x] M3：扩展 `bridge/go/support/support.go` 与 Go Fork 后端（`net.go`、`lower.go`、`tynel_test.go`），重编 Go Fork 并验证 `--test-fork` 与 `./bridge/go/check`
- [x] M4：编写 `tests/source/stdlib_http_test.go`（本机 loopback 异步 HTTP Server + 并发请求 + `GOGC=1` 压测），完成回归、四目标编译、验收报告并本地提交 S8.6
