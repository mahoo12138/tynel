# S6.5 任务清单：Language Server Protocol（`tynel lsp`）

> 状态：已实现并验证（2026-11-28）
> 规格：[spec.md](./spec.md) · [验收记录](../../validation/s6-05-lsp.md)

- [x] 新建 `docs/specs/s6-05-lsp/spec.md` 与 `tasks.md`
- [x] 扩展 `bridge/tsgo/_adapter`（`adapter.go` `AllowEmptySource` 与 `userFiles`/`paths`、新增 `lsp.go` 与 `lsp_test.go`），执行 `./tools/toolchain/prep --frontend-only` 同步并验证 `tyneladapter` 单测全绿
- [x] 实现 `bridge/tsgo/consumer` `-serve` 常驻会话模式（`serve.go`、三源诊断合并与单测）及 `internal/host/session.go`（常驻会话管理、崩溃自动重启重放与单测）
- [x] 新增 `internal/lsp`（`protocol.go`、`transport.go`、`position.go`、`workspace.go`、`server.go`、`position_test.go`）
- [x] 接入 `cmd/tynel/lsp_cmd.go`、`main.go` 与 `help.go`，补齐 `internal/archtest` 分层守卫与 `cmd/tynel/lsp_cmd_test.go` 全量正负向/崩溃恢复端到端测试
- [x] 运行全量回归（`./tools/toolchain/prep --frontend-only`、`./tools/test`、`./bridge/go/check`、`./bridge/tsgo/check`、`./tools/build` 与实机 `./bin/tynel lsp` 烟测），更新 `docs/plans/stage-6.md` 并沉淀 `docs/validation/s6-05-lsp.md`
