# S8.3 任务清单：`@tynel/encoding` 编解码标准库

- [x] M1：编写规格文档并实现 `runtime/encoding` 及单元测试
- [x] M2：注册 `compiler/natives`（14 项 `tynel.encoding.*`）、`compiler/stdlib`（`@tynel/encoding` 与 `declarations/encoding.d.ts`）与 `compiler/docgen`，刷新契约快照
- [x] M3：扩展 `bridge/go/support/support.go` 与 Go Fork 后端支持 14 项 `tynel.encoding.*` 绑定，重编 Go Fork 并验证 `--test-fork` 与 `./bridge/go/check`
- [x] M4：编写 `tests/source/stdlib_encoding_test.go` 端到端与 `GOGC=1` 压测，完成回归、四目标编译、验收报告并本地提交 S8.3
