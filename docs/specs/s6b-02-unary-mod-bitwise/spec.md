# S6B.2 变量取负、取余与 32 位位运算实施规格

> 状态：已实现并验证（2026-11-30）
> 依赖：`S6B.1`（NIR Schema 4 基础与对象/数组写入，已提交 `42f6d1e`）
> 目标工作包：`docs/plans/stage-6b.md` `S6B.2`

## 1. 目标

1. **开放变量一元取负 `-x`、一元 `+x` 与按位取反 `~x`**：
   - `-x` 对 `number` 变量/表达式执行 IEEE 754 binary64 取负（保留 `-0`、`±Infinity`、`NaN` 语义）；数字字面量 `-0` 等继续编译期按位折叠。
   - `+x` 对 `number` 变量/表达式保持恒等求值（不抹除 `-0` 或 `NaN`）。
   - `~x` 对 `number` 按 ECMA-262 `ToInt32` 执行 32 位按位取反并转回 `number`。
2. **开放取余 `%` 与 32 位位运算 `&`、`|`、`^`、`<<`、`>>`、`>>>`**：
   - `%` 遵循 ECMA-262 IEEE 754 `Number::remainder`（Go `math.Mod`），保留 `-0 % 1 === -0`、`-4 % 2 === -0`、`x % 0 === NaN`、`Infinity % x === NaN`、`x % Infinity === x`。
   - `&`、`|`、`^`、`<<`、`>>`、`>>>` 遵循 ECMA-262 `ToInt32` / `ToUint32`（`NaN`/`±Infinity`/`±0` → `0`，对 `2^32` 取模回绕，移位量屏蔽 `& 0x1f`；`>>` 为有符号算术右移，`>>>` 为无符号逻辑右移）。
3. **补齐复合赋值 `%=`、`&=`、`|=`、`^=`、`<<=`、`>>=`、`>>>=`**：
   - 支持独立语句与 `for` 更新子句，目标涵盖局部可变 `let`、静态对象字段与同质数组元素，操作数要求 `number`。

## 2. 非目标

- 不支持 `**` 与 `**=`、逻辑赋值（`&&=`、`||=`、`??=`），继续分别报 `cap.bad-operator` / `cap.compound-assignment`。
- 不支持对 `boolean` / `string` / 对象做 `-x`、`+x`、`~x`、`%` 或位运算（无隐式 `ToNumber`，报 `cap.bad-type`）。
- 不开放赋值作表达式值（`cap.assignment-value`）。
- 不修改上游 Go `src/runtime`、`cmd/link` 或 `cmd/asm`。

## 3. NIR Schema 4 扩展

文件：`compiler/nir/{nir.go,codec.go,verify.go}`

- 新增表达式操作 `OpUnary = "unary"`，字段仅允许 `operator`（`"-"` 或 `"~"`）、`operand`、`pos`；要求 `operand` 为 `number`，结果为 `number`。
- `BinaryOperators` 扩展为 `+`、`-`、`*`、`/`、`%`、`&`、`|`、`^`、`<<`、`>>`、`>>>`，操作数与结果均为 `number`。

## 4. 运行时与 Go Fork 后端

- `runtime/tynelrt/mathops.go`：纯 Go 实现 `Mod`、`ToInt32`、`ToUint32`、`BitNot`、`BitAnd`、`BitOr`、`BitXor`、`Shl`、`Shr`、`Ushr`（无 CGO、四目标兼容）。
- `bridge/go/support/support.go`：新增 8 个单行转发支持函数（`tynelMod`、`tynelBitNot`、`tynelBitAnd`、`tynelBitOr`、`tynelBitXor`、`tynelShl`、`tynelShr`、`tynelUshr`）。
- `toolchain/go/overlay/cmd/compile/internal/tynel/`：`goir_adapter.go` 新增 `irNewNeg`（`ir.ONEG`）；`types.go` 绑定 8 个支持函数；`lower.go` 实现 `unary`（`-` / `~`）与扩展 `binary`（`%` 及 6 个位运算）。

## 5. 验收标准

- **正向验收**：覆盖 `-0`、`NaN`、`±Infinity`、超 `2^31-1` 大整数、负移位、`0x80000000 >>> 1`、`-1 >>> 0`、字段/数组元素复合位赋值与 `for` 更新的端到端程序与 `runtime/tynelrt` 单测全通过。
- **负向验收**：对 `boolean`/`string` 做 `-x`/`~x`/`%`/位运算报 `cap.bad-type`；`**` 报 `cap.bad-operator`；`**=` / `&&=` / `??=` 报 `cap.compound-assignment`；赋值值位置报 `cap.assignment-value`。
- **全量回归**：`./tools/toolchain/build-fork`、`--test-fork`、四目标 `CGO_ENABLED=0` `runtime/tynelrt` 编译、`./bridge/go/check`、`./bridge/tsgo/check` 与相关 Go 测试包全绿。
