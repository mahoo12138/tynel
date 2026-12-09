# 泛型、类、闭包与异步的组合语义规范

> 状态：**已定义（Stage 24 冻结基线）**
> 生效版本：`tynel-lang/1.0` · NIR Schema `7` · Runtime ABI `v4`
> 关联文档：[语言语义索引](README.md)、[一等类与构造器模型](classes-and-constructors.md)、[泛型 RFC](generics.md)、[函数与闭包 RFC](functions.md)、[异步与并发规范](async-concurrency.md)

## 1. 范围与设计目标

本规范冻结 Tynel 核心语言特性中**泛型、类、闭包与 `async`/`await`** 四个维度交叉组合时的可观察行为、求值顺序与静态边界，确保 GoFork 与 C99 双后端以及 `default` / `sema` 双类型检查路径保持一致。

## 2. 泛型 × 类（Generics × Classes）

### 2.1 单态化与实例化模型
- **泛型类单态化**：`class Box<T>` 在每个具体类型实参组合（如 `Box<number>`、`Box<string>`）处单态化为独立的具名对象形状与构造器/方法实现，NIR 不保留未实例化类型参数。
- **泛型方法单态化**：类实例方法与静态方法支持独立类型参数（如 `map<U>(fn: (x: T) => U): U`），调用点按显式类型实参或实参类型推断单态化。
- **泛型工厂与一等构造器**：泛型函数可接受构造器类型参数（如 `function instantiate<T>(Ctor: new (v: number) => T, v: number): T`），单态化后通过 `OpConstruct` 执行动态构造调用。

### 2.2 静态边界
- 未提供具体类型实参的泛型类声明不得直接作为运行时一等构造器值逃逸（必须先在具体类型上下文或单态化路径中确定类型实参）。
- 泛型约束（`extends`）仅用于编译期类型验证与成员访问解析，不引入运行时类型擦除反射。

## 3. 类 × 闭包（Classes × Closures）

### 3.1 词法 `this` 捕获
- 实例方法与构造器内部定义的箭头函数（`() => ...`）按词法绑定捕获外层 `this` 指针；闭包逃逸出方法调用帧后仍指向同一类实例（引用身份不变）。
- 类体内部的 `ClassExpression` 拥有独立的 `this` 作用域，不隐式捕获外层词法 `this`，但可捕获外层局部变量与参数（按值捕获只读绑定，按单字段装箱单元捕获可变 `let` 绑定）。

### 3.2 装箱可变状态与循环捕获
- 当多个闭包（含类方法内箭头函数、`ClassExpression` 构造器或 `async` 回调）共同读写同一外层 `let` 变量时，所有闭包共享同一装箱单元，写后读严格按执行顺序可见。
- `for` 循环头部的 `let` 绑定在每轮迭代分配独立装箱单元，循环内创建的闭包或 `ClassExpression` 各自持有当轮快照。

### 3.3 方法绑定边界
- 类实例方法不隐式绑定 `this`：将 `obj.method` 作为裸函数值逃逸在编译期拒绝；需显式使用箭头包装 `(x) => obj.method(x)` 以明确捕获 `this`。

## 4. 类 × 异步（Classes × Async）

### 4.1 `async` 方法与 `this` 存活
- `async` 实例方法与 `async` 静态方法返回 `Promise<T>`；顶层入口通过 `await run()` 同步汇合异步任务树后再退出进程。
- 实例 `this` 作为普通参数参与异步状态机/微任务帧保存，跨越任意次 `await` 挂起与恢复后仍保持原始对象引用身份与字段可见性。
- 当前阶段 `await` 表达式要求其操作数为已确定元素类型的 `Promise<ConcreteType>`（未实例化的泛型 `Promise<T>` 需在具体类型层完成 `await` 拆包）。

### 4.2 异常传播与 `try / catch / finally`
- `async` 方法内同步抛出的异常与 `await` 已拒绝 `Promise` 产生的异常均统一转换为返回 `Promise` 的拒绝结果（不向同步调用点直接展开）。
- `try / catch / finally` 在跨越 `await` 时严格保持正常返回、异常抛出与清理块执行顺序：`finally` 总在方法 `Promise` 敲定（resolve 或 reject）前执行完毕。

## 5. 四维组合不变量（泛型 × 类 × 闭包 × 异步）

1. **求值顺序**：在 `await obj.method<U>(arg1, arg2)` 中，先求值接收者 `obj`，再从左到右求值 `arg1`、`arg2`，再进入异步方法体执行至首个挂起点，最后挂起等待返回的 `Promise`。
2. **身份与可见性**：异步方法内创建的闭包捕获 `this` 与外层装箱变量时，`await` 恢复前后对 `this` 字段及装箱变量的读写在同一微任务/任务因果链上严格保序。
3. **双后端一致性**：GoFork 与 C99 后端对上述四维组合产出完全一致的 stdout、退出码与异常语义。

## 6. 验证用例

- `tests/conformance/generics/monomorphization-and-constraints/`：泛型单态化与约束基础覆盖。
- `tests/conformance/generics/compositional-classes-closures-async/`：泛型类、泛型方法、泛型构造器工厂、闭包捕获 `this` 与可变装箱变量、`async`/`await` 与 `try/catch/finally` 四维组合双后端一致性对拍。
