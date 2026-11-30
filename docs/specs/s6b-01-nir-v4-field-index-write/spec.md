# S6B.1 NIR Schema 4 基础与对象/数组写入实施规格

> 状态：已实现并验证（2026-11-30）
> 依赖：S6B.0（ADR 0006 与 Stage 6B 实施计划已确认）
> 目标工作包：`docs/plans/stage-6b.md` `S6B.1`

## 1. 目标

1. **演进 NIR 至 Schema `4`**：
   - 将 `compiler/nir.SchemaVersion` 从 `3` 升级至 `4`，保留 `compiler/nir/version.go` 与 `compiler/nir/legacy.go` 对 `v1`、`v2`、`v3` 的显式升级迁移路径（`OriginalSchemaVersion` 记录解码时的原始版本，构建器在落盘前自动以 v4 重新编码）。
   - 新增语句操作 `OpSetField`（`"setField"`）与 `OpSetIndex`（`"setIndex"`），在 `nir.Stmt` 增加 `Object *Expr`（JSON 字段 `"object,omitempty"`）承载写入目标表达式。
2. **开放对象字段写入与数组元素写入**：
   - 支持独立语句与经典 `for` 更新子句中的对象字段写入（`obj.x = v`、`obj.x += v`、`obj.x -= v`、`obj.x *= v`、`obj.x /= v`、`obj.x++`、`++obj.x`、`obj.x--`、`--obj.x`），涵盖嵌套对象、函数参数对象、表达式返回的对象以及可选属性（`o.opt = v`、`o.opt = undefined`）。
   - 支持独立语句与经典 `for` 更新子句中的数组元素写入（`xs[i] = v`、`xs[i] += v`、`xs[i] -= v`、`xs[i] *= v`、`xs[i] /= v`、`xs[i]++`、`++xs[i]`、`xs[i]--`、`--xs[i]`），写后通过共享数组引用可直接观察到就地变更。
   - 保持严格从左到右求值顺序：**先求值基址表达式 → 再求值下标（如有）→ 再求值右值 → 最后检查边界并写入**；复合赋值与自增自减对基址与下标只求值一次，且在求值右值前读取旧值（符合 ECMA-262 `GetValue` → `rhs` → `PutValue` 语义）。
   - 数组写入的非整数（含 `NaN`、`±Infinity`、小数）、负数或越界下标按运行时数据错误退出状态 `6`，且不发生部分写入。

## 2. 非目标

- 不开放表达式值位置的赋值、复合赋值或自增自减（继续报 `cap.assignment-value` / `cap.inc-dec`）。
- 不开放定长元组索引写入（`tuple[0] = v`）、数组 `length` 写入（`xs.length = 0`）、字符串下标写入（`s[0] = "a"`）或可选链写入（`obj?.x = v`）。
- 不在本包引入 `%`、位运算、模块级 `const` 读取或递归类型（分别归属 `S6B.2`–`S6B.4`）。
- 不修改上游 Go `src/runtime`、`cmd/link` 或 `cmd/asm`。

## 3. NIR Schema 4 变更

文件：`compiler/nir/{nir.go,version.go,codec.go,verify.go}`

- `SchemaVersion = 4`；`CanRead` 接受 `1`、`2`、`3`、`4`。
- `Migrate`：`1 → 2 → 3 → 4`，保留 `OriginalSchemaVersion`；`v3 → v4` 补齐非 nil 的空 `Types` 切片并更新 `SchemaVersion = 4`。
- `Stmt` 新增 `Object *Expr`（`json:"object,omitempty"`）：
  - `OpSetField = "setField"`：只接受 `object`、`name`（字段名）、`value`、`pos`；不允许出现在表达式准备块（`prelude`）。
  - `OpSetIndex = "setIndex"`：只接受 `object`、`index`、`value`、`pos`；不允许出现在表达式准备块（`prelude`）。
