# S5.1 实施规格：`toolchain/go/` 补丁清单、锁文件 v2 与 Fork 构筑器

> 状态：已实现并验证（2026-11-22）
> 关联：[Stage 5 计划](../../plans/stage-5.md)、[ADR 0004](../../decisions/0004-go-toolchain-fork-boundary.md)、[任务清单](./tasks.md)、[S5.1 验收记录](../../validation/s5-01-toolchain-fork-manifest.md)、[bridge 说明](../../reference/bridge.md)、[编译器发行目录](../../reference/release.md)

## 1. 背景与目标

截至 Stage 4 收口（`4cbc205`），Tynel 的 Go 编译器补丁与构建脚本仍沿用 MVP 01.05 的最小形态：

- `tools/toolchain/go.lock.json` 中 `bridge.patchFiles` 为空数组 `[]`，唯一补丁 `bridge/go/patches/0001-inject.patch` 未进入锁文件与 `prep` 校验；
- `tools/toolchain/prep` 下载并校验了 `go1.27.3-src`，但 `bridge/go/build`（zsh + 内嵌 Python）却直接对预编译 `SDK/src` 打补丁，且未记录补丁集摘要或构建模式；
- `tools/build`、`tools/test`、`tools/package` 与 `bridge/go/run` 通过 `find ... | head -1` 或通配符猜测隔离 Go 路径，而不是读取工具链准备报告 `.work/toolchain/toolchain.json`。

S5.1 作为 Stage 5 第一刀，在不改动任何 NIR 语义、类型布局或运行时行为的前提下，建立可审计、可复现的仓库内 Go Fork 补丁清单与 Go 构筑器底座：

1. 建立 `toolchain/go/patches/` 目录与权威补丁清单 `toolchain/go/patches/manifest.json`，将 `0001-inject.patch` 规范迁移为 `toolchain/go/patches/0001-gc-tynel-inject.patch`；
2. 将 `tools/toolchain/go.lock.json` 升级至 `schemaVersion: 2`，把 `fork.manifest`、`fork.patchSetSha256` 与有序补丁列表纳入 `prep` 校验；
3. 在 `internal/toolchain/fork.go` 实现补丁清单解析、规范摘要计算、未登记补丁检查、基于锁定 `go1.27.3-src` 的补丁干跑/应用与 `overlay` 构筑引擎，提供 Go 入口 `tools/toolchain/fork` 与脚本 `./tools/toolchain/build-fork`（`./bridge/go/build` 收敛为薄转发包装）；
4. 将 `.work/bridge/stamp.json` 升级至 `schemaVersion: 2`，记录 `buildMode`、`toolchainVersion`、`upstreamVersion`、`upstreamCommit`、`patchSetSHA256` 与完整 `sources`（包含 `upstream/src/...`），同步更新 `internal/build`、`internal/release`、`tools/release` 与根脚本的工具定位逻辑。

## 2. 权威目录与补丁清单契约

### 2.1 `toolchain/go/patches/manifest.json`（`schemaVersion: 1`）

```json
{
  "schemaVersion": 1,
  "toolchainVersion": "tynel-toolchain/1",
  "upstreamGo": {
    "version": "go1.27.3",
    "sourceTag": "go1.27.3",
    "sourceCommit": "2aae1000ea1d4b28923b96db28acf4e3b99d6aff"
  },
  "buildTags": ["tynelgc"],
  "patches": [
    {
      "id": "0001-gc-tynel-inject",
      "file": "toolchain/go/patches/0001-gc-tynel-inject.patch",
      "subsystem": "compile",
      "targetFiles": ["src/cmd/compile/internal/gc/main.go"],
      "strip": 1,
      "baseDir": "src",
      "reason": "在 cmd/compile/internal/gc/main.go 的 GenABIWrappers 与 deadlocals 之间注册 Tynel NIR 注入钩子；未设置 TYNEL_NIR 时立即返回，不影响普通 Go 构建。",
      "tests": [
        "./bridge/go/check",
        "go test -p 1 -count=1 ./tests/native ./tests/source"
      ],
      "upstreamStrategy": "carry",
      "sha256": "<64-hex>"
    }
  ],
  "overlays": [
    {
      "source": "bridge/go/gc/tynel_bridge.go",
      "target": "src/cmd/compile/internal/gc/tynel_bridge.go",
      "subsystem": "compile",
      "reason": "在合法的 cmd/compile/internal/gc 编译器内部包中将 NIR 构造为 Go 高层 IR 节点（计划于 S5.2 拆分为 cmd/compile/internal/tynel）。"
    }
  ]
}
```

