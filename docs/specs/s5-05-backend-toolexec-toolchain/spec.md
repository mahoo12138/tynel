# S5.5 实施规格：`compiler/backend` 抽象、Go 工具包装器与 `tynel-toolchain/1`

> 状态：已实现并验证（2026-11-26，详见 [S5.5 验收记录](../../validation/s5-05-backend-toolexec-toolchain.md)）
> 前置：S5.1（`6df5e3e`）、S5.2（`0bf063a`）、S5.3（`6973848`）、S5.4（`1784ef4`）
> 关联：[Stage 5 实施计划](../../plans/stage-5.md)、[ADR 0004](../../decisions/0004-go-toolchain-fork-boundary.md)、[构建身份](../../reference/build-identity.md)、[编译器发行目录](../../reference/release.md)、[命令行参考](../../reference/cli.md)

## 1. 目标与边界

S5.5 完成 Stage 5 的后端接口收敛、编译型 Go 工具包装器替换与独立工具链身份闭环，目标如下：

1. **后端接口抽象**：引入独立的 `compiler/backend` 接口包与 `internal/backend/gofork` 实现包，把 Go SDK 路径解析、戳记核对、受控环境变量（`goBuildEnv`）、`-toolexec` 引号编码与 `go build` 参数构造全部下沉到 `internal/backend/gofork`，使 `internal/build` 只负责 NIR 快照、依赖复核、构建身份计算、输出锁与原子发布事务，不再直接耦合 Go `-toolexec` 细节；
2. **编译型 Go 工具包装器**：新增 `internal/toolchain/toolexec.go` 与 `cmd/tynel-toolexec`，由 `./tools/toolchain/build-fork` 与修改版编译器一同构筑至 `.work/bridge/toolexec` 并纳入 `.work/bridge/stamp.json`，替代原有 `/bin/sh` 包装脚本 `bridge/go/toolexec`；强制校验工具白名单与根内路径边界，显式路由 `compile`、`link`、`asm` 等 Go SDK 工具并拒绝根外路径（`toolchain.path-escape`）与未允许工具名（`toolexec.disallowed-tool`）；
3. **独立工具链版本 `tynel-toolchain/1` 与黄金快照**：在 `internal/toolchain` 提供 `RuntimeHash`（覆盖 `bridge/go/support` 与 `runtime/` 非测试源码）与规范化的 `Snapshot`（schema `1`，`version: "tynel-toolchain/1"`），通过 `tynel dump toolchain` 输出确定性 JSON 并建立黄金快照回归；同步更新 `tynel version` 与 `tynel toolchain`，保持三处输出的上游 Go、补丁集摘要、运行时摘要与构建模式一致；
4. **`build.Identity` v3 与 `release.json` v3**：将 `build.Identity` 升级至 schema `3`，将 `toolchainVersion`、`buildMode`、`patchSetSha256`、`runtimeSha256` 写入构建身份与构建记录，并在 `build.Record.Tools` 显式记录 `go`、`compiler`、`link`、`asm`、`toolexec` 路由；将 `release.json` 升级至 schema `3`，新增必填 `toolchain` 身份节并改用 `.work/bridge/toolexec`，篡改工具链版本、构建模式或摘要时按 `release.toolchain-mismatch`（退出 `4`）拒绝；
5. **架构依赖守卫扩展**：在 `internal/archtest` 新增检查，确保 `compiler/backend` 不反向依赖 `internal/` 或 `cmd/`，确保前端/语义层/NIR 包不反向导入 `compiler/backend` 或 `internal/backend/...`，并确保 `internal/build` 不直接构造 Go `-toolexec` 参数或 Go 构建环境变量。

本切片**不做**以下事项：

- 不实现第二个真实代码生成后端（如 LLVM / Cranelift）；
- 不实现全源码 `make.bash` 自举（留待 S5.6）；
- 不修改 NIR schema `3`、Runtime ABI v1、Native ABI v1（101 项绑定）或 `tynel-stdlib/1` 公开契约；
- 不修改宿主 Go、`.work/toolchain/go1.27.3-sdk-darwin-arm64` 或 `.work/toolchain/go1.27.3-src`。

## 2. 接口与协议设计

### 2.1 `compiler/backend` 与 `internal/backend/gofork`

