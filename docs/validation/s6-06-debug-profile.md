# S6.6 验收记录：调试信息、符号检查与性能分析（`--debug`、`--profile`、`tynel debug`、`tynel profile`）

> 实际验证时间：2026-11-28（Asia/Shanghai）
> 关联规格：[S6.6 实施规格](../specs/s6-06-debug-profile/spec.md) · [任务清单](../specs/s6-06-debug-profile/tasks.md) · [Stage 6 实施计划](../plans/stage-6.md) · [ADR 0004](../decisions/0004-go-toolchain-fork-boundary.md) · [ADR 0005](../decisions/0005-developer-tooling-and-package-boundary.md)

## 1. 验证环境与代码身份

- 宿主机：`darwin/arm64`（macOS，Apple Silicon）
- 工具链：隔离 Go SDK `go version go1.27.3 darwin/arm64`，`tynel-toolchain/1`（`overlay` 模式），前端 `microsoft/typescript-go` `typescript/v7.0.2`（提交 `2bd066d8…`）
- 基线提交：`22be862`（S6.5 基线，含本次 S6.6 工作区全部改动）

## 2. 关键实现摘要

1. **Go Fork Overlay 调试与按需采样包装**（`toolchain/go/overlay/cmd/compile/internal/tynel/`）：
   - `types.go` 通过包外局部符号 `paramSymbol`（`irNewLocalSym`）在 `signature` 上保留真实 TypeScript 形参名与声明位置，同时保持空/占位名 `_` 回退为 `nil` 且不破坏 `tynel_test.go` 隔离约束；
   - `inject.go` 在固定支持作用域存在 `tynelProfBegin`/`tynelProfEnd` 时自动包裹入口（包括把用户 `main` 迁至 `_tynel_entry_main` 并生成 `main` 包装），未启用采样时零额外 IR 节点。
2. **分层按需采样与可控退出钩子**（`runtime/` 与 `bridge/go/support/`）：
   - 在 `runtime/tynelrt/error.go` 新增零默认开销的 `RegisterExitHook`/`RunExitHooks`，并接入 `DataError`、`runtime/process.Exit` 与 `runtime/testrt` 退出前收尾路径；
   - 新增可独立测试包 `runtime/prof`（CPU 与堆内存 `MemProfileRate=1` 原子 `.pprof` 写出及 `prof_test.go`）与条件编译文件 `bridge/go/support/prof_{cpu,mem}.go`；默认 `support.go` 不导入 `runtime/prof` 或 `runtime/pprof`，并同步重建 Go Fork 与更新 `tools/toolchain` 快照中唯一变更的 `runtime.sha256`。
3. **后端身份隔离与纯 Go 分析/调试器**（`compiler/backend`、`internal/build`、`internal/backend/gofork`、`internal/debuginfo`、`internal/profile`、`cmd/tynel`）：
   - `build.Identity` v4 `Config` 新增 `Debug` 与 `Profile`（`omitempty`），`internal/backend/gofork` 在 `--debug` 下传递 `-gcflags=all=-N -l` 与 `-tags tyneldebug`，在 `--profile=<mode>` 下传递 `-tags tynelprof tynelprof_<mode>`；
   - 新增零第三方依赖的 `internal/debuginfo`（Mach-O / ELF / PE + DWARF + `gosym` + `buildinfo`、`inspect`/`lines`/`stack`/`dap`）与 `internal/profile`（gzip/protobuf `.pprof` 解码、函数/源码行扁平与累计热点归因），交付 `tynel debug`、`tynel profile` 及 `build`/`run`/`build-ir` 的 `--debug`/`--profile`/`--profile-out` 参数，并在 `internal/archtest` 与 `tests/native` 收紧架构及默认构建符号守卫。

## 3. 执行命令与实测结果

```zsh
# 重新构建 Go Fork 并执行 Fork 内部包单元测试（含新增 paramSymbol 测试）
./tools/toolchain/build-fork --test-fork

# 运行全量 44 个 Go 测试包（含 runtime/prof、internal/debuginfo、internal/profile、internal/archtest、tests/native 与 cmd/tynel E2E）
./tools/test

# 运行 26 项 Go 桥接回归、TypeScript 前端回归并构建最新 bin/tynel
./bridge/go/check
./bridge/tsgo/check
./tools/build
```

实测结果：