校验不变量（由 `internal/toolchain.LoadForkManifest` 强制执行）：

- 严格 JSON 解码（`DisallowUnknownFields`），`schemaVersion` 必须为 `1`；
- `toolchainVersion` 必须为非空版本标识（当前为 `tynel-toolchain/1`）；
- `upstreamGo.version`、`sourceTag` 必须符合 `goX.Y[.Z]`，`sourceCommit` 为 40 位小写十六进制；
- `patches` 不允许为空，每项 `id` 唯一，只含 `[a-z0-9-]`；`subsystem` 限 `compile`、`link`、`runtime`、`cmd`；`upstreamStrategy` 限 `carry`、`drop-when`；`reason` 与 `tests` 必填；
- 所有路径（`patches[].file`、`patches[].targetFiles[]`、`patches[].baseDir`、`overlays[].source`、`overlays[].target`）必须为规范的相对正斜杠路径，禁止绝对路径或 `..`；`targetFiles[]` 与 `overlays[].target` 必须以 `src/` 开头；
- 每项 `patches[].file` 必须存在、为普通文件，且内容 SHA256 与清单内 `sha256` 完全一致；
- `toolchain/go/patches/` 目录下不得存在未在 `manifest.json` 登记的 `*.patch` 文件（防止游离本地补丁悄然堆积）；
- 每项 `overlays[].source` 必须存在、为普通文件，且 `overlays[].target` 不得与 `patches[].targetFiles` 冲突或重复。

### 2.2 规范补丁集摘要 `PatchSetDigest`

`PatchSetDigest` 对规范化 JSON 结构计算 SHA256，覆盖：`schemaVersion`、`toolchainVersion`、`upstreamGo`、`buildTags`、有序 `patches[]`（`id`、`file`、`subsystem`、`targetFiles`、`strip`、`baseDir`、`upstreamStrategy`、`sha256`）与有序 `overlays[]`（`source`、`target`、`subsystem`）。

该设计区分两类变更：

- 修改上游补丁、调整补丁元数据或变更 overlay 路径映射会改变 `PatchSetDigest`，必须同步更新 `go.lock.json`；
- 日常编辑 Tynel 自有编译器源码（当前为 `bridge/go/gc/tynel_bridge.go`，S5.2 后为 `toolchain/go/overlay/cmd/compile/internal/tynel/*.go`）不改变 `PatchSetDigest`，仅使 `.work/bridge/stamp.json` 失效，触发重编编译器。

## 3. 锁文件 v2（`tools/toolchain/go.lock.json`）

- `schemaVersion` 升级为 `2`；
- 移除空 `bridge.patchFiles`，新增必填 `fork` 节：

```json
"fork": {
  "toolchainVersion": "tynel-toolchain/1",
  "manifest": "toolchain/go/patches/manifest.json",
  "patchSetSha256": "<64-hex>",
  "patches": [
    {
      "id": "0001-gc-tynel-inject",
      "path": "toolchain/go/patches/0001-gc-tynel-inject.patch",
      "sha256": "<64-hex>"
    }
  ]
}
```

