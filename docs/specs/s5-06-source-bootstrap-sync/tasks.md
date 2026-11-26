# S5.6 任务清单：全源码自举（`source-bootstrap`）、上游同步演练与 Stage 5 综合验收

> 状态：已实现并验证（2026-11-26）
> 关联规格：[spec.md](spec.md)
> 综合验收：[stage-5-toolchain-fork.md](../../validation/stage-5-toolchain-fork.md)

## 1. 工具链自举与上游同步实现

- [x] 扩展 `internal/toolchain/toolchain.go` 解析 `lock.Bootstrap.MinimumGoVersion` 并为 `Report` 增加 `SeedSDK()`
- [x] 在 `internal/toolchain/bootstrap.go` 实现 `BuildForkBootstrap`（基于锁定 `go1.27.3-src` + 补丁集 + overlay，经受控 `src/make.bash` 完整自举 `go`/`compile`/`link`/`asm`/`runtime`，构筑 `.work/bridge/toolexec`，写出 `source-bootstrap` 戳记与 `seed-sdk` 保留）并扩展 `BuildForkOverlay` 支持从 `source-bootstrap` 无损回滚至 `overlay`
- [x] 在 `internal/toolchain/sync.go` 实现 `RunSyncCheck`（支持默认锁定源码校验、任意 `--upstream-src DIR` 严格 `-F 0` 干跑、冲突 hunk 定位与 `--json` 输出）
- [x] 扩展 `internal/backend/gofork/gofork.go` 的 `checkStamp` 支持 `patched/` 校验与密封 `source-bootstrap` 发行包回退，补充单测
- [x] 更新 `tools/toolchain/fork/main.go` 接入 `--bootstrap`、`--bootstrap-goroot`、`--sync-check`、`--upstream-src`、`--json`，新增可执行包装脚本 `./tools/toolchain/bootstrap` 与 `./tools/toolchain/sync-check`
- [x] 更新 `tools/clean-build` 支持 `--bootstrap` 与 `buildMode` 校验，更新 `tools/independent-run` 改用 `./tools/toolchain/build-fork --go-bin`
- [x] 补充 `internal/toolchain/bootstrap_sync_test.go` 覆盖 `sync-check` 正向/漂移冲突/缺文件、引导 Go 版本校验、`BuildForkBootstrap` 桩运行与 `overlay` 回滚

## 2. 真实自举、同步演练与双模式对比验收

- [x] 运行 `gofmt`、`git diff --check` 与 `./tools/toolchain/sync-check`（默认、`--json` 及模拟上游漂移负向演练）
- [x] 执行 `overlay` 模式基线构建（5 个示例、发行打包搬移与 Seatbelt 独立运行验收）
- [x] 执行真实 `./tools/toolchain/bootstrap`（运行 `src/make.bash` 从锁定 `go1.27.3-src` 完整自举，耗时 66.1 秒），在 `source-bootstrap` 模式下串行通过 `--test-fork`（8 项）、26 项 `bridge/go/check`、`./tools/build`、`./bridge/tsgo/check`、全量 `./tools/test`（35 个 Go 测试包）、5 个示例、发行打包搬移（`15,704` 文件，`release.json` v3）与 Seatbelt 独立运行验收，并与 `overlay` 逐项对比一致
- [x] 执行回滚 `./tools/toolchain/build-fork`，确认恢复 `overlay` 模式、`dump toolchain` 回到黄金快照，且宿主 Go、锁定上游源码树与原隔离 SDK 全程未被改动

## 3. 文档与 Stage 5 收口

- [x] 撰写 `docs/reference/toolchain-fork.md`（Go Fork 维护边界、补丁协议、双构建模式、上游升级流程与回滚手册）
- [x] 撰写 `docs/validation/stage-5-toolchain-fork.md`（Stage 5 综合验收报告，汇总 S5.0–S5.6 交付与双模式实证），更新 `docs/specs/s5-06-source-bootstrap-sync/{spec,tasks}.md`、`docs/plans/stage-5.md`、`docs/reproducing.md` 与 `README.md`
- [x] 校验全部文档相对链接并完成本地提交（`Task: S5.6`，不推送远端）
