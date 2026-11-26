# Go 基础设施 Fork 维护与上游同步手册

本手册说明 Tynel 如何在仓库内维护 Go 工具链基础设施（`tynel-toolchain/1`）、如何在日常 `overlay` 模式与全源码 `source-bootstrap` 模式之间切换，以及升级上游 Go 版本或遇到同步冲突时的标准检查与回滚步骤。维护边界决策见 [ADR 0004](../decisions/0004-go-toolchain-fork-boundary.md)。

## 1. 目录边界与补丁协议

Tynel 不把 15,000 余个上游 Go 文件直接复制到仓库，而是以「锁定上游归档 + 版本化补丁清单 + 独立内部包目录」的方式维护 Fork：

| 路径 | 职责 | 约束 |
| --- | --- | --- |
| `tools/toolchain/go.lock.json` | schema v2 锁文件，锁定上游 Go `go1.27.3`（源码归档与 SDK 归档 SHA256、提交 `2aae1000…`）、最低引导版本 `go1.24`、前端 `typescript-go` 与 `fork.patchSetSha256` | 不得手改摘要去迁就未登记补丁 |
| `toolchain/go/patches/manifest.json` | 补丁与 overlay 权威清单，登记 `id`、`file`、`subsystem`、`targetFiles`、`strip`、`baseDir`、`reason`、`tests`、`upstreamStrategy`、`sha256` | 未登记的游离 `.patch` 会直接触发 `fork.unregistered-patch` |
| `toolchain/go/patches/0001-gc-tynel-inject.patch` | 上游 `src/cmd/compile/internal/gc/main.go` 极简钩子（仅增加 1 行 import 与 1 行 `tynel.Inject(typecheck.Target)`） | 保持零非必要 `src/runtime`、`cmd/link`、`cmd/asm` 补丁 |
| `toolchain/go/overlay/cmd/compile/internal/tynel/` | Tynel 自有后端内部包（8 个生产文件 + `tynel_test.go`） | 所有 Go 编译器内部 API 访问集中于 `goir_adapter.go`，由 `internal/archtest` 守卫 |
| `compiler/backend` 与 `internal/backend/gofork` | 中立后端接口与 Go Fork 实现 | `internal/build` 不直接构造 `-toolexec` 或 Go 构建环境变量 |
| `cmd/tynel-toolexec` 与 `internal/toolchain/toolexec.go` | 编译型 Go 工具包装器（构筑至 `.work/bridge/toolexec`） | 强制白名单与根内/符号链接边界，替代旧 `/bin/sh` 包装脚本 |
| `runtime/tynelrt` 与 `runtime/{math,text,io,process,collections,path,fs,time}` | 可直接 `go test` 的分层 Tynel Runtime 适配与原生支持包 | 不得反向依赖 `compiler/`、`internal/`、`cmd/`、`tools/` |

## 2. 双模式构筑：`overlay` 与 `source-bootstrap`

两种模式都以锁定的 `.work/toolchain/go1.27.3-src` 为唯一上游源码基准，且绝不改动宿主 Go、`.work/toolchain/go1.27.3-src` 或原锁定 `.work/toolchain/go1.27.3-sdk-darwin-arm64`：

| 对比维度 | `overlay`（日常开发 / 快速回归） | `source-bootstrap`（自主化自举 / 发版与升级门禁） |
| --- | --- | --- |
| 触发命令 | `./tools/toolchain/build-fork`（或 `./bridge/go/build`） | `./tools/toolchain/bootstrap`（或 `./tools/toolchain/build-fork --bootstrap`） |
| 构建方式 | 在临时目录对 `go1.27.3-src` 严苛 `-F 0` 应用补丁生成 `.work/bridge/gen`，以 `-overlay` 构建 `cmd/compile` 与 `./cmd/tynel-toolexec` | 完整复制 `go1.27.3-src` 到独立暂存树，应用补丁、置入并激活 `cmd/compile/internal/tynel`，经 `src/make.bash` 从源码完整自举 `go`/`compile`/`link`/`asm`/`runtime` |
| 引导工具链（`GOROOT_BOOTSTRAP`） | 锁定隔离 SDK（`.work/toolchain/go1.27.3-sdk-darwin-arm64`） | 默认使用锁定隔离 SDK（`go1.27.3 >= go1.24`），可用 `--bootstrap-goroot DIR` 显式覆盖；不静默依赖宿主 Go |
| 激活的 `sdk` 位置 | `.work/toolchain/go1.27.3-sdk-darwin-arm64` | `.work/toolchain/go1.27.3-bootstrap-darwin-arm64`（原隔离 SDK 保留在 `toolchain.json` 的 `seed-sdk` 项中） |
| `.work/bridge/stamp.json` | `buildMode: "overlay"`，记录 `upstream/` 摘要 | `buildMode: "source-bootstrap"`，同时记录 `upstream/` 与 `patched/` 双源摘要 |
| 典型耗时（Apple M4） | 约 1–3 秒 | 约 60–70 秒 |

