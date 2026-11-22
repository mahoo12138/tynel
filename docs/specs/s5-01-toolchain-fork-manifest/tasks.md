# S5.1 任务清单：`toolchain/go/` 补丁清单、锁文件 v2 与 Fork 构筑器

> 关联规格：[spec.md](./spec.md)
> 验收记录：[s5-01-toolchain-fork-manifest.md](../../validation/s5-01-toolchain-fork-manifest.md)

- [x] 1. 建立 `toolchain/go/patches/` 目录，迁移 `bridge/go/patches/0001-inject.patch` 为 `toolchain/go/patches/0001-gc-tynel-inject.patch` 并编写 `toolchain/go/patches/manifest.json`（删除旧补丁文件）
- [x] 2. 升级 `tools/toolchain/go.lock.json` 至 `schemaVersion: 2`，补齐 `fork` 节（`toolchainVersion`、`manifest`、`patchSetSha256`、`patches[]`）
- [x] 3. 在 `internal/toolchain` 升级 `Lock`（v2）并新增 `fork.go`（清单校验、`PatchSetDigest`、锁文件交叉核对、游离补丁检测、补丁干跑/应用、基于锁定 `go1.27.3-src` 的 `overlay` 构筑与 `stamp.json` v2）及完整单测 `fork_test.go`
- [x] 4. 更新 `tools/toolchain/prep.go` 与 `tools/toolchain/prep` 支持锁文件 v2 与 `fork` 补丁集校验（`--frontend-only` / `--verify-only` 不强制要求 Go Fork 补丁）
- [x] 5. 新增 `tools/toolchain/fork/main.go` 与 `./tools/toolchain/build-fork`（支持默认构筑、`--verify-patches`、`--go-bin`、`--print-digest`），将 `./bridge/go/build` 收敛为薄转发包装，并更新 `tools/build`、`tools/test`、`tools/package`、`bridge/go/run`、`bridge/go/check` 改从工具链报告定位 `go`
- [x] 6. 升级 `internal/build` 的 `checkStamp` 至 `stamp.json` v2（支持开发树 `src` 与密封发行目录 `sdk` 核对 `upstream/...`），更新 `internal/release`、`tools/release` 与相关单元测试夹具
- [x] 7. 全量串行回归与验证：运行 `gofmt`、`git diff --check`、`./tools/toolchain/prep`、`./tools/toolchain/build-fork --verify-patches`、`./tools/toolchain/build-fork`、`./bridge/go/check`、`./bridge/tsgo/check`、`./tools/test`、本地 `./tools/package` 打包与搬移验证及负向命令行探针，并记录 `docs/validation/s5-01-toolchain-fork-manifest.md` 与文档同步
