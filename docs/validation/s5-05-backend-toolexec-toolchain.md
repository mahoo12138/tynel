# S5.5 验收记录：`compiler/backend` 抽象、Go 工具包装器与 `tynel-toolchain/1`

> 状态：已实现并验证（2026-11-26）
> 关联：[S5.5 实施规格](../specs/s5-05-backend-toolexec-toolchain/spec.md)、[任务清单](../specs/s5-05-backend-toolexec-toolchain/tasks.md)、[Stage 5 实施计划](../plans/stage-5.md)、[ADR 0004](../decisions/0004-go-toolchain-fork-boundary.md)

## 1. 交付摘要

1. **中立后端抽象与 Go Fork 后端实现**：新增 `compiler/backend`（仅依赖 Go 标准库，定义 `Config`、`ToolRoutes`、`ToolchainIdentity`、`Prepared`、`Request`、`Result` 与 `Backend` 接口）与 `internal/backend/gofork`（承接 SDK 报告解析、显式 `go`/`compile`/`link`/`asm`/`toolexec` 路由、戳记核对、`goBuildEnv`、`-toolexec` 引号编码与发布前复核）；重构 `internal/build` 通过 `compiler/backend.Backend` 驱动后端，升级 `IdentitySchemaVersion` 至 `3`，在 `build.Identity` 与 `build.Record` 中记录 `toolchainVersion`、`buildMode`、`patchSetSha256`、`runtimeSha256` 及 `link` / `asm` 路由；
2. **编译型 Go 工具包装器**：新增 `internal/toolchain/toolexec.go` 与 `cmd/tynel-toolexec`，由 `toolchain.BuildForkOverlay`（`./tools/toolchain/build-fork` / `./bridge/go/build`）与修改版编译器同步构筑至 `.work/bridge/toolexec` 并写入 `.work/bridge/stamp.json`（`toolexecSHA256`）；删除旧 `/bin/sh` 包装脚本 `bridge/go/toolexec`，同步更新 `bridge/go/run`、`bridge/go/check`、`internal/release`、`tools/release` 与 `tools/test`；包装器强制校验 Go 工具白名单与根内/符号链接边界，拒绝根外路径（`toolchain.path-escape`，退出 `4`）与非白名单工具（`toolexec.disallowed-tool`，退出 `4`）；
3. **独立工具链版本 `tynel-toolchain/1` 与黄金快照**：新增 `internal/toolchain/snapshot.go`（`RuntimeHash`、`BuildSnapshot`、`EncodeSnapshot`）与黄金快照 `internal/toolchain/testdata/toolchain.golden.json`，在 CLI 接入 `tynel dump toolchain` 并同步更新 `tynel version`、`tynel toolchain` 与 `tynel help`；
4. **`release.json` v3 与架构守卫扩展**：`internal/release` 升级 `CurrentSchemaVersion` 至 `3`，新增必填 `toolchain` 身份节并将 `.work/bridge/toolexec` 纳入 `RequiredFiles`，对篡改 `toolchain` 字段或摘要按 `release.toolchain-mismatch`（退出 `4`）拒绝、对旧版 v1/v2 按 `release.invalid`（退出 `4`）拒绝；`tools/release/main.go` 打包 `.work/bridge/toolexec` 并在自测中复核 `dump toolchain`；`tools/clean-build` 扩展校验 `link` / `asm` 路由与 `release.json` v3 字段；`internal/archtest` 新增 `TestBackendInterfaceStaysNeutral`、`TestFrontendAndNIRDoNotImportBackend` 与 `TestInternalBuildAvoidsGoToolexecDetails`。

## 2. 实际运行环境与摘要基线（2026-11-26）

