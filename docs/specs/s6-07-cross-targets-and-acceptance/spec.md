# 规格：分层跨平台交叉构建与 Stage 6 综合验收（S6.7）

> 状态：实施中（2026-11-28）
> 关联：[Stage 6 实施计划](../../plans/stage-6.md)、[ADR 0005](../../decisions/0005-developer-tooling-and-package-boundary.md)、[ADR 0001](../../decisions/0001-target-darwin-arm64.md)、[ROADMAP.md](../../../ROADMAP.md)

## 1. 目标与边界

本规格确立 Stage 6 的最后一个工作包 S6.7：完成 `runtime/` 跨平台兼容性拆分与审计、在锁文件与编译器契约中落地诚实的两级目标矩阵（Tier 1 与 Tier 2）、解禁四目标纯 Go `CGO_ENABLED=0` 交叉构建与 `tynel dump targets` 契约输出、补齐工具链参考与跨平台边界文档，并完成包含新用户全流程回归、`clean-build` 与 `independent-run` 在内的 Stage 6 综合验收。

边界约束：

- 保持零第三方依赖（`go.mod` 为空依赖）、零上游 Go `src/runtime` / `cmd/link` / `cmd/asm` 补丁、默认构建零 `runtime/pprof` 开销与符号；
- 诚实区分 Tier 1 与 Tier 2：在未具备真实 Linux 或 Windows 运行环境前，Tier 2 目标只能标注 `cross-compile-verified`，绝不宣称实机运行通过；
- 不在本工作包引入新的 TypeScript 语法特性、npm/`node_modules` 或 Stage 7 自举目标。

## 2. 分层目标平台契约

单一真相源位于零依赖包 `compiler/natives` 与仓库锁文件 `tools/toolchain/go.lock.json`（保持 `schemaVersion: 2` 向后兼容）：

| 目标 | 层级 | 验证状态 | 产物格式 | `cgoEnabled` | `hostRunnable` |
| --- | --- | --- | --- | --- | --- |
| `darwin/arm64` | Tier 1 | `compile-and-run-verified` | `macho` | `"0"` | `true`（宿主为 `darwin/arm64` 时） |
| `linux/arm64` | Tier 2 | `cross-compile-verified` | `elf` | `"0"` | `false` |
| `linux/amd64` | Tier 2 | `cross-compile-verified` | `elf` | `"0"` | `false` |
| `windows/amd64` | Tier 2 | `cross-compile-verified` | `pe32+` | `"0"` | `false` |

规则：

1. `compiler/natives` 的 `Binding.Targets` 与 `compiler/stdlib` 导出清单覆盖全部 4 个已登记目标；`Snapshot.Target` 继续指向默认主目标 `darwin/arm64`。
2. `tynel dump targets` 输出确定性 JSON 快照（`schemaVersion: 1`），列出 `toolchainVersion`、`host`、`primary`、`targets`（含 `name`、`goos`、`goarch`、`tier`、`status`、`binaryFormat`、`cgoEnabled`、`hostRunnable`、`note`）及清空后的 `deferred` 数组，不含宿主绝对路径与时间戳。
3. `tynel dump toolchain` 与 `tools/toolchain/go.lock.json` 保持 `schemaVersion` 兼容；`toolchain` 快照额外附带 `supportedTargets` 与清空后的 `deferredTargets: []`。

## 3. `runtime/fs` 跨平台错误分类与 11 包兼容性

1. 将 `runtime/fs/fs.go` 中对 POSIX `syscall.Errno`（含 `syscall.ENOTEMPTY`）的直接分支拆分为构建标签隔离实现：
   - `runtime/fs/errno_unix.go`（`//go:build unix`）：映射 POSIX `ENOENT`/`EEXIST`/`EACCES`/`EPERM`/`EISDIR`/`ENOTDIR`/`ENOTEMPTY`/`EINVAL`；
   - `runtime/fs/errno_windows_map.go`（无构建标签，可在 macOS 宿主直接单测）：映射 Win32 错误码（`2`/`3` → `ENOENT`，`5`/`32` → `EACCES`，`80`/`183` → `EEXIST`，`87`/`123`/`161` → `EINVAL`，`145` → `ENOTEMPTY`，`267` → `ENOTDIR`）；
   - `runtime/fs/errno_windows.go`（`//go:build windows`）：提取 `syscall.Errno` 并经 `classifyWindowsErrno` 与常规 POSIX 回退映射；
   - `runtime/fs/errno_other.go`（`//go:build !unix && !windows`）：回退交由 `fs.Err*` 与 `"EIO"` 处理。
2. 仓库内全部 11 个 `runtime/...` 包必须能在隔离 Go SDK 与 `CGO_ENABLED=0` 下针对全部 4 个目标执行 `go build ./runtime/...` 零错误通过。

## 4. 交叉构建透传与 CLI 诊断

1. 将 `Target` 从 CLI `build` / `run` / `build-ir` 透传至 `internal/build.Options` → `build.Identity.Config.Target` → `compiler/backend.Request.Target` → `internal/backend/gofork.Backend.Build`（切换受控环境的 `GOOS`/`GOARCH` 与强制 `CGO_ENABLED=0`，宿主 `go`/`compile`/`link`/`asm`/`toolexec` 工具保持运行在 `darwin/arm64` 宿主上）。
2. 目标合法性与可执行性分流：
   - `tynel build --target <t>` 与 `tynel build-ir --target <t>`：接受全部 Tier 1 与 Tier 2 已登记目标；未登记目标（如 `freebsd/amd64`）按 `diagnostic.Capability` / `target.unsupported` 退出 `3`，在检查/启动后端前终止；
   - `tynel run --target <t>`：仅接受 `hostRunnable == true` 的宿主目标；请求已登记的 Tier 2 非宿主目标按 `diagnostic.Capability` / `target.not-host-runnable` 退出 `3` 并提示改用 `tynel build --target <t>`；请求未登记目标按 `target.unsupported` 退出 `3`。

## 5. 验收门禁

1. 黄金快照：`native-abi-v1.json`、`stdlib-v1.json` 与 `toolchain.golden.json` 同步并全绿；
2. 11 个 `runtime/...` 包四目标 `CGO_ENABLED=0` 交叉编译全绿；
3. 同一覆盖多标准库模块的 TypeScript 程序在四目标下生成正确格式（Mach-O `arm64` / ELF `aarch64` / ELF `x86_64` / PE32+ `amd64`）、零 cgo 动态依赖（ELF 无 `DT_NEEDED`，Mach-O 仅 `libSystem.B.dylib` / `libresolv.9.dylib`）、带 `.ts` DWARF 源码信息与差异化构建身份；`darwin/arm64` 产物实机运行输出正确；
4. 新用户端到端闭环（`init` → `pkg` → `fmt` → `check` → `test` → `doc` → `lsp` → `debug` → `profile` → 四目标 `build`）全部通过；
5. `--test-fork`、`./tools/test`、`./bridge/go/check`、`./bridge/tsgo/check`、`./tools/build`、`./tools/clean-build` 与 `./tools/independent-run` 全部通过，并交付 `docs/reference/tooling.md`、`docs/reference/targets.md` 与 `docs/validation/stage-6-tooling.md`。