- `compiler/backend` 仅依赖 Go 标准库，定义中立数据结构 `Config`、`ToolRoutes`（`Go`、`Compile`、`Link`、`Asm`、`Toolexec`）、`ToolchainIdentity`（`ToolchainVersion`、`BuildMode`、`UpstreamGo`、`UpstreamCommit`、`PatchSetSHA256`、`RuntimeSHA256`、`GoSHA256`、`CompilerSHA256`、`ToolexecSHA256`、`SupportSHA256`）、`Prepared`、`Request`、`Result` 与 `Backend` 接口（`Name`、`Prepare`、`Build`、`VerifyPostBuild`）；
- `internal/backend/gofork` 实现 `compiler/backend.Backend`，封装：
  - `Prepare(root)`：加载 `.work/toolchain/toolchain.json`，经 `toolchain.ResolvePath` 解析 `sdkDir`、可选 `srcDir` 及 `go` / `link` / `asm` / `.work/bridge/compile` / `.work/bridge/toolexec` 路由；校验 `.work/bridge/stamp.json`（含 `compilerSHA256`、`toolexecSHA256` 与全部 `sources`）；计算 `toolchain.RuntimeHash(root)`；
  - `Build(ctx, prepared, req)`：构造剥离宿主 `GO*`/`CGO*`/`CC`/`CXX`/`GCFLAGS` 的受控环境，注入 `TYNEL_NIR`、`TYNEL_COMPILE`、`TYNEL_TOOL_ROOT`、`TYNEL_TOOL_SDK`，对 `-toolexec` 路径按 Go `quoted.Split` 规则加引号并调用隔离 `go build -C <root> -toolexec=... -tags "tynelapp tynel_<artifact>" -o <tmp> ./bridge/go/support`；
  - `VerifyPostBuild(prepared)`：在发布产物前复核 `go`、修改版 `compile`、`toolexec` 与运行时/支持目录哈希未被替换；
- `internal/build.Options` 新增可选 `Backend backend.Backend` 字段；未显式传入时默认构造 `gofork.New(runner)`，保持既有调用方兼容。

### 2.2 编译型 Go 工具包装器（`.work/bridge/toolexec`）

- 源码由可单测的 `internal/toolchain/toolexec.go` 与极薄入口 `cmd/tynel-toolexec/main.go` 组成，由 `toolchain.BuildForkOverlay`（即 `./tools/toolchain/build-fork` / `./bridge/go/build`）与 `.work/bridge/compile` 同步构筑，并将 `toolexecSHA256` 写入 `.work/bridge/stamp.json`；
- 包装器接收 `go build -toolexec` 传入的 `<toolPath> <args...>`，按以下规则路由：
  1. 若设置 `TYNEL_TOOL_ROOT`，先对 `<toolPath>` 执行词法与符号链接真实路径双重根内边界检查；越界立即以 `toolchain.path-escape`（退出 `4`）拒绝；
  2. 根据 `filepath.Base(toolPath)` 进行显式白名单分派：
     - `compile`：必须设置 `TYNEL_COMPILE`（缺失报 `toolexec.missing-compile`，退出 `4`），并校验其位于 `TYNEL_TOOL_ROOT` 内且为可执行普通文件，随后转交修改版编译器；
     - `link`、`asm`、`cgo`、`pack`、`vet`、`buildid`、`covdata`、`cover`、`fix`、`preprofile`、`pprof`、`trace`、`addr2line`、`nm`、`objdump`：若设置 `TYNEL_TOOL_SDK`，校验 `<toolPath>` 位于 `<TYNEL_TOOL_SDK>/pkg/tool/` 下（越界报 `toolchain.path-escape`，退出 `4`），并确认其为可执行普通文件后原样转交；
     - 其余任何未知或非白名单工具名：以 `toolexec.disallowed-tool`（退出 `4`）拒绝；
  3. 若设置 `TYNEL_TOOL_TRACE`，追加写入一条 JSONL 路由记录（`tool`、`requested`、`resolved`、`importPath`）；
  4. 在 Unix 平台使用 `syscall.Exec` 直接替换为目标工具进程，零额外子进程开销且原样传递退出状态与标准流；
- 移除原 `/bin/sh` 包装脚本 `bridge/go/toolexec`，同步更新 `bridge/go/run`、`bridge/go/check`、`internal/release`、`tools/release` 与 `tools/test`。

### 2.3 `tynel-toolchain/1` 快照与 CLI 统一展示

- `internal/toolchain/snapshot.go` 提供 `BuildSnapshot(root)` 与 `EncodeSnapshot(root)`，输出确定性 JSON（schema `1`，不含机器绝对路径与构筑时间戳）：
  - `schemaVersion`: `1`
  - `version`: `"tynel-toolchain/1"`
  - `target`: `"darwin/arm64"`，`deferredTargets`: `["windows/amd64"]`
  - `backend`: `"gofork"`，`buildMode`: 取自 `.work/bridge/stamp.json`（缺失时为 `"unbuilt"`）
  - `upstreamGo`（`version`、`sourceTag`、`sourceCommit`、`license`）与 `frontend`（`name`、`version`、`commit`、`license`）
  - `fork`（`manifest`、`patchSetSha256`、`buildTags`、`patches[]`、`overlays[]`）
  - `runtime`（`supportDir`、`runtimeDir`、`sha256`、`abi`）
  - `stdlib`（`version`、`digest`、`nativeABI`、`nativeDigest`）
  - `tools`（逻辑路由：`go`、`compile`、`link`、`asm`、`toolexec`）
- 命令行：
  - `tynel dump toolchain` 输出上述 JSON（无源文件参数；多余参数退出 `2`，不在项目内退出 `4`），并与 `internal/toolchain/testdata/toolchain.golden.json` 保持黄金快照一致；
  - `tynel version` 展示 `tynel-toolchain/1`、构建模式、补丁集摘要与运行时摘要；
  - `tynel toolchain` 展示 `tynel-toolchain/1`、构建模式、补丁集摘要、运行时摘要，以及 `go`、`compile`、`link`、`asm` 与 Fork 路由（`fork-compile`、`toolexec`）。