| 项 | 实测值 |
| --- | --- |
| 目标平台 | `darwin/arm64` |
| 宿主 Go（未修改） | `/usr/local/go/bin/go`：`go version go1.27.0 darwin/arm64` |
| 锁定隔离 Go | `go1.27.3`（`2026-10-19T22:20:36Z`，提交 `2aae1000ea1d4b28923b96db28acf4e3b99d6aff`） |
| `tynel-toolchain/1` 补丁集摘要 | `4e329261464b5dae68f85d3db0a9c04842d7a644b3751b6f09a139a710904ad7` |
| `tynel-toolchain/1` 运行时摘要 | `0f5b8f70152d0cf63cfc47a95eb72432e1527646a9a15c30f4d4800e92bd6433` |
| `.work/bridge/compile` SHA256 | `0380a9689cdf35bcf46d35d874ea6ede5fbf48f9f50923b9d89fb0e587e139ed` |
| `.work/bridge/toolexec` SHA256 | `9bc379d869985a3f933f242db6c6731fdab9ae908f00dc4304a6826f8378f88c`（`Mach-O 64-bit executable arm64`） |
| 上游 `gc/main.go` SHA256（源码树与 SDK 一致未改） | `630003459bf6c39ee0c795be1de24d184ae27ddc432a923a4ae7ec86256ad05c` |

## 3. 正向验收实测

### 3.1 格式、Fork 构筑、26 项独立 bridge 夹具、前端与全量 Go 测试

```zsh
# 检查格式与空白，构筑修改版编译器与编译型 toolexec，并串行执行全部回归。
gofmt -l cmd/ compiler/ internal/ runtime/ tests/ tools/
git diff --check -- ':!*.patch'
./bridge/go/build
./bridge/go/check
./tools/build
./bridge/tsgo/check
./tools/test
```

实测结果：

- `gofmt -l` 与 `git diff --check -- ':!*.patch'` 均无输出（通过）；
- `./bridge/go/build` 同步生成 `.work/bridge/compile`、`.work/bridge/toolexec` 与 `.work/bridge/stamp.json`（模式 `overlay`，补丁集 `4e329261464b`）；
- `./bridge/go/check` 全部 **26 / 26 项 PASS**，全程经编译型 `.work/bridge/toolexec` 路由，原 `/bin/sh` `bridge/go/toolexec` 已删除；
- `./bridge/tsgo/check` **全部通过**；
- `./tools/toolchain/build-fork --test-fork` 中 `cmd/compile/internal/tynel` 全部 **8 / 8 项单测 PASS**；
- `./tools/test` 全部 **35 个 Go 测试包 PASS**（较 S5.4 新增 `compiler/backend` 与 `internal/backend/gofork`，含 `internal/archtest`、`internal/build`、`internal/release`、`internal/toolchain`、`cmd/tynel`、`runtime/...`、`tests/native`、`tests/source`）。

### 3.2 `tynel dump toolchain` 黄金快照与 CLI 一致性

```zsh
# 对比 dump toolchain、version 与 toolchain 三条命令输出的工具链身份与路由。
./bin/tynel dump toolchain
./bin/tynel version
./bin/tynel toolchain
```

实测结果：

- `./bin/tynel dump toolchain` 输出与 `internal/toolchain/testdata/toolchain.golden.json` 逐字节一致，包含 `tynel-toolchain/1`、`backend: "gofork"`、`buildMode: "overlay"`、`patchSetSha256: "4e329261464b…"`、`runtime.sha256: "0f5b8f70152d…"` 与逻辑工具路由，不含机器绝对路径与时间戳；
- `./bin/tynel version` 与 `./bin/tynel toolchain` 均输出同一套 `tynel-toolchain/1（模式 overlay，补丁集 4e329261464b，运行时 0f5b8f70152d）`，`tynel toolchain` 额外列出 `fork-compile`（`.work/bridge/compile`）与 `toolexec`（`.work/bridge/toolexec`）真实路径。

### 3.3 密封发行（`release.json` v3）与含空格中文目录搬移

