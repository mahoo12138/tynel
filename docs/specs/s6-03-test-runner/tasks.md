# S6.3 任务清单：原生测试运行器（`tynel test` 与 `@tynel/test`）

> 状态：已实现并验证（2026-11-26）
> 规格：[spec.md](./spec.md) · [验收记录](../../validation/s6-03-test-runner.md)

- [x] 新增 `runtime/testrt` 包（10 个断言实现、专用退出码 `7` 与 `CatchAssertionFailure` 单测）并接入 `bridge/go/support/support.go`
- [x] 在 `compiler/natives`、`compiler/stdlib`（含 `declarations/test.d.ts`）、`toolchain/go/overlay/cmd/compile/internal/tynel` 与 `tests/source` 注册 `@tynel/test` 10 项绑定，重构筑 Fork 编译器并刷新黄金快照（`native-abi-v1.json`、`stdlib-v1.json`、`toolchain.golden.json`）与模块计数断言
- [x] 实现 `internal/testrunner`（`*.test.ts` 发现、`test*` 签名校验、合成 NIR 分派入口与 `nir.Verify` 核验、`.work/test-cache/` 身份缓存、逐用例独立子进程执行、超时终止与 `--fail-fast`）及单测，更新 `internal/archtest`
- [x] 实现 `cmd/tynel/test_cmd.go`（`tynel test`）并接入 `cmd/tynel/main.go` 与 `cmd/tynel/help.go`
- [x] 编写 `cmd/tynel/test_cmd_test.go` 端到端集成测试（跨包测试、10 个断言原语、缓存命中、`--filter`、`--json`、`--fail-fast`、退出 `7` 断言失败与退出 `6` 数据错误隔离、死循环 `--timeout` 强杀、坏签名与空匹配负向用例）
- [x] 运行全量回归（`./tools/toolchain/build-fork`、`./tools/test`、`./bridge/go/check`、`./bridge/tsgo/check`、`./tools/build` 与实机 CLI 烟测），更新 `docs/plans/stage-6.md` 并沉淀 `docs/validation/s6-03-test-runner.md`
