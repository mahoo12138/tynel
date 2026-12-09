# 一等类与构造器模型语义规范

> 状态：已定义（Stage 24 冻结）
> 契约版本：`tynel-lang/0.1` · `tynel-nir/7` · `tynel-runtime-abi/4`
> 关联决策：[ADR 0009（一等类 RFC）](../../decisions/0009-first-class-classes-rfc.md)、[ADR 0010（NIR Schema 7 与 Runtime ABI v3）](../../decisions/0010-nir-schema-7-and-runtime-abi-v3.md)

本规范定义 Tynel 中类声明、类表达式（`ClassExpression`）、构造器值、继承链、`new.target`、`static` 成员与 `instanceof` 的冻结语言语义。所有后端（GoFork、C99 及后续后端）必须对外呈现出完全一致的可观察行为。

---

## 1. 适用语法与类型边界

以下源码结构属于本规范覆盖范围：

1. **类声明与类表达式**：
   - 顶层或块级 `class Name [extends Base] [implements I1, I2] { ... }`；
   - 抽象类 `abstract class Name { ... }`（允许声明 `abstract` 方法）；
   - 匿名或具名类表达式 `const C = class [Inner] [extends Base] { ... }`，可在表达式位置求值并捕获外层词法作用域变量。
2. **类成员**：
   - `constructor(...)` 与参数属性（`public` / `private` / `protected` / `readonly`）；
   - 实例字段与静态字段（含 `readonly` 与 ECMAScript 私有字段 `#field`）；
   - 实例方法、静态方法、`override` 方法、`get` / `set` 访问器与 `async` 方法；
   - 静态初始化块 `static { ... }`（可多个，按声明顺序执行）。
3. **一等构造器类型与表达式**：
   - 具体构造器类型 `new (p1: T1, ...) => R` 与抽象构造器类型 `abstract new (p1: T1, ...) => R`；
   - 构造器值作为普通一等值传递、存储于变量/字段/数组、作为函数参数或返回值；
   - 通过构造器值进行 `new Ctor(args...)` 动态构造、访问静态字段/方法（`Ctor.prop`）、比较构造器身份（`C1 === C2` / `C1 !== C2`）以及作为 `x instanceof Ctor` 的右操作数；
   - 构造器体内读取 `new.target`。
4. **明确排除项**：
   - 不支持通过修改 `prototype` 动态变更原型链或运行时增删方法；
   - 不支持把未绑定的实例方法直接当作独立函数值逃逸（需使用显式箭头函数包装 `(x) => obj.m(x)`）；
   - 不支持 `with`、动态计算属性名（非编译期常量）及装饰器元编程（留待后续版本）。

## 2. 可观察行为与求值顺序

### 2.1 类求值与静态初始化顺序

1. **类声明**：在所在模块或块执行到声明位置（模块顶层按源码初始化顺序）时创建类元数据并执行静态成员初始化。
2. **类表达式（`ClassExpression`）**：
   - 每次求值类表达式时，按源码顺序依次求值：父类表达式（若有 `extends BaseExpr`）→ 被捕获的外层词法环境绑定 → 创建本次求值专属的运行时类身份（`ClassMeta`）→ 按源码出现顺序执行所有静态字段初始化器与 `static { ... }` 静态块。
   - 若类表达式在循环或函数调用中被多次求值，每次求值产生的构造器值拥有**彼此独立的运行时类身份**。
   - 静态字段初始化器与 `static { ... }` 块共享与构造器相同的外层闭包捕获环境；在静态块内读取外层可变绑定反映当前捕获单元的最新值。

### 2.2 构造器调用（`new Ctor(arg1, arg2, ...)`）

1. **求值顺序**：先求值被调构造器表达式 `Ctor`，再严格按从左到右的源码顺序依次求值各实参 `arg1, arg2, ...`，最后分配实例并执行构造体。
2. **字段与 `super(...)` 初始化顺序**：
   - 无父类时：分配零值初始化的实例存储 → 按源码声明顺序初始化参数属性与实例字段 → 执行 `constructor` 剩余语句。
   - 有父类时：先执行 `super(...)` 之前的语句（不得访问 `this`）→ 调用父类构造器（透传最外层 `new.target`）→ 按源码声明顺序初始化子类参数属性与实例字段 → 执行 `super(...)` 之后的语句。
3. **`new.target` 语义**：
   - 在任意层级的构造器（含多层 `extends` 链上的基类构造器）中，`new.target` 始终指向**最外层 `new` 表达式实际调用的构造器值**。
   - `new.target` 可与任意构造器值进行 `===` / `!==` 比较，也可参与静态属性读取。

### 2.3 方法派发、身份比较与 `instanceof`

