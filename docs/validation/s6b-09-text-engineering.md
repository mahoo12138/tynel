# S6B.9 验证报告：`@tynel/text` 工程化与 UTF-8 桥接

- 日期：2026-11-30
- 对应计划：[Stage 6B 实施计划](../plans/stage-6b.md) `S6B.9`
- 对应规格：[S6B.9 规格说明](../specs/s6b-09-text-engineering/spec.md)、[S6B.9 任务清单](../specs/s6b-09-text-engineering/tasks.md)
- 基线提交：`2085267`（`S6B.8`）

## 1. 交付摘要

1. **标准库与类型契约（零破坏兼容）**：
   - `@tynel/text` 导出由 `21` 项扩展至 **`46` 项**（`2` 项类型 `TextResult<T>`、`StringBuilder` + `44` 项函数，保留原有 `21` 项函数签名不变）。
   - `tynel-native-abi/1` 绑定总数由 `132` 项扩展至 **`155` 项**（`direct=95`、`object=23`、`collection=37`），已刷新黄金快照 `compiler/stdlib/testdata/stdlib-v1.json` 与 `compiler/natives/testdata/native-abi-v1.json`。
   - `StringBuilder` 采用 `TypeOnly` 私有 `unique symbol` 品牌接口，在前端事实提取、NIR 类型系统、能力检查、降低器、合并器与 Go Fork 中端均作为独立 monomorphic 指针类型（`*tynelStringBuilder`）处理，支持 `===` / `!==` 引用身份比较，拒绝 `{}` 伪造（TS2741）、`console.log(sb)`（`cap.bad-console-call`）及方法语法（TS2339）。
2. **23 项新增原生绑定**：
   - 数值/布尔格式化与解析（4）：`formatNumber`、`formatBool`、`parseNumber`、`parseIntRadix`；
   - 工程字符串算法（9）：`split`、`splitN`、`join`、`replace`、`replaceAll`、`toLowerCase`、`toUpperCase`、`padStart`、`padEnd`；
   - 可变字符串构造器（7）：`sbNew`、`sbWithCapacity`、`sbAppend`、`sbAppendChar`、`sbLen`、`sbClear`、`sbToString`；
   - UTF-8 / UTF-16 偏移桥接（3）：`utf8ByteLen`、`utf8OffsetToUtf16`、`utf16OffsetToUtf8`。
3. **运行时与 Go Fork 后端**：
   - 新增 `runtime/text/engineering.go`，零 `any`、零反射、零 `unsafe`、零 `src/runtime` 补丁；`Builder` 仅持有 `units []uint16` 对 Go GC 完全可见。
   - Go Fork 补丁集刷新为 `4e329261464b`，同步更新 `internal/toolchain/testdata/toolchain.golden.json`。

## 2. 实测验证结果

| 验证项 | 命令 | 结果 |
| --- | --- | --- |
| 运行时单测 | `go test -count=1 ./runtime/...` | 通过（11/11 包，`runtime/text` 5/5 用例全绿） |
| 四目标交叉编译 | `CGO_ENABLED=0 GOOS={darwin,linux,windows} GOARCH={arm64,amd64} go build ./runtime/text` | 4/4 目标全部通过（`darwin/arm64`、`linux/arm64`、`linux/amd64`、`windows/amd64`） |
| Go Fork 构建与单测 | `./tools/toolchain/build-fork && ./tools/toolchain/build-fork --test-fork` | 通过（9/9 Fork 单测全绿，补丁集 `4e329261464b`） |
| 全仓 Go 测试套件 | `go test -count=1 ./compiler/... ./internal/... ./runtime/... ./cmd/... ./tests/...` | 通过（43/43 测试包全绿，含 `text-engineering`、`text-forge-sb`、`text-print-sb`、`text-sb-method`、`text-split-method` 与 `TestGCVisibleTextEngineering`） |
| 激进 GC 压力测试 | `TestGCVisibleTextEngineering`（`GOGC=1 GOMAXPROCS=1`） | 通过（输出 `4475`，与 Python 独立校验一致） |
| 前端桥接门禁 | `./bridge/tsgo/check` | 全部通过（退出 0） |
| 后端桥接门禁 | `./bridge/go/check` | 26/26 PASS（退出 0） |
| 补丁空白格式检查 | `git diff --check` | 无问题（退出 0） |

> 注：当前宿主环境 PATH 中未安装 `node`，`TestNodeReference` 按设计自动跳过；已同步更新 `tests/source/reference.json` 与 `tests/source/source_test.go` 中的 Node 22 `@tynel/text` 全部 23 项新函数打桩，并对 `gc-visible-text-engineering.ts` 校验和完成了独立脚本核对。
