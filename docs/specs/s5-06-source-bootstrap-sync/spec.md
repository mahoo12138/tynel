# S5.6 实施规格：全源码自举（`source-bootstrap`）、上游同步演练与 Stage 5 综合验收

> 状态：已实现并验证（2026-11-26，详见 [Stage 5 综合验收报告](../../validation/stage-5-toolchain-fork.md)）
> 前置：S5.1（`6df5e3e`）、S5.2（`0bf063a`）、S5.3（`6973848`）、S5.4（`1784ef4`）、S5.5（`9e47840`）
> 关联：[Stage 5 实施计划](../../plans/stage-5.md)、[ADR 0004](../../decisions/0004-go-toolchain-fork-boundary.md)、[ROADMAP.md](../../../ROADMAP.md) 阶段 5

## 1. 目标与边界

S5.6 是 Stage 5 的收口工作包，打通「从锁定上游 Go 源码树与补丁集经 `make.bash` 完整自举 Tynel Go 工具链」「上游同步干跑与漂移冲突诊断」「回滚恢复原基线」与「双模式（`overlay` vs `source-bootstrap`）对比及 Stage 5 综合验收」闭环，目标如下：

1. **全源码自举模式（`source-bootstrap`）**：在 `internal/toolchain/bootstrap.go` 实现 `BuildForkBootstrap` 并提供 `./tools/toolchain/bootstrap` 入口：
   - 以锁定的 `.work/toolchain/go1.27.3-src` 为唯一源码基准、以锁定隔离 SDK（`.work/toolchain/go1.27.3-sdk-darwin-arm64`，或显式 `--bootstrap-goroot` 且不低于锁文件 `bootstrap.minimumGoVersion`）为 `GOROOT_BOOTSTRAP`；
   - 在独立暂存目录物化完整源码树，应用全部 `manifest.Patches`（严格 `-F 0`）并置入全部 `manifest.Overlays`（及同目录 `*_test.go`，为 `make.bash` 激活 `manifest.BuildTags`）；
   - 在剥离宿主 `GO*`/`CGO*`/`CC`/`CXX`/`GCFLAGS`、固定 `CGO_ENABLED=0` / `GOTOOLCHAIN=local` 且缓存落于 `.work/` 的受控环境中运行 `src/make.bash`，自举完整 `go`、`compile`、`link`、`asm` 与标准库/`runtime`；
   - 校验自举产物版本、运行自举树内 `cmd/compile/internal/tynel` 单元测试，原子发布至 `.work/toolchain/go1.27.3-bootstrap-darwin-arm64`，复制自举 `compile` 至 `.work/bridge/compile`、用自举 `go` 构筑 `.work/bridge/toolexec`，写出 `buildMode: "source-bootstrap"` 的 `.work/bridge/stamp.json`（含 `upstream/` 与 `patched/` 双源摘要，兼顾开发树与密封发行包校验），并在 `.work/toolchain/toolchain.json` 切换 `sdk` 至自举树同时以 `seed-sdk` 保留原隔离 SDK 供回滚与重复自举；
   - 运行 `./tools/toolchain/build-fork`（`overlay` 模式）时自动从 `seed-sdk` 恢复原隔离 SDK 与 `buildMode: "overlay"`，实现单命令无损回滚。
2. **上游同步干跑与漂移诊断（`sync-check`）**：在 `internal/toolchain/sync.go` 实现 `RunSyncCheck` 并提供 `./tools/toolchain/sync-check` 入口：
   - 默认校验锁文件 v2、补丁清单、游离补丁、overlay 源文件与锁定 `go1.27.3-src` 补丁干跑（`-F 0`）；
   - 支持 `--upstream-src DIR` 对任意候选或模拟漂移的上游 Go 源码目录执行逐补丁严格干跑，遇到目标文件缺失或 hunk 冲突时明确返回 `fork.sync-conflict` / `fork.upstream-missing`（退出 `4`）并输出冲突补丁 ID、目标文件与 `.rej` 冲突细节；
   - 支持 `--json` 输出机器可读同步报告。
3. **双模式对比、发行搬移与独立运行验收**：
   - 更新 `tools/clean-build` 支持 `--bootstrap` 选项，更新 `tools/independent-run` 改用 `./tools/toolchain/build-fork --go-bin` 定位隔离 `go`；
   - 在同一提交基线上分别以 `overlay` 与 `source-bootstrap` 模式执行全量验证（Fork 单测、26 项 bridge 夹具、前端检查、35 个 Go 测试包、5 个示例 `add`/`choices`/`collatz`/`quote`/`stdlib`、发行打包与含空格中文目录搬移、Seatbelt 独立运行验收），逐项比对双模式行为与输出一致性；
   - 验证宿主 Go、`.work/toolchain/go1.27.3-src` 与 `.work/toolchain/go1.27.3-sdk-darwin-arm64` 全程未被修改。
4. **维护手册与 Stage 5 综合验收收口**：
   - 撰写 `docs/reference/toolchain-fork.md`（Go Fork 目录结构、补丁协议、双构建模式、`sync-check` 上游升级流程与回滚操作手册）；
   - 撰写 `docs/validation/stage-5-toolchain-fork.md`（Stage 5 全部 S5.0–S5.6 交付汇总、双模式实测对比与限制声明），同步更新 `docs/plans/stage-5.md`、`docs/reproducing.md` 与 `README.md`。