### 2.4 `build.Identity` v3 与 `release.json` v3

- `internal/build/identity.go` 将 `IdentitySchemaVersion` 升至 `3`，在 `build.Toolchain` 增加 `toolchainVersion`、`buildMode`、`patchSetSha256`、`runtimeSha256`（保留既有字段），并在 `build.Record.Toolchain` 与 `build.Record.Tools` 中显式写出工具链版本、构建模式、补丁集/运行时摘要及 `link`、`asm` 路由；
- `internal/release/release.go` 将 `CurrentSchemaVersion` 升至 `3`：
  - `RequiredFiles` 以 `.work/bridge/toolexec` 替代 `bridge/go/toolexec`；
  - `Manifest` 新增必填 `toolchain` 节（`version`、`buildMode`、`upstreamGo`、`upstreamCommit`、`patchSetSha256`、`runtimeSha256`、`compilerSha256`、`toolexecSha256`）；
  - 拒绝 v1 / v2 旧清单（`release.invalid`，退出 `4`）；
  - `Verify(root)` 核对清单文件与标准库摘要后，交叉复核 `m.Toolchain` 与密封目录内的 `go.lock.json`、`manifest.json`、`stamp.json`、`compile`、`toolexec` 及 `toolchain.RuntimeHash(root)`；任何字段或摘要不一致均按 `release.toolchain-mismatch`（类别 `Environment`、阶段 `toolchain`、退出 `4`）拒绝；
- `tools/release/main.go` 打包 `.work/bridge/toolexec`、填充 `manifest.Toolchain`，并在 `smoke()` 中额外核对包内 `bin/tynel dump toolchain` 输出与发行清单一致；`tools/clean-build` 同步校验 `release.json` v3 `toolchain` 字段与 `go`/`compiler`/`link`/`asm`/`toolexec` 路由。

## 3. 验收标准

### 正向验收

1. `./tools/toolchain/build-fork --verify-patches && ./tools/toolchain/build-fork && ./tools/toolchain/build-fork --test-fork` 通过，同时产出 `.work/bridge/compile`、`.work/bridge/toolexec` 与含 `toolexecSHA256` 的 `.work/bridge/stamp.json`；
2. `./bridge/go/check` 全部 26 项独立 NIR 后端夹具经编译型 `.work/bridge/toolexec` 全部通过，仓库内不再存在 `/bin/sh` 包装脚本 `bridge/go/toolexec`；
3. `./bin/tynel dump toolchain` 输出与黄金快照 `internal/toolchain/testdata/toolchain.golden.json` 逐字节一致，且与 `./bin/tynel version`、`./bin/tynel toolchain`、`build.Record` 及 `release.json` v3 中的 `tynel-toolchain/1`、`buildMode`、`patchSetSha256`、`runtimeSha256` 完全一致；
4. `./tools/test` 全量 Go 测试包与 Fork 内部包单测全部通过，涵盖 `compiler/backend`、`internal/backend/gofork`、`internal/toolchain`（含 `toolexec` 路由与黄金快照）、`internal/build`（`Identity` v3 与假后端解耦测试）、`internal/release`（v3 校验）、`internal/archtest`、`cmd/tynel` 及全部 `runtime/...`、`tests/...`；
5. `./tools/package` 组装发行包、搬移至含空格和中文的目录并通过 `--verify`，在搬移目录中编译运行 `examples/add.ts`、`examples/stdlib/main.ts` 并验证 `dump toolchain` 与构建记录中的 `go`/`compiler`/`link`/`asm`/`toolexec` 全部落在搬移目录内；
6. 宿主 Go、`.work/toolchain/go1.27.3-sdk-darwin-arm64` 与 `.work/toolchain/go1.27.3-src` 全程未被改动。

### 负向验收

1. 向编译型 `.work/bridge/toolexec` 传入根外工具路径、符号链接逃逸路径或根外 `TYNEL_COMPILE` 时，明确以 `toolchain.path-escape`（退出 `4`）拒绝；传入非白名单工具名（如 `/bin/sh`）以 `toolexec.disallowed-tool`（退出 `4`）拒绝；
2. 篡改发行目录 `release.json` 中的 `toolchain.patchSetSha256`、`toolchain.runtimeSha256`、`toolchain.version` 或 `toolchain.buildMode` 时，`./tools/package --verify` 与包内 `./bin/tynel build` 均立即以 `release.toolchain-mismatch`（退出 `4`）拒绝；旧版 v1/v2 `release.json` 按 `release.invalid`（退出 `4`）拒绝；
3. `tynel dump toolchain extra` 以用法错误退出 `2`；在非项目目录执行 `tynel dump toolchain` 以环境缺失退出 `4`；
4. `internal/archtest` 拦截 `compiler/backend` 反向导入 `internal/`、`compiler/{frontend,lower,nir,...}` 导入 `compiler/backend` 或 `internal/backend/...`，以及 `internal/build` 直接构造 Go `-toolexec` 细节。
