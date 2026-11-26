# S5.5 任务清单：`compiler/backend` 抽象、Go 工具包装器与 `tynel-toolchain/1`

> 状态：已实现并验证（2026-11-26）
> 关联规格：[spec.md](spec.md)
> 验收记录：[s5-05-backend-toolexec-toolchain.md](../../validation/s5-05-backend-toolexec-toolchain.md)

## 1. 架构与接口拆分

- [x] 创建 `compiler/backend/backend.go` 与单元测试，定义中立后端契约（`Config`、`ToolRoutes`、`ToolchainIdentity`、`Prepared`、`Request`、`Result`、`Backend`），零 `internal/` 依赖
- [x] 在 `internal/toolchain/toolexec.go` 实现编译型 Go 工具包装器路由、白名单与根内/符号链接越界校验（`toolchain.path-escape` / `toolexec.disallowed-tool` / `toolexec.missing-compile`），补充 `cmd/tynel-toolexec/main.go` 与 `internal/toolchain/toolexec_test.go`
- [x] 扩展 `internal/toolchain/fork.go` 在 `BuildForkOverlay` 中同步构筑 `.work/bridge/toolexec` 并记录 `toolexecSHA256` 到 `.work/bridge/stamp.json`；删除 `/bin/sh` `bridge/go/toolexec` 并更新 `bridge/go/run`、`bridge/go/check` 与 `tools/test`
- [x] 创建 `internal/backend/gofork/` 实现 `compiler/backend.Backend`，迁出 `checkStamp`、`goBuildEnv`、`toolexecArgument` 与显式 `go`/`compile`/`link`/`asm`/`toolexec` 路由解析，补充 `gofork_test.go`
- [x] 重构 `internal/build/{build.go,identity.go}` 通过 `compiler/backend.Backend` 调用后端，剥离 Go `-toolexec` 细节，升级 `IdentitySchemaVersion` 至 `3` 并记录完整工具链身份与 `link`/`asm` 路由，补充纯抽象后端单测

## 2. `tynel-toolchain/1`、`release.json` v3 与架构守卫

- [x] 在 `internal/toolchain/snapshot.go` 实现 `RuntimeHash`、`BuildSnapshot` 与 `EncodeSnapshot`，新增黄金快照 `internal/toolchain/testdata/toolchain.golden.json` 及单测
- [x] 在 `cmd/tynel/{source.go,version.go,toolchain.go,help.go}` 接入 `tynel dump toolchain` 并统一 `version` / `toolchain` 身份展示，补充 CLI 一致性与负向参数单测
- [x] 升级 `internal/release/release.go` 至 schema v3（必填 `toolchain` 节、`.work/bridge/toolexec` 必需文件、`release.toolchain-mismatch` 退出 `4` 与 v1/v2 拒绝），更新 `release_test.go`、`internal/host/host_test.go`、`tools/release/main.go` 与 `tools/clean-build`
- [x] 扩展 `internal/archtest/arch_test.go`，守卫 `compiler/backend` 中立性、前端/NIR 不反向导入后端、`internal/build` 不直接构造 Go `-toolexec` 细节

## 3. 验证与文档收口

- [x] 运行 `gofmt`、`git diff --check`、`./tools/toolchain/build-fork`（`--verify-patches` / 构筑 / `--test-fork`）、`./bridge/go/check`（26 项）、`./tools/build`、`./bridge/tsgo/check` 与 `./tools/test`（35 个 Go 测试包 + 8 项 Fork 单测）
- [x] 执行本地打包 `./tools/package`、中文/空格目录搬移验证、`dump toolchain` 对账、`release.json` `toolchain` 篡改负向探针（退出 `4`）及编译型 `toolexec` 负向探针（根逃逸 / 非白名单工具）
- [x] 留存实际验收记录 `docs/validation/s5-05-backend-toolexec-toolchain.md`，更新 `docs/plans/stage-5.md`、`docs/reference/{bridge,release,cli,build-identity}.md`、`README.md` 与 `docs/specs/s5-05-backend-toolexec-toolchain/{spec,tasks}.md`
- [x] 校验文档链接并完成本地提交（`Task: S5.5`，不推送远端）
