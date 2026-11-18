# S4.4 `@tynel/collections` 基础切片实施规格

> 状态：已实现并验证（2026-11-18）
> 依赖：S4.1 `@tynel/math` 与 Native ABI 基础（`51dc1eb`）、S4.2 `@tynel/text` 基础切片（`a82c1b7`）、S4.3 `@tynel/process` 与 `@tynel/io`（`6e89e4f`）、Stage 2/3 同质数组与泛型单态化
> 目标小节：[Stage 4 实施计划](../../plans/stage-4.md) S4.4「`@tynel/collections` 基础切片」

## 1. 目标

在已验证的 `@tynel/*` 虚拟模块与 `tynel-native-abi/1` 契约基础上，交付 Tynel 的首个多态标准库模块 `@tynel/collections`，提供**可变引用列表 `List<T>`** 与**不可变复制语义 `T[]` 数组工具**，满足动态分配、均摊扩容、ECMA-262 切片边界与 GC 可见指针契约：

```ts
import {
  type List,
  listNew,
  listWithCapacity,
  listFromArray,
  listPush,
  listPop,
  listGet,
  listSet,
  listLen,
  listCap,
  listClear,
  listToArray,
  arrayFilled,
  arrayRange,
  arrayAppend,
  arrayConcat,
  arraySlice,
  arraySliceFrom,
} from "@tynel/collections";

const names: List<string> = listNew();
listPush(names, "alpha");
listPush(names, "中文😀");
listSet(names, 0, "first");

const xs = arrayConcat(arrayRange(1, 4), arrayFilled(2, 9));
const sub = arraySlice(xs, 1, -1);
```

必须满足以下契约：

1. **命名空间、类型导出与导入边界**：
   - 导出受控类型 `List<T>`：使用模块内非导出 `unique symbol` 与不变品牌属性 `readonly [_tynelListBrand]: (value: T) => T` 声明，使：
     - 用户代码无法用 `{}`、字面量或其它对象形状伪造 `List<T>`（由 `tsgo` 拒绝 `TS2741` / `TS2322`）；
     - 避免 `{ x: number; y: string }` 向 `{ x: number }` 的不安全协变赋值破坏底层单态化布局；
     - 保持 `module.type-import` 一致性：`List` 在 `@tynel/collections` 中标记为 `TypeOnly` 类型导出，需通过 `import type { List }` 或 `import { type List, ... }` 导入。
   - 导出 17 个函数，同时支持单文件与多文件命名导入 / 重命名导入，支持在顶层、普通函数、匿名函数 / 箭头函数及用户泛型函数中调用；`List<T>` 与其它复合类型（对象、数组、元组、可空联合、函数值、嵌套 `List<List<T>>`）正交组合，并支持 `===` / `!==` 引用身份比较。
   - 空参数构造（如 `listNew<number>()`、带上下文类型的 `const xs: List<string> = listNew()`、显式泛型实参 `arrayFilled<Opt>(2, { x: 1 })`）由前端 `tsgo` 与能力检查/降低直接从调用返回类型与实参推断 `T`；未提供类型实参且无上下文类型的 `listNew()`（`unknown`）与 `listFromArray([])`（`never`）必须由能力检查明确拒绝，不退化成内部故障。
2. **可变列表 `List<T>`（11 个函数，引用语义）**：
   - `listNew<T>(): List<T>`：新建空列表（`len = 0`、`cap = 0`），返回独立堆身份指针。
   - `listWithCapacity<T>(capacity: number): List<T>`：按给定非负整数容量预分配底层存储（`len = 0`、`cap >= capacity`）；负值、小数、`NaN`、`±Infinity` 或超过安全上限（`1 << 26`）按运行时数据错误退出 `6`。
   - `listFromArray<T>(items: T[]): List<T>`：复制 `items` 元素到新建 `List<T>`，后续修改互不影响。
   - `listLen<T>(list: List<T>): number`：返回当前元素数量。
   - `listCap<T>(list: List<T>): number`：返回当前底层容量（用于观测预分配与扩容增长）。
   - `listGet<T>(list: List<T>, index: number): T`：按 `tynelIndexToInt` 与 `tynelCheckBounds` 校验非负整数与 `[0, len)` 范围，越界或非法下标退出 `6`。
   - `listSet<T>(list: List<T>, index: number, value: T): void`：原地覆写索引 `index` 处元素，范围与越界规则同 `listGet`。
   - `listPush<T>(list: List<T>, item: T): number`：向列表尾部追加元素并按均摊倍增策略扩容，返回追加后的新长度。
   - `listPop<T>(list: List<T>): T`：若列表为空则写 stderr `"tynel: 数据错误：..."` 并退出 `6`；否则取出末尾元素，并使用 Go `clear` 清理尾部空位指针避免保活已弹出对象/字符串，缩短长度 `len - 1`。
   - `listClear<T>(list: List<T>): void`：使用 `clear` 清空 `[0, len)` 全部槽位，使堆元素可被 GC 回收，并将长度设为 `0` 同时保留底层容量。
   - `listToArray<T>(list: List<T>): T[]`：分配新的 `T[]` 并拷贝当前全部元素，与 `List<T>` 隔离存储。
