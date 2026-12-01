# S7.3 实施规格：`class` 基础（构造函数、字段、方法、访问控制与 `implements`）

> 状态：实施中（前置 `S7.1`–`S7.2` 已完成并提交 `5c4d1f8`）
> 关联：[Stage 7 实施计划](../../plans/stage-7.md)、[S7.2 验收记录](../../validation/s7-02-error-subtypes-and-cross-boundary-unwinding.md)

## 1. 目标与边界

`S7.3` 在 NIR Schema `5` 与既有静态强类型对象模型之上，开放 TypeScript 核心 `class` 基础设施（不含单继承与 `instanceof`，留给 `S7.4`）：

1. **类声明与实例表示**：支持顶层与导出 `class Foo { ... }`（含 `implements Interface` 静态校验），实例底层复用 NIR `TypeKindObject` 堆分配强类型结构体（Go GC 指针可见、`===`/`!==` 引用相等、支持自引用递归类如 `next: Node | null`）。
2. **字段与初始化顺序**：支持实例字段（`public` / `private` / `protected` / `readonly` 及可选初始值表达式）、构造函数参数属性（`constructor(public x: number, private readonly y: string)`）与 `constructor(...)` 构造方法；严格按声明顺序初始化实例字段后再执行构造函数体，构造中 `throw` 正确向上展开且不泄漏未完成实例。
3. **实例方法与防未绑定 `this` 逃逸**：支持实例方法声明与 `obj.method(...)` / `this.method(...)` 静态直接调用（降低为 `$cls$<Class>$<method>(this, ...)`）；严禁将未绑定实例方法（如 `const f = obj.m` 或 `pass(obj.m)`）作为裸函数值传出，编译期明确报 `cap.unbound-method`。
4. **静态字段与静态方法**：支持 `static` 字段（含可变与 `readonly`）与 `static` 方法，按模块初始化顺序求值静态字段初始值，支持 `ClassName.field` / `ClassName.field = v` / `ClassName.method(...)` 以及静态方法内 `this.staticMember`。
5. **跨模块与访问控制**：支持 `export class` / `import { Foo } from "./foo.ts"`；漏写 `new`（`Foo()`）、越权访问 `private`/`protected`、修改 `readonly` 字段及违反 `implements` 均在编译期明确拒绝。

### 明确不在 `S7.3` 范围内

- 不支持 `extends` 单继承、`super`、`abstract class`、`instanceof`、`class MyError extends Error`（归属 `S7.4`）；
- 不支持 `get`/`set` 访问器、泛型类 `class Box<T>`、类表达式、`#private` 私有字段或装饰器；
- 不修改上游 Go `src/runtime`、`cmd/link` 或 `cmd/asm`。

## 2. 最小 NIR 与后端扩展

- **`OpAlloc`（`op: "alloc"`）**：分配零初始化的堆对象指针（`name` + `type` 指向 `TypeKindObject`），供构造函数在逐字段初始化之前分配 `$this`，兼容任意非空对象/类/集合/函数/错误字段类型，无需伪造占位值。Go Fork `lower.go` 直接映射为 `irNewAlloc(spos, info.structType)`（零补丁文件新增，不改变补丁集摘要）。
- **可变 `nir.Global`（`mutable?: true`）**：支持可变 `static` 字段通过 `OpGlobal` / `OpSetGlobal` 读写；不可变全局常量仍维持既有单次初始化校验不变。

## 3. 验收标准

1. **正向验证**：
   - 用 `class` 实现有状态数据结构（如词法扫描器 / 环形缓冲 / 链表节点），验证实例字段初值顺序、参数属性、构造器 `throw`、实例方法、可变与只读 `static` 字段/方法、`implements Interface` 与跨模块 `export class`；与 Node.js 差分一致；
   - `GOGC=1 GOMAXPROCS=1` 下反复构造类实例与调用方法压测通过。
2. **负向验证**：
   - 漏写 `new`（`TS2348`）、访问 `private`（`TS2341`）、访问 `protected`（`TS2445`）、修改 `readonly`（`TS2540`）、未满足 `implements`（`TS2420`）在源码阶段拒绝（退出 `1`）；
   - 未绑定实例方法逃逸（`const fn = obj.m` / `take(obj.m)`）报 `cap.unbound-method`（退出 `3`）；
   - `class B extends A` 报 `cap.unsupported-syntax`（退出 `3`）。
3. **工具链与回归**：`go test ./compiler/... ./internal/... ./runtime/...`、四目标 `CGO_ENABLED=0` `./runtime/...`、`./tools/toolchain/build-fork --test-fork`、`./bridge/go/check`、`./bridge/tsgo/check`、`./tests/native`、`./tests/bootstrap`、`./tests/source` 全绿。
