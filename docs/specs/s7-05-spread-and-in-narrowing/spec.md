# S7.5 实施规格：数组与对象展开（`spread`）与 `in` 缩窄

> 状态：实施中（前置：S7.4 已于 `35dd9dc` 提交验收）
> 关联：[Stage 7 实施计划](../../plans/stage-7.md)

## 1. 交付范围

1. **数组字面量展开**：支持 `[a, ...xs, b]`、多处展开、嵌套展开与空数组展开，按源码从左到右求值，结果返回全新切片实现引用隔离；支持展开同质数组 `U[]`（含向上转型或向联合元素装箱）及定长元组 `[U0, U1, ...]`，同时支持元组字面量中的定长元组展开（`[...pair, true]`）。
2. **对象浅拷贝与覆盖展开**：支持 `{ ...base, x: 1 }` 与 `{ a: 1, ...b, ...c }`，按源码从左到右求值并保留被覆盖字段的副作用，同名属性右侧覆盖左侧；若展开源属性为可选（`T | undefined`）且目标属性为必填 `T`，运行时仅在非 `undefined` 时覆盖前值；缺失的可选目标属性自动补 `undefined`。
3. **函数调用点展开**：支持直接函数、间接函数值、类实例/静态方法、`new Cls(...)`、`super(...)`、`super.m(...)` 与跨模块调用的实参展开：
   - 尾部剩余参数位置（`...rest: T[]`）支持任意数量普通实参与 `...arr` / `...tuple` 混合展开，并浅拷贝数组防止污染调用方原切片；
   - 固定参数位置支持展开定长元组（按编译期静态槽位展平）。
4. **对象属性存在性检查与 `in` 缩窄**：支持 `"prop" in obj`（左侧为静态字符串字面量，右侧为静态对象或纯对象联合），配合 `typescript-go` 控制流窄化访问对应联合成员独有字段或可选字段。

## 2. 架构与零破坏约束

- **零 NIR Schema / Go Fork / 运行时破坏**：复用 NIR Schema 5 既有的 `OpNative("tynel.collections.array_concat")`、`OpNative("tynel.collections.array_append")`、`OpObject`、`OpIs`、`OpUnwrap`、`OpSelect` 与 `OpShort`，不新增 NIR 操作码，不改动 `runtime/` 与 Go Fork。
- **前端适配（`bridge/tsgo/_adapter/facts.go`）**：
  - `isStructure` 纳入 `ast.KindSpreadAssignment`，`bodyNode` 提取 `SpreadAssignment` 的表达式子节点；
  - `operatorText` 映射 `ast.KindInKeyword` → `"in"`，`refineBinaryType` 将 `"in"` 归类为 `boolean`。
- **能力检查（`compiler/capability`）**：
  - 开放数组展开、对象展开、调用点展开（剩余参数与定长元组）及 `"prop" in obj`；
  - 明确拒绝：动态键 `key in obj`、对非对象（标量/数组/可空）使用 `in`、展开非数组/非元组到数组、展开非静态对象到对象、对无剩余参数函数展开动态数组 `T[]`、向原生标准库或 `console.log` 展开动态参数、对象/数组解构中的 `...rest`（保持不变）。
- **降低器（`compiler/lower`）**：
  - `arrayLiteralAs` 与 `packRestArgs` 共用数组展开片段拼接管线（`array_concat` / `array_append`）；
  - `objectLiteralAs` 实现从左到右副作用保序求值、同名覆盖与可选属性条件覆盖；
  - 新增 `lowerInExpr` 支持单一对象与对象联合的静态/运行时 `in` 判定。

## 3. 验收标准

- 新增 `tests/source/spread_in_test.go`，覆盖数组展开、对象覆盖展开、调用点展开（含跨模块、类方法、构造器与闭包）、`"prop" in obj` 缩窄、Node.js 实时差分、`GOGC=1` 压测与负向拒绝。
- 全量 `go test ./compiler/... ./runtime/... ./internal/toolchain ./internal/archtest`、`./bridge/go/check`、`./bridge/tsgo/check`、`./tests/source`、`./tests/native`、`./tests/bootstrap` 与四目标 `CGO_ENABLED=0` 交叉编译全部通过。