- `tools/toolchain/prep`（`prep.go`）规则：
  - 仅接受 `schemaVersion == 2`，拒绝 v1 或缺少 `fork` 的锁文件（退出 `3`）；
  - 非 `--frontend-only` 模式下，调用 `internal/toolchain.LoadForkManifest` 与 `VerifyForkAgainstLock` 核对 `manifest.json`、规范 `patchSetSha256`、逐条补丁 SHA256、上游 Go 版本/提交一致以及无游离 `*.patch` 文件（失败退出 `8`），并在 `.work/toolchain/toolchain.json` 记录 `patchFiles`；
  - `--frontend-only` / `--verify-only` 模式只准备或校验前端源码，不要求独立前端探针目录携带 Go Fork 补丁。
- `internal/toolchain.LoadLock` 同步识别 `schemaVersion == 2` 与 `Fork` 字段，拒绝不支持的 `schemaVersion` 或不完整的 `fork` 配置（`lock.invalid` / `lock.incomplete`，退出 `4`）。

## 4. Go Fork 构筑器与构建戳记 v2

### 4.1 `internal/toolchain/fork.go` 与 `./tools/toolchain/build-fork`

新增 Go 入口包 `tools/toolchain/fork` 与包装脚本 `./tools/toolchain/build-fork`（将 `tools/toolchain/fork` 编译至 `.work/bin/fork` 后转发参数），支持：

- `./tools/toolchain/build-fork`（默认 `overlay` 构筑模式）：
  1. 加载并校验 `go.lock.json`（v2）、`.work/toolchain/toolchain.json`（要求同时包含 `sdk` 与 `src` 安装记录）和 `toolchain/go/patches/manifest.json`，执行 `VerifyForkAgainstLock`；
  2. 核对 `srcDir/VERSION` 与锁定 Go 版本一致；
  3. 从锁定源码树 `go1.27.3-src` 读取每项补丁的目标文件，同时验证隔离 SDK 中对应路径文件与之逐字节一致（防止 `src` 与 `sdk` 漂移）；
  4. 在 `.work/bridge/gen/` 中对 `go1.27.3-src` 副本按顺序应用补丁（`patch -s -f -p<strip>`），绝不修改 `go1.27.3-src` 或 `go1.27.3-sdk-*`；
  5. 生成 `.work/bridge/overlay.json`，把打过补丁的目标文件与 `overlays[]` 映射到 `$sdkDir/<target>`；
  6. 在隔离环境变量下（剥离外部 `GO*`/`CGO*`/`CC`/`CXX`/`GCFLAGS`，显式设置 `GOROOT=sdkDir`、`GOOS`/`GOARCH`、`CGO_ENABLED=0`、`GOFLAGS=`、`GOTOOLCHAIN=local`）调用 `$sdkDir/bin/go build -tags <buildTags> -overlay=... -o <tmp> cmd/compile`；
  7. 复核 `srcDir` 与 `sdkDir` 目标文件未被改动，原子改名发布 `.work/bridge/compile`，并原子写出 `.work/bridge/stamp.json`（`schemaVersion: 2`）。
- `./tools/toolchain/build-fork --verify-patches`：只校验锁文件、清单、哈希、游离补丁，并在临时目录对 `go1.27.3-src` 干跑应用全部补丁，不修改 `.work/bridge/compile` 或 `stamp.json`。
- `./tools/toolchain/build-fork --go-bin`：从 `.work/toolchain/toolchain.json` 解析并校验位于项目根内的隔离 `go` 可执行文件路径（供 `tools/build`、`tools/test`、`tools/package`、`bridge/go/run` 替换 `find ... | head -1`）。
- `./bridge/go/build` 保留为薄转发脚本，直接执行 `./tools/toolchain/build-fork "$@"`。

### 4.2 `.work/bridge/stamp.json`（`schemaVersion: 2`）