```zsh
# 日常 overlay 构筑并运行 Fork 内部包单测。
./tools/toolchain/build-fork --verify-patches
./tools/toolchain/build-fork
./tools/toolchain/build-fork --test-fork

# 全源码自举模式（基于锁定 go1.27.3-src 执行 src/make.bash）。
./tools/toolchain/bootstrap

# 查看当前激活模式、摘要与工具路由。
./bin/tynel dump toolchain
./bin/tynel version
./bin/tynel toolchain
```

## 3. 上游同步检查（`sync-check`）与升级步骤

升级上游 Go 基线前，先通过 `./tools/toolchain/sync-check` 在隔离临时目录以零模糊上下文（`-F 0`）验证全部补丁能否干净应用，绝不直接覆盖已锁定目录：

```zsh
# 校验当前锁定源码树（支持 --json 输出机器可读报告）。
./tools/toolchain/sync-check
./tools/toolchain/sync-check --json

# 针对候选新版本 Go 源码目录做干跑冲突检测（不修改任何目录）。
./tools/toolchain/sync-check --upstream-src /path/to/candidate-go-src
```

若候选源码发生上下文漂移或目标文件被重命名，`sync-check` 以退出状态 `4` 停止并返回 `fork.sync-conflict` 或 `fork.upstream-missing`，同时在标准错误和 `--json` 报告中打印冲突补丁 ID、目标文件路径与 `.rej` hunk 明细。

按 [ADR 0004](../decisions/0004-go-toolchain-fork-boundary.md) 规定的标准升级顺序：

1. **下载并预检候选上游源码**：在独立目录解压候选 Go 源码，先运行 `./tools/toolchain/sync-check --upstream-src <候选目录>` 确认补丁冲突面；
2. **更新锁文件与补丁清单**：更新 `tools/toolchain/go.lock.json`（版本、提交、归档 SHA256 与尺寸）、必要时调整 `toolchain/go/patches/` 及 `manifest.json`，用 `./tools/toolchain/build-fork --print-digest` 计算新的 `patchSetSha256` 并同步写回锁文件；
3. **重新准备并做 `overlay` 回归**：运行 `./tools/toolchain/prep --force`、`./tools/toolchain/sync-check`、`./tools/toolchain/build-fork`、`./tools/toolchain/build-fork --test-fork`、`./bridge/go/check`、`./tools/build`、`./bridge/tsgo/check` 与 `./tools/test`；若 `goir_adapter.go` 适配的 Go 内部签名变化，仅在 `goir_adapter.go` 内收敛修改；
4. **全源码自举与双模式门禁**：运行 `./tools/toolchain/bootstrap`，再次跑通 `--test-fork`、`./bridge/go/check`、`./tools/build`、`./tools/test`、5 个示例、`./tools/package`（验证 `release.json` v3 与含空格中文目录搬移）及 `./tools/independent-run`（Seatbelt 独立运行验收），必要时执行 `./tools/clean-build --bootstrap --tests`；
5. **更新黄金快照与文档**：若锁定版本、补丁集或运行时源码确实发生计划内变化，同步更新 `internal/toolchain/testdata/toolchain.golden.json` 并留存新的验收记录。

## 4. 回滚流程

无论处于自举验收切换还是上游升级失败状态，回滚均遵循「不修改宿主 Go、不跳过校验」原则：

```zsh
# 场景 A：从 source-bootstrap 切回日常 overlay 模式（自动从 seed-sdk 恢复原隔离 SDK）。
./tools/toolchain/build-fork
./tools/build
./bin/tynel dump toolchain

# 场景 B：上游升级尝试失败，恢复锁文件、补丁清单与黄金快照到原基线提交。
git checkout -- tools/toolchain/go.lock.json toolchain/go/ internal/toolchain/testdata/toolchain.golden.json
./tools/toolchain/prep --force
./tools/toolchain/sync-check
./tools/toolchain/build-fork
./tools/toolchain/build-fork --test-fork
./bridge/go/check
./tools/test
```

回滚完成后，确认 `./tools/toolchain/build-fork --go-bin` 指回 `.work/toolchain/go1.27.3-sdk-darwin-arm64/bin/go`，`./bin/tynel dump toolchain` 与 `internal/toolchain/testdata/toolchain.golden.json` 逐字节一致，且 `git status --short` 无遗留未登记补丁。
