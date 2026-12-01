# S7.4 实施规格：`class` 单继承、`super`、`abstract class`、`instanceof` 与自定义 `Error` 子类

> 所属阶段：[Stage 7 实施计划](../../plans/stage-7.md)（Wave B）
> 前置依赖：`S7.3`（`610b33f`，`class` 基础）

## 1. 目标与范围

在 `S7.3` 类基础之上补齐单继承面向对象模型与错误子类化：

1. **单继承（`extends`）**：支持多层单继承链（如 `Animal` ← `Dog` ← `Puppy`），支持跨模块 `export class Base` / `class Sub extends Base`。
2. **`super(...)` 与 `super.method(...)`**：
   - 子类构造器中按 ECMA-262 顺序执行：`super(...)`（父类初始化）→ 子类参数属性写入 → 子类实例字段初始化 → `super(...)` 之后的子类构造体。
   - `super.method(...)` 静态直调最近祖先类的实现，绕过虚分派。
   - `super()` 之前访问 `this`、漏调 `super()` 由 `tsgo` 在源码检查阶段（退出 1）拒绝。
3. **方法重写与受控虚分派**：
   - 同一继承树共享统一的 Go 结构体布局，携带隐藏整型标签 `$classId`。
   - 被子类重写或声明为 `abstract` 的方法生成静态虚分派包装函数 `$cls$<RootID>$<RootName>$vcall$<method>`，按 `$this.$classId` 分派到具体实现；未被重写的方法保持零开销静态直调。
4. **`abstract class` 与 `abstract` 方法**：
   - 抽象类仅生成 `$init`（供子类 `super(...)` 调用），不生成 `$ctor`；禁止 `new AbstractClass()`（`TS2511`）及未实现抽象方法（`TS2515`）均由 `tsgo` 在退出 1 阶段拒绝。
5. **`instanceof` 与类型缩窄**：
   - 支持用户类继承链 `x instanceof Sub`（含多层继承、基类引用与联合类型中的缩窄）。
   - 支持内置错误类 `e instanceof Error` / `TypeError` / `RangeError` / `SyntaxError` / `ReferenceError` 及自定义错误类 `e instanceof MyError`。
6. **自定义 `Error` 子类（`class MyError extends Error`）**：
   - 支持 `class MyError extends Error` 及多层错误子类继承（`class SubError extends MyError`），可携带自定义实例字段与实例方法，并支持 `throw new MyError(...)`、`catch (e)` 内的 `e instanceof MyError` 缩窄与访问自定义成员，以及未捕获时退出码 `8` 格式化输出。

## 2. 明确不在本切片

- 不支持多重继承、mixin、`get`/`set` 访问器、泛型类 `class Box<T>`、类表达式、`#private` 与装饰器。
- 不引入 `reflect`、`unsafe.Pointer` 或 Go `src/runtime`/`cmd/link`/`cmd/asm` 补丁。

## 3. 验收标准

- 3 层单继承多态分派、`super(...)` / `super.m()` 初始化顺序、`abstract class`、`instanceof` 缩窄、`class MyError extends Error` 抛接与 Node.js 实时差分完全一致。
- 跨模块 `export class Base` + `class Sub extends Base` 正常工作。
- 激进 GC（`GOGC=1`）下高频多态分配与异常子类抛接无内存损坏。
- 负向用例：`super()` 前访问 `this`、`new AbstractClass()`、未实现抽象方法、多重继承均按预期退出码拒绝；全量单测、四目标 `CGO_ENABLED=0` 交叉编译、`bridge/go/check`、`bridge/tsgo/check`、`tests/native`、`tests/bootstrap` 全绿。
