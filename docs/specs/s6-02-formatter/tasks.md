# S6.2 任务清单：代码格式化器（`tynel fmt`）

> 状态：已完成（2026-11-26）
> 规格：[spec.md](./spec.md) · [验收记录](../../validation/s6-02-formatter.md)

- [x] 在 `bridge/tsgo/_adapter/format.go` 实现 `tyneladapter.Format`（语法诊断拦截、规范 2 空格 `FormatCodeSettings` 应用与二次语法自检），并在 `bridge/tsgo/_adapter/format_test.go` 补充适配层单测
- [x] 扩展 `bridge/tsgo/consumer/main.go`（`-format` 批量模式）与 `internal/host/host.go`（`FormatBatch`），同步 `_adapter` 至 `.work/frontend/typescript-go`
- [x] 实现 `compiler/format` 包（`format.go`、`diff.go`、`discover.go`、`format_test.go`），扩展 `internal/archtest` 分层依赖守卫
- [x] 实现 `cmd/tynel/fmt.go` 并接入 `cmd/tynel/main.go`（含可注入 `stdin`）与 `cmd/tynel/help.go`
- [x] 编写 `cmd/tynel/fmt_test.go` 端到端测试：覆盖全语法语料幂等性、`check`/NIR 等价性、`--check`/`--diff`/`--stdin`/`--json`、批量语法错误事务回滚与负向探针
- [x] 运行全量回归（`./tools/test`、`./bridge/go/check`、`./bridge/tsgo/check`、`./tools/build` 与实机 CLI 烟测），更新 `docs/plans/stage-6.md` 并沉淀 `docs/validation/s6-02-formatter.md`