3. **值语义动态数组 `T[]`（6 个函数，独立复制语义）**：
   - `arrayFilled<T>(count: number, value: T): T[]`：校验 `count` 为 `[0, 1 << 26]` 内整数（否则退出 `6`），分配长度为 `count` 的新 `T[]` 并逐槽填入 `value`。
   - `arrayRange(start: number, end: number): number[]`：校验 `start`、`end` 为 `int32` 区间有限整数（非整数、`NaN`、`±Infinity` 或长度超出 `1 << 26` 退出 `6`）；`end <= start` 返回空数组 `[]`，否则返回 `[start, start+1, ..., end-1]`。
   - `arrayAppend<T>(items: T[], item: T): T[]`：分配长度为 `items.length + 1` 的新数组，拷贝原元素并在末尾追加 `item`，不修改或共享原底层数组。
   - `arrayConcat<T>(left: T[], right: T[]): T[]`：校验总长度不超限（否则退出 `6`），分配并拷贝两段元素返回新数组。
   - `arraySlice<T>(items: T[], start: number, end: number): T[]`：遵循 ECMA-262 `Array.prototype.slice` 规则（`NaN`/`0` 取 `0`、负下标从 `length` 倒算、`±Infinity` 与两端 `[0, length]` 钳位、`end <= start` 返回空数组），且严格按复制语义分配独立切片。
   - `arraySliceFrom<T>(items: T[], start: number): T[]`：等价于 `arraySlice(items, start, items.length)`。
4. **保持既有拒绝边界**：
   - 仍拒绝方法语法 `xs.push(...)`、`list.push(...)`（`TS2339` / `cap.unknown-callee`）、数组展开 `[...xs]`、`xs[i] = v` 原地数组索引写入、`console.log(list)`（`cap.bad-console-call`）、数组 `===` 相等比较、把原生集合函数直接当作一等函数值使用（`cap.unsupported-syntax`）以及全局 `Map` / `Set` / `Array`。

## 2. 非目标

- 不在本切片开放 `Map<K, V>`、`Set<T>` 或任意键哈希 / `SameValueZero`（留待 `S4.4` 后续或关联切片）。
- 不在本切片开放用户源码自定义泛型接口 / 泛型类型别名（`errors/generic-alias.ts` 继续拒绝）或类方法语法。
- 不修改 Runtime ABI v1 版本号与已有值布局；`List<T>` 只在 NIR 与 bridge 中采用 GC 可见指针表示（`*struct { items []T }`）。
- 不在运行时引入 Go `any` / `interface{}` 装箱；多态集合在前端/降低阶段全部单态化为具体 NIR 类型，并在 Go bridge 生成对应元素类型的静态 Go IR 辅助函数。

## 3. Native ABI 与 NIR 契约

### 3.1 `compiler/natives`

- 保持 `Name = "tynel-native-abi"`、`Version = 1` 与已有 50 条绑定签名与 JSON 输出完全不变。
- 扩展 `Effect` 枚举与 `Effect.Valid()`：
  - 新增 `EffectAlloc = "alloc"`（分配带独立身份的堆容器或快照复制）；
  - 新增 `EffectRead = "read"`（读取可变堆容器的当前长度、容量或元素）；
  - 新增 `EffectMutate = "mutate"`（原地修改 `List<T>` 长度、容量或槽位）。