```json
{
  "schemaVersion": 2,
  "buildMode": "overlay",
  "toolchainVersion": "tynel-toolchain/1",
  "upstreamVersion": "go1.27.3",
  "upstreamCommit": "2aae1000ea1d4b28923b96db28acf4e3b99d6aff",
  "compilerSHA256": "<64-hex>",
  "patchSetSHA256": "<64-hex>",
  "builtAt": "2026-11-22T...",
  "sources": {
    "toolchain/go/patches/manifest.json": "<64-hex>",
    "toolchain/go/patches/0001-gc-tynel-inject.patch": "<64-hex>",
    "bridge/go/gc/tynel_bridge.go": "<64-hex>",
    "upstream/src/cmd/compile/internal/gc/main.go": "<64-hex>"
  }
}
```

`internal/build.checkStamp` 规则：

- 要求 `schemaVersion == 2`、`buildMode != ""`、`compilerSHA256` 与 `.work/bridge/compile` 一致；
- 校验 `sources` 中的每一项：
  - `upstream/<rel>`：开发树下准备报告存在 `src` 时核对 `srcDir/<rel>`；密封发行目录下仅存在 `sdk` 时核对 `sdkDir/<rel>`；
  - 其余路径按项目根内相对路径核对；
- 若 `sources` 中未覆盖 `toolchain/go/patches/manifest.json`、任一清单文件变化或戳记版本不符，按 `build.stale-compiler`（退出 `4`）拒绝构建。

### 4.3 发行清单联动（保持 `release.json` v2）

- `internal/release.RequiredFiles` 与 `tools/release/main.go` 去除旧 `bridge/go/patches/0001-inject.patch`，改为必带 `toolchain/go/patches/manifest.json` 并将清单中登记的所有补丁文件随发行包打包；
- `release.json` 保持 `schemaVersion: 2`（升级至 `schemaVersion: 3` 并新增 `toolchain` 身份节属于 S5.5）。

## 5. 明确不在本切片

- 拆分 `bridge/go/gc/tynel_bridge.go` 到 `toolchain/go/overlay/cmd/compile/internal/tynel/`（S5.2）；
- NIR `Pos` → Go `src.XPos` 映射（S5.3）；
- 拆分 `bridge/go/support/support.go` 与 Runtime 适配回归（S5.4）；
- `compiler/backend` 抽象、Go 工具包装器、`tynel dump toolchain`、`build.Identity` v3 与 `release.json` v3（S5.5）；
- `make.bash` 全源码自举（`source-bootstrap`）与上游同步手册（S5.6）。

## 6. 验收标准

- **正向验收**：
  - `./tools/toolchain/prep` 在锁文件 v2 下校验通过并复用已准备的 `go1.27.3` SDK、源码与 `typescript-go` 前端；
  - `./tools/toolchain/build-fork --verify-patches` 与 `./tools/toolchain/build-fork`（以及 `./bridge/go/build`）均成功生成 `.work/bridge/compile` 与 `schemaVersion: 2` 的 `.work/bridge/stamp.json`，且重复构筑戳记中的 `sources`、`patchSetSHA256` 稳定一致；
  - `./bridge/go/check` 全部 23 项、 `./bridge/tsgo/check` 全量与 `./tools/test` 全部 Go 测试包通过；
  - `./tools/package` 打包与搬移自测通过。
- **负向验收（由 `internal/toolchain/fork_test.go`、`internal/build/build_test.go` 与命令行测试覆盖）**：
  - 篡改补丁内容或摘要被 `LoadForkManifest` / `prep` / `build-fork` 拒绝；
  - 在 `toolchain/go/patches/` 放置未登记的游离 `*.patch` 文件被明确拒绝；
  - 锁文件 v1、锁文件 `patchSetSha256` 不符、清单 `upstreamGo` 与锁文件不符被明确拒绝；
  - 上游源码文件漂移导致补丁无法应用时 `--verify-patches` 与构筑失败并报错，且不修改源树与 SDK；
  - 过期或 v1 `stamp.json`、被改动的清单/补丁/bridge 源文件触发 `build.stale-compiler`（退出 `4`）且不覆盖旧产物；
  - 宿主 Go 安装与 `.work/toolchain/go1.27.3-sdk-*` / `go1.27.3-src` 保持未改动。
