# S6.6 实施规格：调试信息、符号检查与性能分析（`--debug`、`--profile`、`tynel debug`、`tynel profile`）

> 状态：已实现并验证（2026-11-28）
> 关联：[Stage 6 计划](../../plans/stage-6.md)、[ADR 0004](../../decisions/0004-go-toolchain-fork-boundary.md)、[ADR 0005](../../decisions/0005-developer-tooling-and-package-boundary.md)、[任务清单](./tasks.md)、[S6.6 验收记录](../../validation/s6-06-debug-profile.md)、[构建身份](../../reference/build-identity.md)、[CLI 参考](../../reference/cli.md)

## 1. 背景与目标

Stage 5（`S5.3`）已经把 NIR 源码位置写入 Go `src.PosBase` / `src.XPos` 与 `fn.Endlineno`，但在进入 S6.6 之前，工具链仍缺少面向开发者的调试与性能剖析闭环：`internal/backend/gofork` 无法受控打开 `--debug`（禁止内联/优化并保留完整 DWARF 局部与参数调试信息），也无法按需注入零默认开销的性能采样；同时仓库缺少基于标准二进制调试段（Mach-O / ELF / PE + DWARF）与 `.pprof` 的 `tynel debug` 与 `tynel profile` 命令。

S6.6 在严守 [ADR 0004](../../decisions/0004-go-toolchain-fork-boundary.md) 与 [ADR 0005](../../decisions/0005-developer-tooling-and-package-boundary.md) 红线的前提下交付完整调试与性能分析工具链：

1. **零上游 `src/runtime` 补丁、零默认构建开销**：默认构建不传递 `-N -l`、不链接 `runtime/prof` 或 `runtime/pprof`、保持既有 Mach-O 动态库白名单；
2. **受控 `--debug` 与 `--profile` 构建模式**：将其纳入 `build.Identity` v4 `Config` 与 `ArtifactSHA256`，确保默认、`--debug`、`--profile=cpu` 与 `--profile=mem` 四种产物与 Go 缓存标签严格隔离；
3. **纯 Go 零第三方依赖产物与样本解析**：新增 `internal/debuginfo` 与 `internal/profile` 两个内部包，分别交付 `tynel debug inspect|lines|stack|dap` 与 `tynel profile <file.pprof>`。

## 2. 后端与运行时分层设计

| 构建模式 | Go 编译器 / 构建参数 | 运行时与支持入口 | 产物身份隔离 |
| --- | --- | --- | --- |
| 默认构建 | 不加 `-gcflags`，`-tags "tynelapp tynel_<artifactSha256>"` | 仅 `bridge/go/support/support.go`，零 `runtime/prof` / `runtime/pprof` 符号 | `config.debug` 与 `config.profile` 省略 |
| `--debug` | `-gcflags=all=-N -l`，`-tags "tynelapp tyneldebug tynel_<artifactSha256>"` | 无额外运行时采样注入；Go Fork `signature` 保留 TS 形参名与声明行 | `config.debug: true` 进入 `Identity` |
| `--profile=cpu\|mem` | `-tags "tynelapp tynelprof tynelprof_<mode> tynel_<artifactSha256>"` | 按需链接 `bridge/go/support/prof_<mode>.go` 与 `runtime/prof`，入口包装自动启停采样并在退出钩子落盘 | `config.profile: "cpu"\|"mem"` 进入 `Identity` |

关键边界守卫：

- `toolchain/go/overlay/cmd/compile/internal/tynel/types.go`：仅在 `p.Name != "" && p.Name != "_"` 时使用 `irNewLocalSym(p.Name)` 标注 `types.Field.Sym`，不写入包全局符号表且不影响 Go `types.Identical` 对 `TFUNC` 的相等判定；
- `toolchain/go/overlay/cmd/compile/internal/tynel/inject.go`：仅当固定支持作用域同时存在 `tynelProfBegin` 与 `tynelProfEnd` 时生成采样入口包装（仅存在其一则返回明确桥接错误）；默认与仅 `--debug` 构建完全保持零额外 IR 节点；
- `runtime/tynelrt`、`runtime/process` 与 `runtime/testrt`：通过纯 Go `tynelrt.RegisterExitHook` / `RunExitHooks` 确保即使程序经 `process.exit()`、运行时数据错误（退出 `6`）或测试断言失败（退出 `7`）提前结束，也能正常刷新写出 `.pprof`；正常未启用采样时钩子列表为空；
- `internal/archtest`：继续守卫 `TestNoUpstreamRuntimePatches`、`TestRuntimePackagesStayIsolated`（涵盖 `runtime/prof`）、`compiler/*` 不得导入 `internal/debuginfo` 或 `internal/profile`，以及 `bridge/go/support/support.go` 不得直接导入 `runtime/prof` 或 `runtime/pprof`。