- `Verify`：
  - `OpSetField`：`object` 必须是 `object` 类型，存在字段 `name`，且 `value` 类型与字段声明类型完全一致（含可选属性的 `T | undefined` 联合类型）。
  - `OpSetIndex`：`object` 必须是 `array` 类型，`index` 必须是 `number`，`value` 类型与数组元素类型完全一致。

## 4. 能力检查与降低

### 4.1 能力检查（`compiler/capability/capability.go`）

- `assignment`、`compoundAssignment`、`incDecStatement` 共享 `assignTarget` 解析：
  - `Identifier`：沿用原规则，必须指向局部 `DeclLet`。
  - `PropertyAccessExpression`（非 `?.`）：基址必须是静态 `KindObject` 且目标属性存在；简单赋值按 `typedValue` + `checkSameShape` 校验右值（支持可选属性赋 `T` / `undefined` / `T | undefined` 与嵌套对象字面量）；复合赋值与自增自减要求属性类型为 `number`（`+=` 同时允许 `string`）。
  - `ElementAccessExpression`（非 `?.`）：基址必须是 `KindArray`，下标必须是 `number`；简单赋值按 `typedValue` + `checkSameShape` 校验右值；复合赋值与自增自减要求元素类型为 `number`（`+=` 同时允许 `string`）。
  - 其余目标（元组索引、`array.length`、可选链等）报 `cap.assign-target`。

### 4.2 降低（`compiler/lower/lower.go`）

- `obj.field = rhs`：物化 `obj` 到临时局部值 → 按字段类型 `valueAs` 降低 `rhs` → 生成 `OpSetField`。
- `xs[i] = rhs`：依次物化 `xs`、`i` 到临时局部值 → 按元素类型 `valueAs` 降低 `rhs` → 生成 `OpSetIndex`。
- `obj.field op= rhs`：物化 `obj` → 读取旧字段并物化到临时局部值 → 降低 `rhs` → 计算 `OpBinary` / `OpConcat` → 生成 `OpSetField`。
- `xs[i] op= rhs`：依次物化 `xs`、`i` → 用 `OpIndex` 读取旧元素到临时局部值 → 降低 `rhs` → 计算 `OpBinary` / `OpConcat` → 生成 `OpSetIndex`。
- `obj.field++` / `xs[i]++`（及 `--`、前缀形式）：只求值基址与下标一次，计算 `± 1` 后生成 `OpSetField` / `OpSetIndex`。

## 5. Go Fork 后端适配

文件：`toolchain/go/overlay/cmd/compile/internal/tynel/{nir.go,lower.go}`

- `nir.go`：`decodeModule` 接受 schema `1..4`；`stmt` 增加 `Object *expr`。
- `lower.go`：
  - `case "setField"`：查 `support.byPointer[baseType]` 字段符号，生成 `irNewAssign(spos, irNewSelector(spos, base, sym), val)`。
  - `case "setIndex"`：物化 `base`、`index`、`val`；通过 `support.indexToInt` 与 `support.bounds` 检查下标（非法或越界退出 `6`，不写入）；通过 `irNewAssign(spos, irNewIndex(spos, baseLocal, indexInt), valLocal)` 就地写入切片元素。

## 6. 验收标准

- **正向验收**：
  - `nir` `v1`/`v2`/`v3` 回放夹具无损升级至 `v4` 并通过验证与编解码往返。
  - 嵌套对象字段写入、可选属性写 `undefined` 与实体值、数组原地交换/冒泡排序（含共享引用观测）、字段/元素上的复合赋值与自增自减（含 `for` 更新）、以及带副作用基址/下标/右值只求值一次，输出与 Node.js 实机差分一致。
- **负向验收**：
  - 赋值值位置（`cap.assignment-value`）、元组写入（`cap.assign-target`）、数组 `length` 写入（`cap.assign-target`）、字符串索引写入（TS2542）、`const` 局部重赋值、右值类型不匹配均在编译期拒绝。
  - 数组写入负数/越界/小数/`NaN` 下标退出状态 `6` 且不发生部分写入。
- **全量回归**：`./tools/toolchain/build-fork`、`./tools/test`、`./bridge/go/check`、`./bridge/tsgo/check` 全绿。