- 扩展 `Binding`（对既有绑定以 `omitempty` 保持兼容）与 `natives` 类型模式解析/匹配器：
  - `TypeParams []string`（如 `["T"]`）
  - `ParamSpecs []string`、`ResultSpec string`（支持 `number`、`bool`、`void`、`string`、类型参数名 `T`，以及 `array<...>`、`list<...>`）
  - 导出零依赖的 `TypePattern` 解析与结构匹配函数，供 `compiler/natives` 自检、`compiler/stdlib`、`compiler/capability`、`compiler/lower` 与 `compiler/nir` 共同复用，不在多个包重复解析模式字符串。
- 注册 17 条 `@tynel/collections` 绑定（`tynel.collections.*`，原生绑定总计 `67` 条）：
  - `list_new` (`<T>() -> list<T>`, `alloc`)
  - `list_with_capacity` (`<T>(number) -> list<T>`, `alloc`)
  - `list_from_array` (`<T>(array<T>) -> list<T>`, `alloc`)
  - `list_len` (`<T>(list<T>) -> number`, `read`)
  - `list_cap` (`<T>(list<T>) -> number`, `read`)
  - `list_get` (`<T>(list<T>, number) -> T`, `read`)
  - `list_set` (`<T>(list<T>, number, T) -> void`, `mutate`)
  - `list_push` (`<T>(list<T>, T) -> number`, `mutate`)
  - `list_pop` (`<T>(list<T>) -> T`, `mutate`)
  - `list_clear` (`<T>(list<T>) -> void`, `mutate`)
  - `list_to_array` (`<T>(list<T>) -> array<T>`, `alloc`)
  - `array_filled` (`<T>(number, T) -> array<T>`, `pure`)
  - `array_range` (`(number, number) -> array<number>`, `pure`)
  - `array_append` (`<T>(array<T>, T) -> array<T>`, `pure`)
  - `array_concat` (`<T>(array<T>, array<T>) -> array<T>`, `pure`)
  - `array_slice` (`<T>(array<T>, number, number) -> array<T>`, `pure`)
  - `array_slice_from` (`<T>(array<T>, number) -> array<T>`, `pure`)
- 同步更新 `compiler/natives/testdata/native-abi-v1.json` 与 `natives_test.go`。

### 3.2 `compiler/nir`

- 在 `types.go` 新增复合类型 `TypeKindList = "list"`，复用 `TypeDef.Element` 字段指向元素类型 ID（禁止 `void`）。
- 在 `nir.go` 为 `Expr`（仅 `OpNative` 允许）新增可选字段 `TypeArgs []int \`json:"typeArgs,omitempty"\``：
  - `onlyFields` 对 `OpNative` 放行 `"function,args,type,typeArgs"`；
  - `verify.go` 校验：
    - `len(e.TypeArgs) == len(binding.TypeParams)`，且每个类型实参为有效值类型 ID（`c.valueType(id)`，禁止 `void` 与未定义 ID）；
    - 按 `TypePattern` 将 `binding.ParamSpecs` / `binding.ResultSpec` 用 `e.TypeArgs` 对照 `c.types` 核对每个实参类型与 `e.Type`；
    - 既有 50 条非多态绑定继续要求 `len(e.TypeArgs) == 0`。
- `verify.go` 将 `TypeKindList` 纳入 `valueType` 与 `OpCompare` 的严格相等引用类型集合（`===` / `!==` 比较堆指针身份）。

## 4. 前后端链路改造

1. **`bridge/tsgo/_adapter/facts.go`**：
   - 在 `factTypeBuilder` 传入 `stdlibByFile`，识别来自 `@tynel/collections` 的 `List` 接口引用并归一化为 `Kind: "list", Element: &elem`（用户自定义的同名 `List<T>` 仍按普通 `object` 处理，不误识别）。
2. **`compiler/frontend` 与 `compiler/merge`**：
   - `frontend.KindList = "list"` 接入 `valid()`、`typeString`、`validateType`、`SameType`、`InferTypeParams`、`SubstituteType`、`ContainsTypeParameter`、`TypeParametersOf` 与 `ArityOf`/`Validate`。
   - `merge.go` 对 `DeclStdlib` 根据 `binding.ResultSpec` 生成对应的 `frontend.Type` 摘要；`validate.go` 对含未实例化 `TypeParameter` 的 `DeclStdlib` 允许不同调用点具有对应实例化返回类型。
