# S6B.8 规格说明：`@tynel/collections` 完整化

> 对应计划：[docs/plans/stage-6b.md](../../plans/stage-6b.md) `S6B.8`
> 依赖：`S6B.5`（判别联合与多成员联合）、`S6B.7`（`void` 匿名函数与词法闭包捕获）

## 1. 目标与边界

在保持既有 `List<T>` 与 17 项 `@tynel/collections` 绑定零破坏前提下，补齐编译器符号表、类型表、去重集合与稳定排序必需的集合原语：

1. **不变品牌泛型容器 `Map<K, V>` 与 `Set<T>`**：
   - `TypeOnly` 导出，私有 `unique symbol` 品牌防止结构伪造；
   - 键/元素类型约束为单一具体标量 `string`、`number` 或 `boolean`（对象、数组、函数、`List`/`Map`/`Set` 及多成员联合如 `string | number` 均在编译期拒绝）；
   - 遵循 ECMA-262 `SameValueZero`：`-0` 与 `+0` 视为同一键（存入时将 `-0` 规范化为 `+0`），`NaN` 与自身视为同一键，`string` 按 UTF-16 code unit 序列逐位比较（支持中文与孤立代理项）；
   - 保留确定性插入顺序：更新已有键不改变其位置，删除后再插入置于末尾，`mapKeys`/`mapValues`/`setValues` 按插入序返回独立切片副本；
   - 支持 `===` / `!==` 引用身份比较；禁止 `console.log(m)` / `console.log(s)`（`cap.bad-console-call`）与原型方法调用（TS2339）。
2. **新增 21 项多态原生绑定**（`@tynel/collections` 17 → 38，Native ABI v1 总数 111 → 132）：
   - `Map<K, V>`（9 项）：`mapNew`、`mapSet`、`mapGet`（返回 `V | undefined`）、`mapHas`、`mapDelete`、`mapSize`、`mapClear`、`mapKeys`、`mapValues`；
   - `Set<T>`（7 项）：`setNew`、`setAdd`（首次插入返回 `true`，已存在返回 `false`）、`setHas`、`setDelete`、`setSize`、`setClear`、`setValues`；
   - 稳定排序与列表工具（5 项）：`listSort<T>(list, compare)`（原地稳定排序）、`arraySort<T>(items, compare)`（返回新数组副本的稳定排序，不修改入参）、`listReverse<T>(list)`（原地反转）、`listSlice<T>(list, start, end)`（ECMA-262 区间规则返回新 `List<T>`）、`listExtend<T>(list, items)`（原地批量追加并返回新长度）。

## 2. 架构设计

1. **前端与类型系统**：
   - `bridge/tsgo/_adapter/facts.go`：识别 `@tynel/collections` 导出的 `Map<K, V>`（`kind: "map"`, `key`, `element`）与 `Set<T>`（`kind: "set"`, `element`）；
   - `compiler/frontend/`：`KindMap` / `KindSet` 与 `Key *Type`，支持 `NativePattern` 推断与实例化（新增 `map<K,V>`、`set<T>`、`optional<T>`、`fn(T,T)=>number`）；
   - `compiler/nir/`：新增 `TypeKindMap = "map"`（`Key`, `Element`）与 `TypeKindSet = "set"`（`Element`），校验 `Key`（`Map`）与 `Element`（`Set`）必须为 `TypeNumber` / `TypeString` / `TypeBool`。
2. **运行时与 Go Fork 后端**：
   - `runtime/collections/`：新增 `KeyNumber(float64) uint64`（`-0 → 0`、`NaN → 0x7ff8000000000001`）、`NormNumberKey(float64) float64`（`-0 → +0`）、`KeyString(tynelrt.String) string`（UTF-16 码元无损键）与零反射稳定排序 `StableSort(n int, less func(int, int) bool, swap func(int, int))`（基于 Go 标准库 `sort.Stable`）；
   - Go Fork `toolchain/go/overlay/cmd/compile/internal/tynel/`：
     - `Map<K, V>` 降低为具名指针结构体 `*{ index map[goKey]int; keys []K; vals []V; alive []bool; size int }`，删除与清空均调用 Go 内建 `clear` 释放指针槽位，100% Go GC 可见；
     - `Set<T>` 降低为 `*{ index map[goKey]int; keys []T; alive []bool; size int }`；
     - `listSort` / `arraySort` 通过两个闭包调用 `tynelCollectionsStableSort`（`cmp(a, b) < 0`，`NaN` 视作 `false`）。

## 3. 验收标准

- 正向：符号表与去重、`-0`/`+0`/`NaN`/中文/孤立代理项键、插入序与删后再插、更新不改序、`mapGet` 可选拆箱、`listSort`/`arraySort` 稳定性（含闭包捕获 comparator 与 `NaN` 返回）、`listReverse`/`listSlice`/`listExtend`、`===`/`!==` 引用身份、与 Node 22 逐字节一致、`GOGC=1 GOMAXPROCS=1` 激进 GC 压测。
- 负向：非标量键（对象/`List`/联合）、伪造结构、未定泛型 `mapNew()`/`setNew()`、`console.log(map)`/`console.log(set)`、原型方法语法均在编译期拒绝；四目标 `CGO_ENABLED=0` 与全量测试、桥接门禁全绿。
