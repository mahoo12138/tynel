# S5.1 验收：`toolchain/go/` 补丁清单、锁文件 v2 与 Fork 构筑器

> 验证日期：2026-11-22（本地实际运行时间，不是 Git 提交时间）
> 目标：darwin/arm64
> 状态：已实现并验证
> 关联：[Stage 5 计划](../plans/stage-5.md)、[ADR 0004](../decisions/0004-go-toolchain-fork-boundary.md)、[S5.1 实施规格](../specs/s5-01-toolchain-fork-manifest/spec.md)、[S5.1 任务清单](../specs/s5-01-toolchain-fork-manifest/tasks.md)、[编译器发行目录](../reference/release.md)

## 1. 交付范围

- **仓库内补丁集与权威清单**：建立 `toolchain/go/patches/`，将原 `bridge/go/patches/0001-inject.patch` 迁移为 [0001-gc-tynel-inject.patch](../../toolchain/go/patches/0001-gc-tynel-inject.patch)（SHA256 `c018b7d2879a60cd681733457f8800e69850a257435da338f734468b1f9bdf60`），编写 [manifest.json](../../toolchain/go/patches/manifest.json)（`schemaVersion: 1`、`toolchainVersion: tynel-toolchain/1`、`upstreamGo: go1.27.3 / 2aae1000…`、规范补丁集摘要 `4f39572960f971547b587f5d17dc02365cb879783f43943755f8c8a91d107b6b`），并移除旧 `bridge/go/patches/0001-inject.patch`。
- **锁文件 v2 与准备校验**：将 [go.lock.json](../../tools/toolchain/go.lock.json) 升级至 `schemaVersion: 2`，将空 `bridge.patchFiles: []` 替换为必填 `fork` 节（`toolchainVersion`、`manifest`、`patchSetSha256`、`patches[]`）；更新 [prep.go](../../tools/toolchain/prep.go) 与 [toolchain.go](../../internal/toolchain/toolchain.go)，在常规准备模式下交叉核对补丁清单、补丁内容哈希与游离 `*.patch` 文件（`--frontend-only` / `--verify-only` 保持仅校验前端）。
- **Go 编写的 Fork 构筑器与戳记 v2**：新增 [fork.go](../../internal/toolchain/fork.go)、[fork_test.go](../../internal/toolchain/fork_test.go)、[tools/toolchain/fork/main.go](../../tools/toolchain/fork/main.go) 与 [build-fork](../../tools/toolchain/build-fork)，基于锁定的 `go1.27.3-src`（以 `-F 0` 严格上下文应用补丁并核对与隔离 SDK 同路径文件一致）通过 `-overlay` 构筑 `.work/bridge/compile` 并写出 `schemaVersion: 2` 的 `.work/bridge/stamp.json`；[bridge/go/build](../../bridge/go/build) 收敛为转发薄壳；[tools/build](../../tools/build)、[tools/test](../../tools/test)、[tools/package](../../tools/package)、[bridge/go/run](../../bridge/go/run) 与 [bridge/go/check](../../bridge/go/check) 全部改为经 `./tools/toolchain/build-fork --go-bin` 从 `.work/toolchain/toolchain.json` 解析隔离 `go`。
- **构建与发行联动**：更新 [build.go](../../internal/build/build.go) 的 `checkStamp` 强制校验 `stamp.json` v2（开发树核对 `go1.27.3-src`，密封发行包回退核对随包密封的隔离 SDK）；更新 [release.go](../../internal/release/release.go) 与 [tools/release/main.go](../../tools/release/main.go) 打包 `toolchain/go/patches/manifest.json` 与全部登记补丁文件。

## 2. 准备、补丁干跑与重复构筑确定性

```zsh
# 按锁文件 v2 复核 Go Fork 补丁集、隔离 Go SDK、Go 源码与前端源码。
./tools/toolchain/prep

# 仅在临时目录对锁定 go1.27.3-src 干跑全部补丁，不修改源树或编译器产物。
./tools/toolchain/build-fork --verify-patches

# 连续两次以 overlay 模式构筑修改版编译器并比对戳记核心字段。
./tools/toolchain/build-fork
./bridge/go/build
```

实测结果：

- `./tools/toolchain/prep` 输出 `Go Fork 补丁：1 个，清单与摘要与锁文件一致（4f39572960f9）`，复用已校验的 `go1.27.3-sdk-darwin-arm64`、`go1.27.3-src` 与 `typescript-go`（`typescript/v7.0.2`），宿主 Go（`go1.27.0 darwin/arm64`，`GOROOT /usr/local/go`）未变化；
- `./tools/toolchain/build-fork --verify-patches` 输出 `补丁干跑校验通过：tynel-toolchain/1（go1.27.3，1 条补丁，摘要 4f39572960f9）`；
- 连续两次运行 `./tools/toolchain/build-fork` 产出逐字节一致的 `.work/bridge/compile`（`compilerSHA256`: `42e1478d1c28a2ec1d893e6703c14c275f9ab54792e53c2a87d11c16c2a91b8b`），戳记 `.work/bridge/stamp.json`（`schemaVersion: 2`）记录 `buildMode: "overlay"`、`toolchainVersion: "tynel-toolchain/1"`、`patchSetSHA256: "4f39572960f971547b587f5d17dc02365cb879783f43943755f8c8a91d107b6b"` 及 4 项 `sources`（`manifest.json`、补丁、`tynel_bridge.go` 与 `upstream/src/cmd/compile/internal/gc/main.go`）；
- 构筑前后复核 `.work/toolchain/go1.27.3-src/src/cmd/compile/internal/gc/main.go` 与 `.work/toolchain/go1.27.3-sdk-darwin-arm64/src/cmd/compile/internal/gc/main.go` 均为 `630003459bf6c39ee0c795be1de24d184ae27ddc432a923a4ae7ec86256ad05c`，未被修改。

