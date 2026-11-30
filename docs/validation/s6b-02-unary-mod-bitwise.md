# S6B.2 验证报告：变量取负、取余与 32 位位运算

> 验证日期：2026-11-30
> 对应规格：[docs/specs/s6b-02-unary-mod-bitwise/spec.md](../specs/s6b-02-unary-mod-bitwise/spec.md)
> 关联计划：[docs/plans/stage-6b.md](../plans/stage-6b.md) `S6B.2`、[ADR 0006](../decisions/0006-bootstrap-readiness-language-and-stdlib.md)

## 1. 交付摘要

1. **前端适配与 NIR Schema 4 扩展**：
   - `bridge/tsgo/_adapter/facts.go`：补齐 `~`、`<<`、`>>`、`>>>` 运算符文本映射（并同步至 `.work/frontend/typescript-go/tyneladapter/facts.go`）。
   - `compiler/nir/{nir.go,codec.go,verify.go}`：新增 `OpUnary = "unary"`（支持 `-`、`~`），将 `BinaryOperators` 扩展至 `+`、`-`、`*`、`/`、`%`、`&`、`|`、`^`、`<<`、`>>`、`>>>`，并补齐格式与类型单测。
2. **能力检查与降低**：
   - `compiler/capability/capability.go` & `compiler/lower/lower.go`：开放变量 `-x`、`+x`、`~x`、`%`、32 位位运算以及 `%=`、`&=`、`|=`、`^=`、`<<=`、`>>=`、`>>>=` 复合赋值（涵盖局部可变 `let`、对象字段、数组元素与 `for` 更新）；数字字面量 `-0` 等继续编译期按位折叠。
3. **运行时与 Go Fork 后端**：
   - `runtime/tynelrt/mathops.go` & `mathops_test.go`：纯 Go 实现 ECMA-262 `Mod`、`ToInt32`、`ToUint32`、`BitNot`、`BitAnd`、`BitOr`、`BitXor`、`Shl`、`Shr`、`Ushr`（无 CGO）。
   - `bridge/go/support/support.go` 与 `toolchain/go/overlay/cmd/compile/internal/tynel/{goir_adapter.go,types.go,lower.go}`：新增 `irNewNeg`（`ir.ONEG`）与 8 个运行时转发绑定，实现 `unary` 与扩展 `binary` 降低，继续保持 `0` 条 `src/runtime`、`cmd/link`、`cmd/asm` 补丁。

## 2. 实际执行的验证命令与结果

| 检查项 | 命令 | 结果 |
| --- | --- | --- |
| Go Fork 重编与 Fork 单测 | `./tools/toolchain/build-fork && ./tools/toolchain/build-fork --test-fork` | 通过（`cmd/compile/internal/tynel` 9/9 单测通过，补丁集 `4e329261464b`） |
| 运行时与编译器核心测试 | `go test -count=1 ./runtime/tynelrt ./compiler/nir ./compiler/capability ./compiler/lower ./tests/native` | 全绿（5/5 包通过，含 `TestModECMA262`、`TestBitwiseAndToInt32ECMA262`、`TestVerifyUnaryAndBitwise`） |
| 端到端源码正负向测试 | `go test -count=1 -run "TestPrograms/unary-mod-bitwise\|TestCapabilityErrors\|TestSourceErrors" ./tests/source` | 通过（含 `unary-mod-bitwise.ts` 与全部能力/源码错误用例） |
| 四目标 `CGO_ENABLED=0` 编译 | `GOOS/GOARCH ∈ {darwin/arm64, linux/arm64, linux/amd64, windows/amd64} CGO_ENABLED=0 go build ./runtime/tynelrt` | 4/4 目标编译通过 |
| Go 与前端桥接回归 | `./bridge/go/check && ./bridge/tsgo/check` | 全部通过（含适配包副本一致性与 26/26 Go 桥接检查） |
| 格式与补丁整洁度 | `gofmt -w bridge/go/support/support.go && git diff --check` | 零空白与格式问题 |

## 3. 覆盖的正向与负向边界

- **正向覆盖**：`tests/source/testdata/unary-mod-bitwise.ts` 与 `runtime/tynelrt/mathops_test.go` 覆盖 `-0`、`NaN`、`±Infinity`、超 `2^31-1` 大整数（含 `1e20` 模 `2^32` 回绕）、负移位（`1 << -1`）、`0x80000000 >>> 1`、`-1 >>> 0`、对象字段/数组元素复合位赋值以及 `for` 循环中的 `m <<= 1` 更新。
- **负向覆盖**：`**` 报 `cap.bad-operator`（`modulo.ts`、`short-unselected.ts`、`ternary-unselected.ts`、`unreachable-unsupported.ts`、`unselected-unsupported.ts`）；`**=` 报 `cap.compound-assignment`（`assign-compound.ts`）；非 `number` 一元 `+s` 报 `cap.bad-type`（`unary-variable.ts`）；`~bool` 与 `number & bool` 在能力和 NIR 验证层均被拒绝。
- **说明**：`tests/source/reference.json` 已登记 `unary-mod-bitwise`（`spelling` 模式，用于 `+Inf`/`-Inf` 拼写归一），当前默认 `PATH` 未安装 `node`，可在安装 Node 22 的环境下复跑实机差分。