1. **虚方法派发**：实例方法按实例的动态类身份派发到最派生的覆盖实现；`super.method(...)` 静态绑定到当前类的直接父类实现。
2. **构造器身份比较**：对两个构造器值执行 `C1 === C2` / `C1 !== C2` 比较其运行时类身份（指针/唯一类 ID 相等）。同一类声明始终相等；同一类表达式的两次独立求值互不相等。
3. **`x instanceof Ctor`**：
   - 先求值左操作数 `x`，再求值右操作数 `Ctor`。
   - 若 `x` 为 `null`、`undefined` 或非类实例对象，结果为 `false`。
   - 否则沿实例不可变的动态类继承链向上遍历，只要任一祖先类身份与 `Ctor` 相等即返回 `true`，否则返回 `false`。
   - 支持动态构造器变量、类表达式产物以及内置/自定义 `Error` 子类。

## 3. 边界值、错误行为与未选中路径

1. **抽象类与抽象构造器拒绝**：
   - 直接实例化抽象类（`new AbstractClass()`）或实例化类型为 `abstract new (...) => R` 的构造器值，**必须在编译期拒绝**（源码/语义错误，非零退出码），不会延迟到运行时。
   - 抽象类构造器值仍可作为 `instanceof` 右操作数、类型注解或静态成员宿主使用（若存在静态成员）。
2. **构造器或 `static {}` 抛出异常**：
   - 静态字段初始化或 `static {}` 中抛出的异常按标准异常展开语义向外传播，类表达式不会产出半初始化的构造器值。
   - 构造器（含 `super(...)` 链路）中抛出的异常立即中止构造并沿调用栈展开，调用方不会获得半初始化的实例引用；`try / finally` 清理块按常规保证执行。
3. **未选中路径**：
   - 条件分支中未被执行到的 `ClassExpression` 不会触发其 `static {}` 块，也不会分配运行时类身份，但仍必须通过完整的静态类型检查。
4. **私有字段（`#field`）隔离**：
   - `#field` 按声明类作用域静态绑定，子类同名 `#field` 互不覆盖、互不可见，外部无法访问。

## 4. 与其他特性的组合规则

1. **闭包捕获**：
   - `ClassExpression` 及其静态块、构造器、实例方法可捕获外层局部 `const`/`let` 变量；被捕获的可变 `let` 变量遵循闭包装箱共享语义（参见[函数与闭包语义](functions.md)）。
2. **泛型类**：
   - 泛型类按调用/注解点的具体类型实参单态化；不同类型实参实例化出的单态化类拥有各自独立的静态字段与运行时类身份（详情参见[组合语义规范](compositional-semantics.md)）。
3. **异常与错误子类**：
   - `class AppError extends Error` 继承内置 `Error` 链，`err instanceof AppError` 与 `err instanceof Error` 均为 `true`，未捕获时保持语言级异常退出码 `8`（参见[错误模型](errors.md)）。
4. **`async` 方法**：
   - 类的实例方法与静态方法均可声明为 `async`，返回 `Promise<T>`；方法体内的 `this` 在 `await` 恢复点前后保持同一实例引用。

## 5. 一致性验证用例

以下语言级一致性用例验证 GoFork 与 C99 双后端及 `default` / `sema` 双检查器模式的语义一致：

- `tests/conformance/classes/inheritance-and-first-class`：类继承、`super`、`#private`、`static {}` 初始化顺序与一等 `ClassExpression` 构造器值。
- `tests/conformance/classes/first-class-edge-cases`：多层继承 `new.target`、闭包捕获 `ClassExpression` 的独立运行时身份与跨分支 `instanceof`、通过构造器值读写静态字段与 `static {}` 顺序。
- `tests/conformance/classes/abstract-constructor-reject`：负向编译期用例，验证 `new AbstractClass()` 与 `abstract new () => T` 实例化被稳定拒绝。

## 6. 非契约实现细节

以下内部机制服务于当前编译器实现，**不属于语言规范契约**，用户代码不得依赖其具体数值或内存布局：

- NIR Schema 7 中的 `TypeKindConstructor`、`OpClass`、`OpConstruct`、`OpInstanceOf` 指令编码细节；
- 运行时类元数据结构（如 C99 后端的 `TynelClassMeta` 结构体字段布局、标志位 `TYNEL_CLASS_FLAG_ABSTRACT` / `TYNEL_CLASS_FLAG_DYNAMIC`）；
- 静态类 ID（`0..4` 内置错误、`100..2^32-1` 编译期静态类）与动态类 ID（`>= 0x1_0000_0000` 原子递增计数器）的具体数值分段；
- GoFork 与 C99 在实例字段对齐、虚表布局及 GC 扫描元数据上的内部差异。