## 3. 负向验收与错误分类

单元回归（[fork_test.go](../../internal/toolchain/fork_test.go) 与 [build_test.go](../../internal/build/build_test.go)）与独立临时探针目录命令行验证覆盖以下全部负向场景：

| 场景 | 验证入口 | 退出状态 | 诊断码 / 结果 |
| --- | --- | ---: | --- |
| 篡改补丁文件内容 | `build-fork --verify-patches` / `prep` | 4 / 8 | `fork.patch-mismatch` |
| 补丁目录存在未登记游离 `9999-stray.patch` | `build-fork --verify-patches` / `prep` | 4 / 8 | `fork.unregistered-patch` |
| 旧版 `go.lock.json`（`schemaVersion: 1`） | `build-fork --verify-patches` / `prep` | 4 / 3 | `lock.invalid` |
| 锁定 `go1.27.3-src` 目标文件漂移 | `build-fork --verify-patches` | 4 | `fork.patch-apply-failed`（`-F 0` 零模糊拒绝，源树未被改动） |
| 隔离 SDK 目标文件与 `go1.27.3-src` 不一致 | `TestBuildForkOverlayWritesStampV2AndChecksSDKConsistency` | — | `fork.sdk-mismatch` |
| 清单字段非法 / 路径越界 / overlay 与补丁冲突 | `TestLoadForkManifestRejectsInvalidMetadata` | — | `fork.manifest-invalid` / `fork.overlay-missing` |
| 锁文件与清单 `patchSetSha256` / 上游提交不符 | `TestVerifyForkAgainstLockRejectsDrift` | — | `fork.lock-mismatch` |
| `stamp.json` 为旧版 `schemaVersion: 1` | `TestRunRejectsLegacyStampV1` | 4 | `build.stale-compiler`（不启动后端） |
| 开发树 `go1.27.3-src` 或密封 SDK 目标文件变化 | `TestRunRejectsUpstreamSourceDriftAndChecksSealedSDKFallback` | 4 | `build.stale-compiler` |
| `toolchain.json` 中 `go` 路径逃逸项目根 | `TestResolveGoBin` | 4 | `toolchain.path-escape` |

## 4. 全量回归与密封发行验证

```zsh
# 格式检查与空白检查。
gofmt -l internal/toolchain internal/build internal/release tools/toolchain tools/release cmd/tynel
git diff --check

# 串行运行 23 项独立 NIR bridge 夹具、前端适配全量检查与全部 24 个 Go 测试包。
./bridge/go/build && ./bridge/go/check
./tools/build && ./tools/toolchain/prep --frontend-only && ./bridge/tsgo/check
./tools/test

# 组装本地发行包并搬移至含空格和中文的路径，验证清单、examples/add.ts 与 examples/stdlib/main.ts。
./tools/package --out .work/validation/s5-01/release-pkg
cp -R .work/validation/s5-01/release-pkg ".work/validation/s5-01/搬移 后的发行包"
./tools/package --verify ".work/validation/s5-01/搬移 后的发行包"
```

实际结果：

- `gofmt -l` 与 `git diff --check` 无输出；
- `./bridge/go/check` 全部 `23` 项通过；
- `./bridge/tsgo/check` 全部通过（含前端探针退出码、多文件模块、CLI 诊断与构建回归）；
- `./tools/test`（`go test -p 1 -count=1 ./cmd/... ./compiler/... ./internal/... ./tests/... ./tools/...`）报告 `测试通过：24 个包`（含新增的 `internal/toolchain/fork_test.go` 与 `internal/build` 戳记 v2 回归）；
- `./tools/package` 组装发行目录（`15,677` 个文件，`darwin/arm64`，`tynel-stdlib/1` / `8` 个模块），完整复制至 `.work/validation/s5-01/搬移 后的发行包` 后 `--verify` 通过，包内 `./bin/tynel build` 成功编译运行 `examples/add.ts`（输出 `42`，`2,446,658` 字节）与 `examples/stdlib/main.ts`（全部 `6` 行通过，`2,672,002` 字节），验证了无 `src` 目录的密封发行包下 `stamp.json` v2 对 `upstream/...` 的 SDK 回退核对路径。

## 5. 边界与后续

- `bridge/go/gc/tynel_bridge.go` 仍在原位通过 `manifest.json` 的 `overlays` 注入 `cmd/compile/internal/gc`，拆分至 `cmd/compile/internal/tynel` 属于 S5.2；
- `release.json` 保持 `schemaVersion: 2`，升级至 `schemaVersion: 3` 并新增 `tynel dump toolchain` 与 `compiler/backend` 抽象属于 S5.5；
- `make.bash` 全源码自举（`source-bootstrap`）与上游同步演练属于 S5.6。