3. **`compiler/stdlib`**：
   - 新增 `compiler/stdlib/declarations/collections.d.ts`（`//go:embed`）；`listSet`、`listPush`、`arrayAppend` 的第二/三参数采用 TypeScript `NoInfer<T>`，避免元组字面量或可选属性对象字面量向联合或窄形状错误拓宽；
   - 在 `stdlib.go` 注册 `@tynel/collections`（`ExportType` `List` 带 `TypeOnly: true` 与 17 个 `ExportNative` 函数）；
   - 更新 `stdlib_test.go` 解析泛型函数签名 `<T>(...)`（含解包 `NoInfer<...>`）、验证 `Type` 导出、`TypeParams` 与 `ParamSpecs` / `ResultSpec` 零漂移。
4. **`compiler/capability` 与 `compiler/lower`**：
   - 放行 `KindList` 作为合法声明/元素/比较（`===` / `!==`）与泛型推断目标类型，新增 `listProblem`（复用 `valueProblem`）并禁止 `console.log(list)`、`unknown`/`any`/`never`/`void` 作为 `List<T>` 或 `T[]` 元素类型。
   - 为多态标准库调用实现统一的类型实参推断（优先从容器参数 `list<T>` / `array<T>` 与调用返回类型提取，再核对实参）与 `stdlibUse`/`valueAs` 降级，使 `{ x: 1 }` 传给 `listPush(optList, ...)` 或 `42` 传给 `listPush(nullableList, ...)` 都能自动走 `OpObject` 缺省字段补全或 `OpWrap` 装箱，并支持在用户泛型函数内调用 `listNew<T>()` / `arrayAppend(...)` 后正确二次单态化。
5. **`bridge/go/support` 与 `bridge/go/gc`**：
   - `support.go` 新增集合共享校验原语：`tynelMaxCollectionLength = 1 << 26`、`tynelCollectionCap`、`tynelCollectionCount`、`tynelCheckCollectionIndex`、`tynelCheckCollectionLastIndex`、`tynelCheckCollectionConcatLen`、`tynelCollectionSliceStart`、`tynelCollectionSliceEnd`、`tynelCollectionsArrayRange`（复用 `tynelRequireIntInRange` 与 `tynelTextClampSliceIndex` 逻辑）。
   - `tynel_bridge.go` 支持 `TypeKindList`（`*struct { items []T }`）与 `TypeArgs` 分发：
     - `tynel.collections.array_range` 直接映射至 `support.go` 的 `tynelCollectionsArrayRange`；
     - 其余 16 个多态原语按 `(nativeID, elemTypeID)` 惰性生成唯一命名的静态类型 Go `*ir.Func` 辅助函数（复用 `ir.ONEW`、`ir.OMAKE`、`ir.OAPPEND`、`ir.OCOPY`、`ir.OSLICE`、`ir.OCLEAR`、`ir.OLEN`、`ir.OCAP`、`ir.OFOR` 等，无任何 `any` 装箱，且在 `listPop` / `listClear` 用 `clear` 清空指针槽位），在模块所有函数完成后统一执行 `typecheck.Stmts` 并注入 `target.Funcs`。

## 5. 测试与验收计划

1. **包级单元测试**：
   - `compiler/natives`：67 条绑定、3 个新 `Effect`、`TypePattern` 解析与快照黄金比较；
   - `compiler/stdlib`：`@tynel/collections` 的 18 个导出（1 个 `TypeOnly` + 17 个函数）声明双向校验；
   - `compiler/nir`：`TypeKindList`、`OpNative.TypeArgs` 正反向校验（缺 `typeArgs`、多余 `typeArgs`、`void` 元素、类型不匹配、允许 `List` 上 `===`）；
   - `compiler/capability`、`compiler/frontend`、`compiler/modules`、`compiler/merge`、`compiler/lower`：单元回归。
2. **Bridge 独立夹具**：
   - 新增 `bridge/go/testdata/native-collections.nir.json` 并接入 `./bridge/go/check` 第 21 项（覆盖 `List<number>`、`List<string>`、`arrayRange`、`arrayAppend`、`arrayConcat`、`arraySlice`、`listPush` 扩容、`listPop`、`listClear`、`listToArray` 与引用相等 `===`）。