本切片**不做**以下事项：

- 不推送远端、不改动历史已完成标签（`mvp/01-native-ir`..`mvp/06-compiler-mvp`）或 Stage 4 收口提交；
- 不升级离开 `go1.27.3` 上游基线，也不新增 `src/runtime`、`cmd/link` 或 `cmd/asm` 补丁；
- 不开启非 `darwin/arm64` 目标平台或 Stage 6（LSP / Formatter / Debugger / Package Manager）工作。

## 2. 协议与实现要点

### 2.1 `toolchain.json` `seed-sdk` 保留与 `ForkStamp` 双源校验

- `toolchain.Report` 新增 `SeedSDK() (Install, bool)` 方法（查询 `Kind == "seed-sdk"`）；
- `BuildForkBootstrap` 将原 `sdk` 记录保留为 `Kind: "seed-sdk"`，把 `Kind: "sdk"` 指向 `.work/toolchain/<version>-bootstrap-<goos>-<goarch>`；
- `BuildForkOverlay` 若检测到 `seed-sdk`，先将 `Kind: "sdk"` 恢复为 `seed-sdk` 并移除 `seed-sdk` 项，再按原有 `overlay` 流程构筑并回写 `toolchain.json`；
- `internal/backend/gofork` 的 `checkStamp` 扩展支持 `patched/` 键：
  - `upstream/<rel>`：当 `srcDir != ""` 时核对 `srcDir/<rel>`；当 `srcDir == ""`（密封发行包）且 `buildMode == "overlay"` 时回退核对 `sdkDir/<rel>`；当 `buildMode == "source-bootstrap"` 且 `srcDir == ""` 时改由 `patched/<rel>` 核对自举 `sdkDir/<rel>`；
  - `patched/<rel>`：无论开发树还是密封发行包，始终核对 `sdkDir/<rel>`，确保自举工具链源码未被篡改。

### 2.2 命令行接口

- `./tools/toolchain/bootstrap [--project DIR] [--bootstrap-goroot DIR] [--quiet]`：转发至 `./tools/toolchain/build-fork --bootstrap ...`；
- `./tools/toolchain/sync-check [--project DIR] [--upstream-src DIR] [--json] [--quiet]`：转发至 `./tools/toolchain/build-fork --sync-check ...`；
- `./tools/clean-build [--bootstrap] [--out DIR] [--tests] [--check-remote]`：`--bootstrap` 模式以 `sync-check` + `bootstrap` 替代 `overlay` 构筑，并校验 `release.json` v3 的 `toolchain.buildMode == "source-bootstrap"`。

## 3. 验收标准

### 正向验收

1. `./tools/toolchain/sync-check`（默认模式与 `--json` 模式）通过，报告 `status: "ok"` 与 1 条补丁全部干净应用；
2. `./tools/toolchain/bootstrap` 从锁定 `.work/toolchain/go1.27.3-src` 与补丁集通过 `make.bash` 完整自举出 `.work/toolchain/go1.27.3-bootstrap-darwin-arm64`、`.work/bridge/compile` 与 `.work/bridge/toolexec`，写出 `buildMode: "source-bootstrap"` 戳记；
3. 在 `source-bootstrap` 模式下，`./tools/toolchain/build-fork --test-fork`（8 项）、`./bridge/go/check`（26 项）、`./tools/build`、`./bridge/tsgo/check`、`./tools/test`（35+ 个 Go 测试包）、5 个示例（`add`/`choices`/`collatz`/`quote`/`stdlib`）、`./tools/package` + 空格/中文目录搬移（`release.json` v3 `buildMode: "source-bootstrap"`）及 Seatbelt 独立运行验收全部通过，输出与 `overlay` 模式逐项一致；
4. 按回滚步骤执行 `./tools/toolchain/build-fork` 后，恢复 `buildMode: "overlay"` 与原隔离 SDK，`./bin/tynel dump toolchain` 重新与 `internal/toolchain/testdata/toolchain.golden.json` 逐字节一致，且宿主 Go、`.work/toolchain/go1.27.3-src` 与 `.work/toolchain/go1.27.3-sdk-darwin-arm64` 全程未改动。

### 负向验收

1. 对模拟漂移的上游 `src/cmd/compile/internal/gc/main.go` 执行 `./tools/toolchain/sync-check --upstream-src <drifted-dir>` 明确失败，退出状态 `4`（`fork.sync-conflict`），输出冲突补丁 ID、目标文件与 `.rej` hunk 详情；
2. 向 `./tools/toolchain/sync-check --upstream-src <missing-dir>` 传入缺失目标文件的上游目录，以 `fork.upstream-missing`（退出 `4`）拒绝；
3. 向 `./tools/toolchain/bootstrap --bootstrap-goroot <bad-go>` 传入低于 `go1.24` 或不存在的引导 Go 目录，以 `fork.bootstrap-invalid`（退出 `4`）拒绝；
4. 篡改 `source-bootstrap` 模式下自举树内 `src/cmd/compile/internal/gc/main.go` 时，`gofork.Prepare` 以 `build.stale-compiler`（退出 `4`）拒绝构建。
