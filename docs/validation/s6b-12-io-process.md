# S6B.12 验证报告：`@tynel/io` 输入与 `@tynel/process` 完整化

> 日期：2026-11-30
> 关联规格：[S6B.12 规格说明](../specs/s6b-12-io-process/spec.md)、[Stage 6B 实施计划](../plans/stage-6b.md)

## 1. 交付摘要

- **`@tynel/io` 扩展**（[`compiler/stdlib/declarations/io.d.ts`](../../compiler/stdlib/declarations/io.d.ts)、[`runtime/io/io.go`](../../runtime/io/io.go)）：新增 `TypeOnly` 类型 `IoResult<T>` 及 3 项标准输入原语（`readStdinAll`、`readStdinLine`、`readStdinBytes`，共 `8` 项导出），单次全量读取具 64 MiB 保护上限，`readStdinLine` 精确剥离 `\r\n` / `\n` 并在 EOF 返回 `eof: true`。
- **`@tynel/process` 扩展**（[`compiler/stdlib/declarations/process.d.ts`](../../compiler/stdlib/declarations/process.d.ts)、[`runtime/process/process.go`](../../runtime/process/process.go)）：新增 `ProcessResult<T>`、`ExecOptions`、`ExecResult` 及 5 项原语（`args`、`getEnv`、`envKeys`、`cwd`、`exec`，共 `11` 项导出）。`args()` 返回隔离副本；`getEnv` 精确区分未设置（`undefined`）与空串（`""`）；`envKeys()` 去重升序；`exec` 支持自定义 `cwd`、`env`、`clearEnv`、`stdin` 与毫秒超时终止（非法 `timeoutMs` 退出 `6`）。
- **Native ABI v1 零破坏扩充**：从 `188` 项增至 **`196`** 项（`direct=114`、`object=39`、`collection=37`、`jsonFactory=6`），刷新 `native-abi-v1.json`、`stdlib-v1.json` 与 `toolchain.golden.json`。
- **Go Fork 后端**：在 `toolchain/go/overlay/cmd/compile/internal/tynel/{natives.go,lower.go}` 新增 `optionalStringNativeHelper`（为 `getEnv` 构造 `string | undefined` 联合）及 `io`/`process` 对象包装器。

## 2. 实测验证结果

| 验证项 | 命令 | 结果 |
| --- | --- | --- |
| 运行时单测 | `go test -count=1 ./runtime/...` | **14/14 包通过**（含 `runtime/io` 与 `runtime/process` 新增 stdin/env/cwd/exec/超时单测） |
| 四目标交叉编译 | `GOOS={darwin,linux,windows} GOARCH={arm64,amd64} CGO_ENABLED=0 go build ./runtime/io ./runtime/process` | **4/4 目标通过**（`darwin/arm64`、`linux/arm64`、`linux/amd64`、`windows/amd64`） |
| Go Fork 内部单测 | `./tools/toolchain/build-fork && ./tools/toolchain/build-fork --test-fork` | **9/9 通过**（含 `196` 项 Native ABI 完备性与互斥断言） |
| 全仓 Go 测试套件 | `go test -count=1 ./compiler/... ./internal/... ./runtime/... ./cmd/... ./tests/...` | **46/46 包通过**（含 `tests/source/testdata/io-process.ts`、负向 `process-print-cwd.ts`/`process-bad-exec.ts`） |
| 管道 stdin + 激进 GC 压测 | `go test -count=1 ./tests/source -run TestGCVisibleIoProcess` | **通过**（`GOGC=1 GOMAXPROCS=1` 管道多行 UTF-8 + 原始字节 + `exec` 压测确定性输出 `270`） |
| 前端桥接门禁 | `./bridge/tsgo/check` | **全部通过** |
| 后端桥接门禁 | `./bridge/go/check` | **26/26 通过** |
| 格式与空白检查 | `git diff --check` | **0 问题** |

## 3. 架构红线核查

- 零 `any`、零反射、零 `unsafe`、零上游 Go `src/runtime` / `cmd/link` / `cmd/asm` 补丁、零业务 `.go` 源码生成。
- `node` 未安装在当前宿主机，`TestNodeReference` 按既有规则跳过，已同步更新 `tests/source/reference.json` 与 `tests/source/source_test.go` 中的 Node 22 `@tynel/io` 与 `@tynel/process` ESM 映射桩。
