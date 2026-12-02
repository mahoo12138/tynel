# S8.4 任务清单：`@tynel/regex` 线性时间正则引擎

- [x] M1：编写规格文档并实现 `runtime/regex` 及单元测试
- [x] M2：注册 `compiler/natives`（10 项 `tynel.regex.*`）、`compiler/stdlib`（`@tynel/regex` 与 `declarations/regex.d.ts`）与 `compiler/docgen`，刷新契约快照
- [x] M3：扩展 `bridge/go/support/support.go` 与 Go Fork 后端支持 10 项 `tynel.regex.*` 绑定，重编 Go Fork 并验证 `--test-fork` 与 `./bridge/go/check`
- [x] M4：编写 `tests/source/stdlib_regex_test.go` 端到端、零 ReDoS 与 `GOGC=1` 压测，完成回归、四目标编译、验收报告并本地提交 S8.4
