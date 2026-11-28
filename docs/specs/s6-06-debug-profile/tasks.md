# S6.6 任务清单：调试信息、符号检查与性能分析（`--debug`、`--profile`、`tynel debug`、`tynel profile`）

> 状态：已实现并验证（2026-11-28）
> 规格：[spec.md](./spec.md) · [验收记录](../../validation/s6-06-debug-profile.md) · [Stage 6 计划](../../plans/stage-6.md)

- [x] 新建 `docs/specs/s6-06-debug-profile/spec.md` 与 `tasks.md`
- [x] 扩展 Go Fork overlay：`types.go` 保留形参名符号与声明位置、`inject.go` 按需注入受控采样入口包装、`tynel_test.go` 补充单测
- [x] 新增分层可控退出钩子与隔离包 `runtime/prof`（含 `prof_test.go`）及 `bridge/go/support/prof_{cpu,mem}.go`，重建 Go Fork 并刷新 `toolchain.golden.json`（仅 `runtime.sha256` 变更）
- [x] 扩展 `compiler/backend`、`internal/build`（`Identity` v4 纳入 `Debug`/`Profile`）与 `internal/backend/gofork`（`-gcflags=all=-N -l`、`-tags tyneldebug|tynelprof`）
- [x] 实现纯 Go `internal/debuginfo`（`symbol.go`、`binary.go`、`dwarf.go`、`dap.go`、`debuginfo_test.go`）与 `internal/profile`（`pprof.go`、`report.go`、`profile_test.go`）
- [x] 接入 `cmd/tynel`（`build`/`run`/`build-ir` `--debug`/`--profile`/`--profile-out`、`debug inspect|lines|stack|dap`、`profile` 与 `help.go`）及 `internal/archtest`、`tests/native` 守卫与端到端回归测试
- [x] 运行全量回归（`./tools/toolchain/build-fork`、`./tools/toolchain/build-fork --test-fork`、`./tools/test`、`./bridge/go/check`、`./bridge/tsgo/check`、`./tools/build` 与实机 CLI 烟测），更新 `docs/plans/stage-6.md` 并留存 `docs/validation/s6-06-debug-profile.md`