3. **源码回归、Node 22 对照与 GC 压力测试（`tests/source`）**：
   - 在 `source_test.go` 补充 `@tynel/collections` Node ESM hook；
   - 新增正向用例 `tests/source/testdata/collections.ts` 并写入 `cases.json` 与 `reference.json`：覆盖全部 17 个导出函数、字符串 / 对象 / 可选属性对象 / 元组 / 可空联合 / 函数值 / 嵌套 `List<List<number>>` 元素、分配预扩容（`listWithCapacity` + `listCap` 单调性）、`listPush` 自动扩容、`listPop` / `listClear` GC 槽位清理、独立拷贝语义（`listFromArray` / `listToArray` / `arrayAppend` / `arrayConcat` / `arraySlice` 修改后互不影响）、`===` / `!==` 引用身份、用户泛型函数内调用 `listNew<T>()` 与实参从左到右求值顺序；
   - 在 `TestGCVisiblePointers` 下用 `GOGC=1`、`GOMAXPROCS=1` 针对 `List<string>`、`List<{ text: string; list: List<number> }>`、大量 `listPush` 触发多次扩容与 `listPop` / `listClear`、`arrayConcat` / `arraySlice` 做激进 GC 压力验证；
   - 新增负向用例 `tests/source/testdata/errors/`：
     - `collections-untyped-list.ts`：`listNew()` 未给类型实参且无上下文 -> `cap.any` / `cap.bad-type`（退出 `3`）；
     - `collections-empty-array.ts`：`listFromArray([])` 无上下文 -> `cap.bad-type`（退出 `3`）；
     - `collections-bad-arg.ts`：向 `List<number>` 传字符串 -> `TS2345`（退出 `1`）；
     - `collections-forge-list.ts`：用 `{}` 构造 `List<number>` -> `TS2741`（退出 `1`）；
     - `collections-print-list.ts`：`console.log(listNew<number>())` -> `cap.bad-console-call`（退出 `3`）；
     - `collections-method.ts`：`xs.push(1)` / `list.push(1)` -> `TS2339` / `cap`；
     - `collections-function-value.ts`：`const f = listPush;` -> `cap.unsupported-syntax`（退出 `3`）。
4. **多文件与运行时数据错误 CLI 回归（`cmd/tynel/stdlib_test.go`）**：
   - 多文件项目跨模块共享 `import type { List }` 与 `@tynel/collections` / `@tynel/io` / `@tynel/text`；
   - 验证 `import { List }` 漏写 `type` 按 `module.type-import` 拒绝；
   - 验证运行时数据错误按退出 `6` 终止且不触发 Go panic：`listGet` / `listSet` 负下标、小数、越界、`NaN`；空列表 `listPop`；`listWithCapacity(-1)` / `arrayFilled(-1, ...)` / `arrayFilled(1.5, ...)` / 超上限长度；`arrayRange` 非整数 / `NaN` / 超上限跨度。

## 6. 验收命令与文档同步

```zsh
# 检查代码格式、空白字符与文档站内相对链接。
gofmt -l compiler internal cmd bridge/go/support bridge/go/gc bridge/tsgo/_adapter bridge/tsgo/consumer tests
git diff --check

# 严格串行重编并验证 bridge、前端适配消费者与全量 Go 包。
./bridge/go/build && ./bridge/go/check && ./tools/toolchain/prep --frontend-only && ./bridge/tsgo/check && go test -p 1 -count=1 ./compiler/... ./cmd/... ./internal/... ./tests/...
```

全部通过后更新 [stage-4.md](../../plans/stage-4.md)、[compatibility.md](../../language/compatibility.md)、[objects-arrays.md](../../language/semantics/objects-arrays.md)、[generics.md](../../language/semantics/generics.md)、[semantics/README.md](../../language/semantics/README.md)、[support.md](../../reference/support.md)、[capability.md](../../reference/capability.md)、[lowering.md](../../reference/lowering.md)、[nir.md](../../reference/nir.md)、[runtime-abi.md](../../reference/runtime-abi.md)、[bridge.md](../../reference/bridge.md)、[README.md](../../../README.md) 及新增 `docs/validation/s4-04-collections-module.md`。
