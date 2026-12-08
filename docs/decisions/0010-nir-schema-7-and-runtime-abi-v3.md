# ADR 0010：NIR Schema 7 与 Runtime ABI v3 版本锁定

- **状态**：Accepted（Stage 23 / S23.0 正式锁定）
- **日期**：2026-12-08
- **关联文档**：[Stage 23 一等类值与构造器模型架构设计](../plans/stage-23-first-class-classes-design.md)、[ADR 0009](../decisions/0009-first-class-classes-rfc.md)

## 1. 决策背景

为支持 Stage 23 的一等类值（`ClassExpression`、`ConstructorType`、`ConstructSignature`、`MetaProperty(new.target)`），需要在不破坏历史 NIR Schema 1..6 读取与迁移能力的前提下，在 IR 层与后端中立 Runtime ABI 中正式引入构造器类型与一等类描述符原语。

## 2. 核心决策

### 2.1 NIR Schema 7（`tynel-nir/7`）
- **版本号**：`nir.SchemaVersion` 由 `6` 升级为 `7`，`nir.ContractVersion` 更新为 `"tynel-nir/7"`。
- **兼容性契约**：
  - **读取兼容 / 迁移兼容**：Schema 7 编译器无损读取并迁移 Schema `1..6` 的历史 NIR 文件（`MinReadableSchemaVersion = 1`）。
  - **写入版本**：默认产出 `schemaVersion: 7`。
  - **旧版编译器行为**：Schema 6 编译器按 `nir.version` 明确拒绝 Schema 7 文件。
- **新增类型种类（+1）**：
  - `TypeKindConstructor = "constructor"`，采用内嵌签名集合 `Signatures []ConstructorSignature`（含 `Abstract`、`TypeParams`、`Params []ConstructorParam`、`Result`）与可选 `Statics int`。
- **新增最小原语（+3）**：
  - `OpClass`（Stmt）：创建一等类描述符，支持 `Function`、`StaticInit`、`Items`、`Parent` 与全程序静态类 ID（`100..2^32-1`，`0` 表示动态分配）；允许出现在表达式准备块（prelude）。
  - `OpConstruct`（Expr）：通过运行时构造器值按编译期决议的 `Signature` 索引执行 `new` 构造，严禁调用 `Abstract: true` 签名或 `TypeKindFunction`。
  - `OpInstanceOf`（Expr）：沿只读 `ClassMeta.parent` 链执行动态 `instanceof` 判定，零动态原型链篡改。
- **现有 Op 精确扩展**：
  - `OpCompare`（`===` / `!==`）支持比较两个 `constructor` 值的 `ClassMeta` 身份指针；
  - `OpField` / `OpSetField` 支持在携带 `Statics != 0` 的 `constructor` 值上读写静态字段。

### 2.2 Runtime ABI v3（`tynel-runtime-abi/3`）
- **后端中立契约升级至 `tynel-runtime-abi/3`**（在保留 ABI v2 全部标量/对象/数组/元组/联合/闭包/错误/Promise 布局与退出码 `0..8` 二进制兼容的基础上增量扩展）：
  - 新增 `TynelClassMeta { TynelObjectHeader header; uint64_t class_id; const TynelClassMeta* parent; uint32_t flags; }`；
  - 新增 `TynelConstructor { const TynelClassMeta* meta; TynelClosure ctor; void* statics; }`；
  - 锁定类 ID 分段：内置 Error `0..4`，静态类与单态化泛型类 `100 .. 2^32-1`，动态 `ClassExpression` `>= 0x1_0000_0000`；
  - GoFork 侧在 `runtime/tynelrt` 新增纯 Go 原子函数 `NextClassID() uint64`（零 `src/runtime` 补丁），所有描述符指针均对 Go GC 可见；
  - C99 侧继续复用 `tynel_global_arena`，并在 `FeatureMatrix` 中将长期运行动态类内存回收显式标注为 `Limited`（`arena-short-lived`）。