```zsh
# 组装发行包至临时目录，搬移到含空格与中文的路径，验证清单、工具链快照与双示例构建。
./tools/package --out /tmp/tynel-s5-05-verify/pkg
./tools/package --verify /tmp/tynel-s5-05-verify/pkg
cp -R /tmp/tynel-s5-05-verify/pkg "/tmp/tynel-s5-05-verify/搬移 后的 编译器"
./tools/package --verify "/tmp/tynel-s5-05-verify/搬移 后的 编译器"
(cd "/tmp/tynel-s5-05-verify/搬移 后的 编译器" && ./bin/tynel dump toolchain)
(cd "/tmp/tynel-s5-05-verify/搬移 后的 编译器" && ./bin/tynel build examples/add.ts -o /tmp/tynel-s5-05-verify/add-bin)
(cd "/tmp/tynel-s5-05-verify/搬移 后的 编译器" && ./bin/tynel build --root examples/stdlib main.ts -o /tmp/tynel-s5-05-verify/stdlib-bin)
```

实测结果：

- 发行目录共 **15,695 个文件**（`darwin/arm64`，`release.json` `schemaVersion: 3`，工具链 `tynel-toolchain/1` / `overlay`，标准库 `tynel-stdlib/1` / 8 个模块）；
- 搬移至 `/tmp/tynel-s5-05-verify/搬移 后的 编译器` 后 `--verify` 通过，包内 `./bin/tynel dump toolchain` 与仓库黄金快照逐字节一致；
- 包内编译运行 `examples/add.ts` 输出 `42`（2,447,170 字节），编译运行 `examples/stdlib/main.ts` 全部 6 行输出通过（2,674,594 字节）；
- 核对 `stdlib-bin.build.json`：`identity.schemaVersion == 3`，`tools.{go,compiler,link,asm,toolexec}` 五条路径全部位于搬移目录内，`toolchainVersion`、`buildMode`、`patchSetSha256` 与 `runtimeSha256` 与 `release.json` v3 及 `dump toolchain` 完全一致。

## 4. 负向验收实测

| 探针 | 实际行为与诊断码 | 退出状态 |
| --- | --- | --- |
| 篡改搬移发行包 `release.json` 的 `toolchain.patchSetSha256` 为全零 | 包内 `./bin/tynel build` 拒绝：`release.toolchain-mismatch`（`000000000000` vs `4e329261464b`，阶段 `toolchain`）；`./tools/package --verify` 同样报 `release.toolchain-mismatch` | `4`（CLI） |
| 篡改搬移发行包 `release.json` 的 `toolchain.version` 为 `tynel-toolchain/99` | 包内 `./bin/tynel build` 拒绝：`release.toolchain-mismatch` | `4` |
| 将发行包 `release.json` 的 `schemaVersion` 改为 `2` | 包内 `./bin/tynel build` 拒绝：`release.invalid`（`schemaVersion 是 2，本版本只认识 3`） | `4` |
| 向 `.work/bridge/toolexec` 传入根外工具 `/usr/local/go/pkg/tool/darwin_arm64/link` | 拒绝：`toolchain.path-escape` | `4` |
| 向 `.work/bridge/toolexec` 传入根外 `TYNEL_COMPILE=/usr/local/go/pkg/tool/darwin_arm64/compile` | 拒绝：`toolchain.path-escape` | `4` |
| 向 `.work/bridge/toolexec` 传入非白名单工具 `/bin/sh` | 拒绝：`toolexec.disallowed-tool` | `4` |
| `tynel dump toolchain extra.ts` 与非项目目录执行 `dump toolchain`（由 `cmd/tynel/toolchain_test.go` 覆盖） | 分别报 `cli.unexpected-argument`（退出 `2`）与 `project.not-found`（退出 `4`） | `2` / `4` |
| 反向依赖与耦合守卫（由 `internal/archtest` 覆盖） | `TestBackendInterfaceStaysNeutral`、`TestFrontendAndNIRDoNotImportBackend`、`TestInternalBuildAvoidsGoToolexecDetails` 全部通过 | `0` |

## 5. 结论

S5.5 正向与负向验收全部通过，宿主 Go、锁定上游 Go 源码树与隔离 SDK 全程未被修改。下一步进入 S5.6（全源码自举 `source-bootstrap`、上游同步演练与 Stage 5 综合验收）。