| 检查项 | 实际结果 | 备注 |
| --- | --- | --- |
| `./tools/toolchain/build-fork --test-fork` | PASS（9/9） | 新增 `TestSignaturePreservesParamSymbolsAndBlankFallback` |
| 全量 Go 测试（`./tools/test`） | PASS（44/44 个包） | 新增 `runtime/prof`、`internal/debuginfo`、`internal/profile`，含 `archtest` 与默认构建 `go tool nm` 零 `pprof` 检查 |
| `./bridge/go/check` | PASS（26/26） | 无回归 |
| `./bridge/tsgo/check` | PASS（全部通过） | 无回归 |
| `./tools/build` | PASS（退出 `0`） | 生成 `bin/tynel` |

### 实机 CLI 端到端烟测

```zsh
# 使用 ./bin/tynel 对临时项目运行 build --debug、debug inspect/lines/stack、run --profile=cpu 与 profile 归因验证
SMOKE=.work/validation/s6-06-smoke
rm -rf "$SMOKE" && mkdir -p "$SMOKE/src" "$SMOKE/out"
# ...写入 tynel.json 与含 computeHot(limitMs, scale) 的 src/main.ts...
./bin/tynel build --root "$SMOKE" --debug -o "$SMOKE/out/app-debug"
./bin/tynel debug inspect "$SMOKE/out/app-debug" --require-debug
./bin/tynel debug lines "$SMOKE/out/app-debug" --file src/main.ts | head -n 5
./bin/tynel debug stack "$SMOKE/out/app-debug" 'main.m0$computeHot+0x0'
./bin/tynel run --root "$SMOKE" --profile=cpu --profile-out "$SMOKE/out/cpu.pprof"
./bin/tynel profile "$SMOKE/out/cpu.pprof" --user-only --top 5
rm -rf "$SMOKE"
```

实测摘要：`--debug` 产物为 `macho/arm64`（`DWARF=true，pprof 符号=false`），`tynel debug inspect --require-debug` 准确列出 `computeHot (main.m0$computeHot) src/main.ts:3`、形参 `limitMs:float64@L3` / `scale:float64@L3` 与局部变量 `i` / `start` / `total`；`tynel debug stack` 将 `main.m0$computeHot+0x0` 精确还原为 `0x1000b8d50 computeHot (main.m0$computeHot) src/main.ts:3 [user]`；`tynel run --profile=cpu` 采集 `5` 个 CPU 样本并由 `tynel profile` 归因至 `computeHot` 与 `src/main.ts:7`。

## 4. 覆盖的正向与负向矩阵

- **正向覆盖**：默认、`--debug`、`--profile=cpu`、`--profile=mem` 四模式构建身份与缓存标签互不碰撞；`--debug` 产物在 `debug inspect --require-debug`、`debug lines` 与 `debug stack` 中保留真实 `.ts` 相对路径（无宿主绝对路径泄漏）、形参名与局部变量；`tynel debug dap` 端到端 stdio 会话覆盖 `initialize` → `launch` → `setBreakpoints` → `configurationDone` → `threads` → `stackTrace` → `scopes` → `variables`（读取真实形参）→ `continue`（输出 `42` 并退出 `0`）→ `disconnect`；`--profile=cpu` 命中计算热点 `computeHot`，`--profile=mem` 捕获 `alloc_space` 并命中 `allocHot`；默认产物符号表零 `runtime/pprof` 与 `tynel/runtime/prof` 且维持 Mach-O 动态库白名单与零 `src/runtime` 补丁。
- **负向覆盖**：非 `--debug` 产物执行 `debug inspect --require-debug` 与 `debug dap launch` 被安全拒绝（`debug.not-debug-build`，退出 `1`）；无 DWARF 二进制（`go build -ldflags=-w`）报 `debug.no-dwarf`（退出 `1`）；损坏/非二进制文件报 `debug.invalid-binary`（退出 `1`）；缺失 `--debugger` 报 `debug.debugger-missing`（退出 `4`）；缺失文件报 `file-unreadable`（退出 `4`）；损坏或截断 `.pprof` 报 `profile.invalid`（退出 `1`）；未知 `--sample` 报 `profile.unknown-sample`（退出 `1`）；非法 `--profile=gpu`、`check --debug`、单用 `--profile-out` 等误用按退出 `2` 拒绝。

## 5. 后续衔接

- Stage 6 工具链前六个工作包（`S6.1`–`S6.6`）已全部落地并验证通过；
- 下一也是最后一个阶段工作包为 **S6.7：分层跨平台交叉构建与 Stage 6 综合验收**。
