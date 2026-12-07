# ADR / RFC 0009：一等类值（First-Class Classes）与构造器签名设计评估

- **状态**：Proposed / Deferred（Stage 22.4 架构评估；暂不纳入 NIR Schema 6）
- **日期**：2026-12-07
- **关联阶段**：Stage 22.4（`S22.4`）
- **涉及语法节点**：`ClassExpression`、`ConstructorType`（`new (...) => T`）、`ConstructSignature`（`{ new (...): T }`）、`MetaProperty`（`new.target`）

## 1. 背景与现状

截至 Stage 22.4，Tynel 已支持具名/默认导出 `ClassDeclaration`、单继承 `extends`、`abstract` 类、实例/静态字段、构造器、实例/静态方法、访问器（`get`/`set`）、ES 私有成员（`#field`/`#method`）以及 `static {}` 静态初始化代码块（`ClassStaticBlockDeclaration`）。

在当前编译管线中，类采用**纯静态具名降级模型**：

1. **无运行时类对象（No Runtime Class Object）**：每个 `DeclClass` 在 NIR 层被展开为一组具名函数（`$cls$<id>$<Name>$ctor`、`$cls$<id>$<Name>$init`、`$cls$<id>$<Name>$vcall$...`）与静态全局槽位（`$cls$<id>$<Name>$static$<field>`）。
2. **`new` 与 `instanceof` 的静态解析**：`NewExpression` 和 `BinaryExpression(instanceof)` 在能力检查（`compiler/capability`）和降低阶段（`compiler/lower`）均要求操作数直接解析到已知的 `DeclClass`（或静态导入/命名空间内的 `DeclClass`）。
3. **NIR Schema 6 冻结约束**：当前 `tynel-nir/6` 不包含一等可构造闭包（constructible function value）或动态原型/构造函数对象原语。

因此，以下 4 个 TypeScript AST 节点目前在语法覆盖矩阵（`tools/grammar-inventory/spec.go`）中处于未开放状态：

- `ClassExpression`（`const C = class [Name] { ... }`、`return class { ... }`）
- `ConstructorType`（`type Ctor<T> = new (...args: any[]) => T`）
- `ConstructSignature`（`interface Ctor<T> { new (...args: any[]): T }`）
- `MetaProperty`（`new.target` 与 `import.meta`）

## 2. 语义挑战与设计空间

### 2.1 `ClassExpression` 与闭包捕获

与顶层 `ClassDeclaration` 不同，`ClassExpression` 可出现在函数体、条件分支或表达式位置：

- **词法捕获**：类表达式的方法与构造器可能捕获外层函数的 `let`/`const` 局部变量（需复用现有的 `$box` 捕获机制，但每个类表达式的实例构造与方法分发均需携带环境指针或合成为工厂闭包）。
- **匿名与局部命名**：`const A = class B { ... }` 中，`B` 仅在类体内部可见；若类表达式每次求值都产生新的构造器身份，静态 `$classId` 分配与 `instanceof` 语义需要重新定义。
- **泛型与多态约束**：若 `ClassExpression` 出现在泛型函数内部（`function makeBox<T>() { return class { value!: T }; }`），单态化必须同时实例化内部类的类型布局与全套成员函数。

### 2.2 `ConstructorType` 与 `ConstructSignature`

允许将类本身作为值传递（例如工厂函数 `function create<T>(Ctor: new () => T): T { return new Ctor(); }`）需要解决：

1. **值表示模型**：
   - **方案 A（零 Schema 扩展的工厂包装降级）**：将 `DeclClass` 作为值引用时，在调用点合成为一个匿名构造器函数值 `(...args) => new Cls(...args)`；`new ctorExpr(...args)` 降级为普通间接函数调用 `OpCallExpr`。该方案无法直接支持 `x instanceof ctorExpr`（除非额外携带 `$classId` 元组），且无法直接兼容静态字段访问 `ctorExpr.staticProp`。
   - **方案 B（NIR Schema 7 一等类描述符）**：在 `tynel-nir/7` 中引入轻量的构造器值（包含 `$ctorFn` 与 `$classId` / 子树范围），使 `new expr()`、`expr instanceof C` 与多态工厂统一在同一运行时代数下。
2. **结构化类型兼容**：`ConstructorType`（`new (x: number) => Foo`）与普通函数类型（`(x: number) => Foo`）在 TypeScript 中互不兼容，必须在 `frontend.Type`、`compiler/sema` 与 `compiler/nir` 类型表中区分构造签名与调用签名。

### 2.3 `new.target`（`MetaProperty`）

在支持单继承的类中，`new.target` 用于判断实际被 `new` 的最派生类（如抽象基类检查或工厂分支）：

- 仅当存在一等类描述符或 `$init` 显式传入 `newTargetClassID` 时，`new.target` 才能在继承链中正确反映最派生构造器，而非硬编码当前类的 ID。

## 3. 决策与后续路线

1. **Stage 22.4 保持拒绝与延期**：在维持 NIR Schema 6（`tynel-nir/6`）与零 `src/runtime` 改动的前提下，Stage 22.4 不实现一等类值，继续通过 `cap.unsupported-syntax` 明确拒绝 `ClassExpression`、`ConstructorType`、`ConstructSignature` 与 `MetaProperty`。
2. **覆盖矩阵状态**：在 `tools/grammar-inventory/spec.go` 中将 `ClassExpression` 标记为 `deferred`（关联本 RFC `docs/decisions/0009-first-class-classes-rfc.md`），与 `ConstructorType`、`ConstructSignature`、`MetaProperty` 保持同一架构边界。
3. **未来重启条件（Stage 23+ / NIR Schema 7）**：若后续业务场景强依赖依赖注入容器、Mixin 工厂或动态类注册表，建议优先采用 **方案 B（NIR Schema 7 构造器描述符）**，在统一设计中一次性打通 `ClassExpression`、`ConstructorType`、`ConstructSignature` 与 `new.target`。