## 3. CLI 接口与退出状态契约

1. **`build` / `run` / `build-ir` 扩展选项**：
   - `build` 与 `build-ir` 接受 `--debug` 与 `--profile=cpu|mem`（或 `--profile <模式>`）；
   - `run` 额外接受 `--profile-out <路径>`（注入 `TYNEL_PROFILE_OUT` 环境变量至被运行进程）；未配合 `--profile` 单传 `--profile-out` 或传入未知采样模式（如 `--profile=gpu`）按用法错误退出 `2`；
   - `check` 与 `dump` 不接受 `--debug`、`--profile`、`--profile-out`，按用法错误退出 `2`。
2. **`tynel debug` 子命令**：
   - `tynel debug inspect <产物> [--all] [--require-debug] [--debugger <路径>] [--json]`：检查二进制格式、架构、是否启用 `--debug`（`buildinfo` 与 DWARF 校验）、动态库列表、`runtime/pprof` 符号存在性及 DWARF 函数/形参/局部变量表；非 `--debug` 产物默认给出告警，带 `--require-debug` 时以 `debug.not-debug-build` 退出 `1`；缺失 `--debugger` 时以 `debug.debugger-missing` 退出 `4`；
   - `tynel debug lines <产物> [--file <路径>] [--all] [--json]`：输出 DWARF `.debug_line` 地址到 `.ts` 源码文件路径与行号映射表；
   - `tynel debug stack <产物> [<pc|symbol+off>...] [--input <文件>] [--base <hex>] [--json]`：把十六进制地址、`symbol+0xoff` 或原始 Go/Tynel 崩溃调用栈还原为 Tynel 函数名与 `.ts` 文件行号（支持 ASLR 基址 `--base` 校正）；
   - `tynel debug dap [--debugger <路径>]`：启动标准 `Content-Length` stdio DAP 服务端，支持 `initialize`、`launch`、`setBreakpoints`、`setFunctionBreakpoints`、`configurationDone`、`threads`、`stackTrace`、`scopes`、`variables`、`continue`、`terminate`、`disconnect`。
3. **`tynel profile` 子命令**：
   - `tynel profile <file.pprof> [--sample <类型>] [--top <N>] [--binary <产物>] [--user-only] [--lines] [--json]`：纯 Go 解码 gzip/protobuf `.pprof` 文件，按函数与 `.ts` 源码行统计 `Flat` / `Cum` / 占比与归类（`user` / `runtime` / `go-runtime`）；空文件或畸形 protobuf 按 `profile.invalid` 退出 `1`，未知样本类型按 `profile.unknown-sample` 退出 `1`，文件不存在按 `profile.file-unreadable` 退出 `4`。

## 4. 验收标准

### 正向验收

1. `--debug`、`--profile=cpu`、`--profile=mem` 与默认构建拥有互不相同的 `Identity.Hash`、`Identity.ArtifactSHA256`、`Tools.BuildTag` 与二进制哈希；
2. `--debug` 产物经 `tynel debug inspect --require-debug --json` 与 `tynel debug lines` 验证包含真实 `.ts` 相对路径、函数名、形参名与局部变量，无宿主绝对路径泄漏；`tynel debug stack` 精确还原真实 PC 与符号偏移至 `.ts` 行号；`tynel debug dap` 端到端会话成功断点/查栈/查变量/运行退出；
3. `--profile=cpu` 与 `--profile=mem` 对真实计算与堆分配样本产出非空 `.pprof` 文件并由 `tynel profile --json` 准确归因至热点 Tynel 函数与 `.ts` 源码行；
4. 默认构建 `go tool nm` 不含 `runtime/pprof` 与 `tynel/runtime/prof` 符号，Mach-O 动态库白名单与 `internal/archtest` 全部绿灯。

### 负向验收

1. 损坏二进制返回 `debug.invalid-binary`（退出 `1`）；无 DWARF 剥离二进制返回 `debug.no-dwarf`（退出 `1`）；`--require-debug` 拒绝默认优化产物（`debug.not-debug-build`，退出 `1`）；缺失 `--debugger` 返回 `debug.debugger-missing`（退出 `4`）；缺失二进制返回 `debug.file-unreadable`（退出 `4`）；
2. 非法 `.pprof` / 截断文件返回 `profile.invalid`（退出 `1`）；未知 `--sample` 返回 `profile.unknown-sample`（退出 `1`）；非法 `--profile=gpu` 或单用 `--profile-out` 返回用法错误（退出 `2`）。
