# S7.1 验收记录：NIR Schema 5、内置 Error 与结构化异常展开

## 1. 交付摘要

- **NIR Schema 5（`compiler/nir`）**：将 `SchemaVersion` 升级至 `5`，保持 `FirstComposite = 8` 兼容既有 `v1`–`v4` 夹具，新增 `TypeKindError`、`OpNewError`、`OpThrow`、`OpTry`、`v1..v4 → v5` 迁移、终止路径分析与 `Verify` 规则，并补充 [error_test.go](../../compiler/nir/error_test.go)。
- **前端与中端（`bridge/tsgo/_adapter`、`compiler/frontend`、`compiler/capability`、`compiler/lower`）**：识别内置 `Error` 类型、`new Error(msg?)`、`err.{name,message,stack}`、`===`/`!==` 引用相等、`throw` 与 `try`/`catch`/`finally`；`catch (e)` 静态类型固定为 `Error`（拒绝显式 `any`/`unknown`），`throw` 非 `Error` 值按能力限制报 `cap.throw-non-error`（退出码 `3`）。
- **运行时与固定支持（`runtime/tynelrt/unwind.go`、`bridge/go/support/support.go`）**：实现堆分配 `Error`、未导出 `throwSignal` 私有哨兵、`ErrorRunTry`（支持 `finally` 覆盖与非 Tynel panic 透传）及顶层 `ErrorRunMain`（未捕获异常打印格式化堆栈至 `stderr` 并以退出码 `8` 终止，与数据错误退出码 `6` 及断言失败退出码 `7` 严格隔离）；同步在 `runtime/tynelrt/unwind_test.go` 补齐单元测试。
- **Go Fork 后端（`toolchain/go/overlay/cmd/compile/internal/tynel/`）**：新增 [errors.go](../../toolchain/go/overlay/cmd/compile/internal/tynel/errors.go) 实现闭包捕获链与跨 `try`/`catch`/`finally` 的 `return`/`break`/`continue`（含带标签外层循环）控制流调度；不含 `throw` 的程序保持零 `main` 包装开销并保留原有源码位置映射；在 [manifest.json](../../toolchain/go/patches/manifest.json) 登记新 overlay 文件，刷新 [go.lock.json](../../tools/toolchain/go.lock.json) 补丁集摘要（`3f89234a7010`）与 [toolchain.golden.json](../../internal/toolchain/testdata/toolchain.golden.json)。
- **架构红线复核**：零生成业务 `.go` 源码、零内置 JS 引擎、`typescript-go` 严格隔离在 `bridge/tsgo`、上游 Go `src/runtime` / `cmd/link` / `cmd/asm` 零补丁，既有 `tynel-stdlib/1`（12 个模块、196 项原生绑定）签名与回归保持 100% 兼容。

## 2. 验证矩阵

| 验证项 | 命令 | 结果 |
| --- | --- | --- |
| 编译器 18 包与内部 11 包单测 | `go test -count=1 ./compiler/... ./internal/...` | 通过（含 `internal/archtest` 零 `src/runtime` 补丁守卫与 `internal/toolchain` 金样本） |
| 运行时 14 包单测 | `go test -count=1 ./runtime/...` | 通过（含 `runtime/tynelrt` 7 项异常展开单元测试） |
| 四目标零 `cgo` 运行时交叉编译 | `GOOS=… GOARCH=… CGO_ENABLED=0 go build ./runtime/...` | `darwin/arm64`、`linux/arm64`、`linux/amd64`、`windows/amd64` 全部通过 |
| Go Fork 构筑与内部单测 | `./tools/toolchain/build-fork && ./tools/toolchain/build-fork --test-fork` | 通过（补丁集 `3f89234a7010`，`cmd/compile/internal/tynel` 9/9 单测通过） |
| Go 桥接夹具回归 | `./bridge/go/check` | 26/26 项全部通过 |
| 前端适配与 CLI 回归 | `./bridge/tsgo/check` | 全部通过（同步更新 `uncalled.ts` 使用未支持的 `class` 语法） |
| 原生边界与自举试金石回归 | `go test -p 1 -count=1 ./tests/native ./tests/bootstrap` | 全部通过（`nir_checker` 同步支持 NIR Schema `5`） |
| S7.1 端到端、负向、差分与 GC 压测 | `go test -v -count=1 -run TestS71 ./tests/source` | 5/5 组全部通过：内置 `Error` 与嵌套/跨 `finally` 控制流（含 Node.js 实时差分）、`Error.stack` 与未捕获退出码 `8`、数组越界数据错误退出码 `6` 不被 `try/catch` 捕获、`cap.throw-non-error` 与 `catch (e: any/unknown)` 拒绝、`GOGC=1 GOMAXPROCS=1` 200 轮压测 |
| CLI 构建身份与源码位置回归 | `go test -p 1 -count=1 -run 'TestBuildIdentityTracksDependencyChanges\|TestSourcePosInObjdumpSingleMultiGenericAndReplay' ./cmd/tynel` | 通过 |

## 3. 遗留与后续边界

- `S7.1` 刻意不包含自定义 `Error` 子类、`instanceof`、`class`、`async`/`await` 或跨协程异常传播；这些能力按 [Stage 7 计划](../plans/stage-7.md) 与 [ROADMAP](../../ROADMAP.md) 顺延至 `S7.2`–`S8`。
- `runtime/tynelrt/unwind.go` 直接归属核心适配包 `runtime/tynelrt`（复用受控退出钩子与 `stderrWriter`），未新增多余顶层运行包，保持发行清单与依赖图简洁。
