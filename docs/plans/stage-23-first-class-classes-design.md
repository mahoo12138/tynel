# Stage 23 架构研究与设计提案：一等类值与构造器模型（First-Class Class Values & Constructor Model）

- **文档状态**：Architecture Research / Design Proposal（Stage 23 前置架构设计，面向 NIR Schema 7）
- **日期**：2026-12-08
- **前置背景**：[ADR / RFC 0009（一等类值与构造器签名设计评估）](../decisions/0009-first-class-classes-rfc.md)、[ROADMAP.md](../../ROADMAP.md)
- **目标范围**：`ClassExpression`、`ConstructorType`（`new (...) => T` / `abstract new (...) => T`）、`ConstructSignature`（`{ new (...): T }`）、`MetaProperty`（`new.target`），并明确 `CallSignature` 的架构边界
- **架构约束**：严守静态安全红线（零 `any`、零 `Proxy`、零动态原型链篡改、零 JS 反射、零不安全类型断言、零 Go 内部类型暴露、零 `src/runtime` 补丁），保持 SEMA 与 NIR 前后端解耦

---

## 1. 当前实现架构分析

截至 Stage 22 收口（NIR Schema 6，`tynel-nir/6-frozen`），Tynel 已支持具名/默认导出 `ClassDeclaration`、单继承 `extends`、`abstract class`、实例字段、静态字段、构造器与 `super()`、实例方法、静态方法、`get`/`set` 访问器、`#private` 私有成员以及 `static {}` 静态初始化块。

但当前类系统采用**纯静态具名降级模型（Static Named Lowering）**，类仅在编译期作为声明符号存在，运行时并不存在代表类本身的一等值。各层真实代码实现如下：

### 1.1 前端事实层（`compiler/frontend`）
- **声明模型**（`compiler/frontend/facts.go`）：类由 `DeclClass` 表达，其成员（`DeclConstructor`、`DeclMethod`、`DeclField`、`DeclStaticField`、`DeclStaticBlock`）通过 `Owner: cls.ID` 关联；继承关系通过静态字段 `BaseClass`、`BaseModule`、`BaseName`、`BaseTypeArgs` 记录。
- **类型摘要**（`compiler/frontend/type.go`）：`frontend.Type` 目前包含 `KindObject`、`KindFunction`、`KindNamed`、`KindRef`、`KindTypeParameter` 等类别，**不存在**独立的构造器类型（`KindConstructor`）或接口构造签名槽位。类实例类型直接表示为带 `Name` 的 `KindObject`。

### 1.2 独立语义层与能力层（`compiler/sema`、`compiler/capability`）
- **类校验**（`compiler/sema/check.go`）：`checkClasses()` 负责继承环路检测、具体子类对 `abstract` 方法的完备实现检查、覆写签名兼容性检查及 `super(...)` 调用检查。
- **静态构造与 `instanceof`**（`compiler/sema/check.go`、`compiler/capability/classes.go`）：
  - `NewExpression` 要求 `n.Children[0].Target > 0` 且命中 `classesByID[target]`（或内置 `Error` 家族），随后调用 `checkNewClassExpression()`。
  - `matchInstanceofCheck()` 要求 `rhs` 必须静态解析到 `classesByID[rhs.Target]` 或内置 `Error` 构造器。
  - `capability/capability.go` 在 `case "ClassExpression"` 处直接报 `cap.unsupported-syntax`；`ConstructorType`、`ConstructSignature` 与 `MetaProperty` 均处于 `deferred` 状态。
- **私有成员隔离**（`compiler/sema/private_access.go`）：`#private` 字段与方法在适配层被规范化重命名为 `$priv$<ownerID>$<raw>`，`checkPrivateAccess()` 仅凭 `c.currentClass == ownerID` 在编译期完成严格词法隔离，运行时退化为普通对象字段/具名函数。

### 1.3 Lowering 层（`compiler/lower/classes.go`、`generic_classes.go`、`accessors_generic_base.go`、`closures.go`）
- **继承树索引与统一对象布局**（`indexClasses()`、`registerHierarchyTypes()`）：
  - 对无继承且非 `Error` 子类的独立类，保持零开销 `nir.TypeKindObject`（不含 `$classId`）。
  - 对多类继承树（`len(classSubtree[rootID]) > 1`）或 `Error` 子类树，分配唯一的统一 `nir.TypeKindObject`，内置隐藏字段 `$classId: number`（以及 `Error` 子类额外的 `$err: Error`）与整棵树所有实例字段的并集。
- **静态函数与全局槽位展开**：
  - 继承树内的类生成 `$cls$<id>$<Name>$init($this, ...): void`（严格按 ECMA-262 顺序：`super()` 前语句 → `super()` → 参数属性 → 实例字段初始化 → `super()` 后语句）及 `$cls$<id>$<Name>$ctor(...): UnifiedObj`（`OpAlloc` → 写 `$classId` → 调 `$init` → 返回 `$this`）。
  - 静态字段降低为模块级 `nir.Global`（`$cls$<id>$<Name>$static$<field>`），与 `ClassStaticBlockDeclaration` 一同在 `initClassStatics()` 中按声明顺序执行。
  - 覆写方法与抽象方法由 `analyzeVirtualMethods()` / `lowerVirtualDispatch()` 生成受控虚分派函数 `$cls$<id>$<Name>$vcall$<method>`，内部对 `$this.$classId` 做静态 `if` 分支链分派。
- **静态 `new` 与 `instanceof`**：
  - `lowerClassNew()` 通过 `resolveClassRef()` 强制解析到静态 `DeclClass`，直接发射 `OpCall` 到 `$ctor`。
  - `lowerInstanceof()` 编译期展开 `l.classSubtree[targetCls.ID]`，生成 `$classId === id_1 || $classId === id_2 || ...` 的静态布尔比较链。
- **闭包与泛型现状**：
  - `compiler/lower/closures.go` 通过 `collectBoxedDecls()` 将被内层匿名函数捕获的可变 `DeclLet` 装箱为 `{ v: T }` 堆单元（`$box`），并由 `cloneBoxedForVar()` 支持 `for (let ...)` 每轮独立环境；捕获项通过 `OpClosure` 绑定到提升函数的前置形参。
  - `compiler/lower/generic_classes.go` 采用调用点单态化（`instantiateClassCtor` / `instantiateClassMethod`），上限为深度 `16`、总实例数 `256`。

### 1.4 NIR Schema 6 与双后端
- **NIR Schema 6**（`compiler/nir/nir.go`、`types.go`、`verify.go`）：冻结在 `tynel-nir/6-frozen`，含 7 个内置类型 ID（`1..7`）、13 种复合 `TypeKind`（无 `constructor`）、30 个表达式 Op、27 个语句 Op；由 Go `nir.Verify` 与纯 Tynel `tests/bootstrap/nir_checker/main.ts` 双重校验。
- **GoFork 后端**（`toolchain/go/overlay/cmd/compile/internal/tynel/`）：经 `goir_adapter.go` 直接把 NIR 映射为 Go 高层 IR（对象为 `*struct`，函数/闭包为 Go `func` 值），由 Go GC 托管全部堆指针，零 `src/runtime` 补丁。
- **C99 后端**（`internal/backend/c99/c99.go`、`compiler/abi/v2.go`）：遵循 `tynel-runtime-abi/2`，对象为带 `TynelObjectHeader` 的结构体，闭包为 `TynelClosure { TynelFnPtr code; void* env; }`，使用 64KB 分块、16 字节对齐的进程级 `tynel_global_arena` 分配并在 `atexit` 统一释放。

---

## 2. 现有实现限制与技术债

结合真实代码，当前静态降级模型在迈向一等类值时存在 7 项结构性限制与技术债：

1. **类没有运行时值表示与身份对象**：`DeclClass` 仅在 `resolveClassRef()` 中被作为编译期符号消费，一旦类标识符出现在变量初始化、函数实参、`return` 语句、数组或对象字面量中，无法生成任何合法 NIR 值。
2. **`$classId` 仅覆盖非泛型多类继承树**：`compiler/lower/classes.go:92` 的 `isHierarchyClass()` 明确对泛型基类返回 `false`（`if len(rootCls.TypeParams) > 0 { return false }`），且独立类没有 `$classId` 字段。这意味着独立类逃逸为运行时值后无法参与动态 `instanceof`，泛型类也无法统一接入运行时类身份体系。
3. **静态 `classSubtree` 展开无法支持动态类身份**：`lowerInstanceof()` 将继承判定静态展开为 `id_1 || id_2 || ...`，要求右操作数在编译期确定且子类集合封闭。若右操作数是函数参数 `Ctor` 或循环内求值的 `ClassExpression`，静态展开彻底失效。
4. **`$init` 链缺失 `new.target` 传播**：`lowerClassInit()` 签名固定为 `($this, params...): void`，父类构造器中无法得知实际触发 `new` 的最派生构造器身份。
5. **静态字段绑定在模块级单槽位 `nir.Global`**：对于顶层 `DeclClass` 合理，但对位于函数或循环内的 `ClassExpression`，每次求值必须拥有独立的静态字段实例，全局单槽位会导致不同求值轮次互相串改状态。
6. **闭包分析器未覆盖类体**：`closures.go` 中的 `collectBoxedDecls()` 与 `analyzeCaptures()` 仅识别 `ArrowFunction` 与 `FunctionExpression`，未将 `ClassExpression` 纳入词法捕获边界，且类实例方法尚未具备访问外层捕获环境的通道。
7. **类型系统缺失构造签名维度**：`frontend.Type`、`sema.Evaluator.AssignableTo` 和 `nir.TypeDef` 只有 `KindFunction` / `TypeKindFunction`，无法表达 `new (...) => T`、`abstract new (...) => T` 与普通函数 `(…) => T` 之间的互斥关系。

---

## 3. 方案 A / B / C 比较

针对运行时类值的核心表示模型，评估以下三种架构方案：

| 评估维度 | 方案 A：普通闭包包装构造器 | 方案 B：NIR Schema 7 一等类描述符（推荐） | 方案 C：构造器函数与静态元数据结构体组合 |
| --- | --- | --- | --- |
| **NIR 变更** | 零变更（复用 `TypeKindFunction` + `OpClosure`） | 最小扩展（+1 `TypeKindConstructor`，+3 Op） | 零新 Op（降级为 `TypeKindObject` 元组 `{ $ctor, $meta }`） |
| **区分构造调用与普通调用** | **无法区分**：`new C()` 与 `C()` 在 NIR 均为 `OpInvoke`，违反硬性约束 | **原生区分**：`OpConstruct` 仅接受非抽象 `constructor`，`OpInvoke` 仅接受 `function` | **仅前端区分**：NIR 层退化为普通对象字段读取 + `OpInvoke`，IR 验证器无法拦错 |
| **Constructor Identity (`===`)** | **失败**：`OpCompare` 不支持 `function`，且每次包装产生新闭包 | **原生支持**：`OpCompare` 比较描述符唯一身份指针 `meta` | 需比较 `$meta` 子字段，调用点易混同普通对象 |
| **动态 `instanceof`** | **无法支持**（除非额外旁路传参破坏签名） | **原生支持**：`OpInstanceOf` 沿只读 `parent` 链遍历，$O(\text{depth})$ | 需在每个 `instanceof` 点内联展开 `while` 遍历 IR，代码膨胀且难以维护 |
| **`ClassExpression` 多次求值身份** | 无法分配独立类 ID 与静态字段 | 每次 `OpClass` 分配新 `ClassMeta`（新 `class_id` + 独立 `statics`） | 可实现，但需暴露内部全局计数器与不透明字段约定 |
| **`abstract class` 值化与限制** | 无法传递抽象类作 `instanceof` / `abstract new` | `TypeDef.Abstract = true`，允许传递和 `instanceof`，NIR Verify 禁止 `OpConstruct` | 需在对象里放空占位闭包，失去 NIR 静态防呆 |
| **协变/逆变类型转换** | 依赖函数签名精确匹配，跨继承树向上转型难 | 保留同一 `meta` 指针 + 轻适配构造闭包，身份零丢失 | 不同对象布局结构体之间无法直接赋值，需频繁重包装且易破坏字段校验 |
| **GC 安全性与内存回收** | 良好 | **优秀**：全指针均 GC 可见，无全局 ID→Parent 映射表泄漏 | 若用整数 ID 查全局父表会导致动态类永不回收 |
| **双后端与独立 `nir-checker` 复杂度** | 低（但语义不完备） | **中低且边界清晰**：3 个原语语义正交，双后端与 `nir-checker` 易于保持一致 | 中高（Lowering 复杂、NIR 充斥脆弱的隐式 `$` 命名约定） |

### 结论与取舍
- **否定方案 A**：本质上是把类降级为普通函数，违背“明确区分构造器语义与普通函数调用语义”的核心原则，且无法完整支撑 `instanceof`、`===`、静态成员与 `abstract class`。
- **否定方案 C**：把类值编码为普通 `TypeKindObject` 虽然表面上“不改 Schema”，但把大量隐式约定（`$ctor`、`$meta`、`$parent`、`while` 展开）推入 Lowering，使 `nir.Verify` 和独立 `nir-checker` 失去对构造语义的类型守卫能力，违背前后端解耦原则。
- **推荐方案 B（NIR Schema 7 一等类描述符）**：以 **1 个新 `TypeKind` + 3 个最小正交原语** 在 IR 层建立清晰的构造器代数，同时吸收方案 C 的务实边界——**不引入运行时反射表、动态方法字典或动态原型链**，实例方法分派与 `#private` 隔离继续保持编译期静态化与受控 `$vcall$`。

---

## 4. 推荐的运行时类值模型

### 4.1 双层不可变描述符设计（`ClassMeta` + `ConstructorValue`）

为同时满足“**强类型构造调用**”、“**跨构造器签名的继承链遍历**”以及“**零不安全类型断言**”，将运行时类值拆分为两个紧密配合的逻辑层：

1. **身份与继承元数据 `ClassMeta`（签名无关、不可变）**：
   - `class_id: uint64`：全局唯一运行时类身份。
     - 静态顶层 `DeclClass`：编译期确定性分配 `1 .. N`（与现有 `cls.ID` 对齐；内置 `Error` 家族保留 `0..4`，自定义 `Error` 子类沿用偏移或直接统一为 `ClassMeta`）。
     - 动态 `ClassExpression`：运行时通过单调递增分配器分配 `>= 0x1_0000_0000`（`2^32` 以上空间，永不与静态 ID 冲突）。
   - `parent: *ClassMeta`：指向直接父类 `ClassMeta` 的只读指针；无基类时为 `nil`/`NULL`。**永不在运行时修改，彻底杜绝动态原型链篡改**。
   - `flags: uint32`：位标志（`FLAG_ABSTRACT = 1 << 0`、`FLAG_DYNAMIC = 1 << 1`、`FLAG_ERROR_SUBCLASS = 1 << 2`）。

2. **一等构造器值 `ConstructorValue`（强类型、对应 NIR `TypeKindConstructor`）**：
   - `meta: *ClassMeta`：指向上述不可变身份节点。
   - `ctor: Closure(newTarget: *ClassMeta, P1, ..., Pn) -> Inst`：指向构造器实现函数及其词法捕获环境 `env` 的闭包；当 `TypeDef.Abstract == true` 时为空（`nil`/`NULL`）。
   - `statics: *StaticsObj`（可选，仅当该类或构造签名暴露静态字段时存在）：指向该类本次求值对应的静态字段结构体指针。

```text
                  ┌──────────────────────────────────────┐
                  │  ConstructorValue (TypeKindConstructor) │
                  ├──────────────────────────────────────┤
                  │  meta    ─────────────────────────┐  │
                  │  ctor    ─► { code: $ctor, env }  │  │
                  │  statics ─► { static fields... }  │  │
                  └───────────────────────────────────│──┘
                                                      ▼
   ┌─────────────────────────┐          ┌───────────────────────────┐
   │  Instance Object        │          │  ClassMeta (Immutable)    │
   ├─────────────────────────┤          ├───────────────────────────┤
   │  $classDesc ────────────┼─────────►│  class_id : uint64        │
   │  $env (if closure cls)  │          │  parent   ───► BaseMeta   │
   │  $err (if Error sub)    │          │  flags    : uint32        │
   │  <user instance fields> │          └───────────────────────────┘
   └─────────────────────────┘
```

### 4.2 关键属性落地说明
- **Constructor Identity**：`A === B` 比较 `A.meta == B.meta`（指针相等即等价于 `class_id` 相等）。因此无论构造器值经过多少次变量赋值、参数传递，或是因协变/逆变向上转型包装了新的 `ctor` 适配闭包，只要保持同一 `meta` 指针，类身份恒定不变。
- **Instance Layout**：
  - 所有继承树类、动态 `ClassExpression` 类、以及以一等值形式逃逸（address-taken）的独立类，其 NIR `TypeKindObject` 统一注入只读隐藏字段 `$classDesc`（后端表示为 `*ClassMeta`）。
  - 既无继承、也未作为一等值逃逸的静态独立类，继续保留零开销布局（无 `$classDesc`）。
  - 现有 `$vcall$` 虚分派继续读取 `$classDesc->class_id`（与原 `$classId` 语义完全等价，无需多存一份重复字段）。
- **Static Fields & Static Initialization**：
  - 顶层 `DeclClass`：静态字段继续存放于模块级全局槽位（或单例静态结构体），在模块 `__init` 阶段按拓扑与声明顺序执行静态字段初始化和 `static {}` 代码块；其单例 `ClassDescriptor` 存放在只读全局槽位 `$cls$<id>$<Name>$desc`。
  - 局部/动态 `ClassExpression`：每次求值 `OpClass` 时，在堆/Arena 上分配独立的静态存储结构体，并**同步在当前控制流位置**按声明顺序执行该类的静态字段初始化与 `static {}` 代码块，确保副作用顺序严格符合 ECMA-262。
- **Private Member Metadata**：
  - `#private` 成员继续在编译期由前端与 SEMA 完成 `$priv$<ownerID>$<raw>` 词法归属检查。
  - **额外运行时品牌检查（Brand Check）**：对 `ClassExpression` 在循环中多次求值产生的不同类身份，若存在 `c1Instance.#secret` 被 `C2` 方法访问的场景（同一源码位置、不同运行时求值轮次），在私有成员访问点增加 `inst.$classDesc === currentClassMeta`（或祖先匹配）的轻量品牌校验，不匹配则抛出 `TypeError`，完全贴合 ES 私有品牌语义且无需运行时属性字典。

---

## 5. `ClassExpression` 语义设计

### 5.1 匿名类、局部命名类与作用域隔离
- **匿名类表达式**（`const A = class { ... }`）：生成合成内部名 `$cls_expr$<declID>`；类名不可在外部引用。
- **具名类表达式**（`const A = class B { static self() { return B; } }`）：
  - `B` 仅在类体内部（静态方法、实例方法、字段初始化器、`static {}` 块）可见，外部作用域不可见。
  - 在类体内部引用 `B` 时，直接读取当前 `OpClass` 绑定的局部只读描述符槽位（若在实例方法内引用，则通过 `$env` 或 `this.$classDesc` 对应捕获槽位取得），**保证内部 `B === A` 恒为 `true`**。

### 5.2 循环中多次求值的类身份语义
考虑如下代码：
```typescript
function makeCounterClass(step: number) {
  return class Counter {
    static created = 0;
    value = 0;
    constructor() { Counter.created += 1; }
    inc(): number { this.value += step; return this.value; }
  };
}
const C1 = makeCounterClass(1);
const C2 = makeCounterClass(2);
```
语义要求与实现机制：
1. **独立类身份**：`C1 !== C2`。每次执行到 `OpClass`（`ID == 0` 表示动态类）时，运行时调用单调原子计数器分配全新 `class_id` 并构造新的 `ClassMeta`。
2. **独立 `instanceof`**：`const a = new C1(); a instanceof C1 === true`，`a instanceof C2 === false`。因为 `a.$classDesc === C1.meta !== C2.meta`，沿 `parent` 链遍历绝不会命中 `C2.meta`。
3. **独立静态状态**：`new C1(); C1.created === 1`，而 `C2.created === 0`。因为每次 `OpClass` 分配了独立的 `statics` 结构体。
4. **继承自静态/动态基类**：若 `class Derived extends Base {}` 位于循环内，`OpClass` 的 `Parent` 操作数指向 `Base` 的描述符（`Base.meta`），因此 `new C1() instanceof Base === true` 且 `new C2() instanceof Base === true`，同时 `new C1() instanceof C2 === false`。

---

## 6. `ConstructorType`、`ConstructSignature` 与 `CallSignature` 设计

### 6.1 类型表示（`compiler/frontend/type.go` & `compiler/sema`）

严禁将 `ConstructorType` 混用为 `KindFunction`。在 `frontend.Type` 中新增构造器维度：

```go
const (
    KindConstructor Kind = "constructor"
)

// Signature 描述构造签名或调用签名（支持重载与泛型签名）。
type Signature struct {
    Abstract   bool     `json:"abstract,omitempty"`
    TypeParams []string `json:"typeParams,omitempty"`
    Params     []Field  `json:"params,omitempty"`
    Result     *Type    `json:"result,omitempty"`
}
```
- **`ConstructorType`**（`type NumberFactory = new (value: number) => Box<number>`、`type AbstractFactory = abstract new () => Base`）：表示为 `KindConstructor`，携带 `Abstract`、`Params`、`Result`（以及可选 `TypeParams`）。
- **`ConstructSignature`**（`interface Factory { new (value: number): Box<number>; version: string; }`）：在 `KindObject` 上新增 `ConstructSignatures []Signature` 字段；接口的静态属性与静态方法复用 `Properties` / `Methods`。
- **具名类值类型**：当 `DeclClass` 作为值表达式（而非类型位置）被引用时，SEMA 赋予其“类构造器类型”：由该类构造签名（`Abstract: cls.Abstract`、`Params: ctorParams`、`Result: cls.InstanceType`）与静态成员集合共同构成。

### 6.2 SEMA 类型兼容性与型变规则（`compiler/sema/types.go`）

在 `Evaluator.assignableTo()` 中新增 `KindConstructor` 与带 `ConstructSignatures` 对象的独立规则：

1. **构造器与普通函数严格互斥**：
   - `AssignableTo(KindFunction, KindConstructor) == false`
   - `AssignableTo(KindConstructor, KindFunction) == false`
   - 试图直接调用构造器值 `Ctor(1)` 报 `sema.not-callable`；试图对普通函数执行 `new fn(1)` 报 `sema.not-constructable`。
2. **`abstract` 构造约束**：
   - 具体构造器可赋值给抽象构造器：`{ abstract: false } <: { abstract: true }`。
   - 抽象构造器**不可**赋值给具体构造器：`{ abstract: true } </: { abstract: false }`。
   - 对 `abstract: true` 的构造器值执行 `new Ctor(...)` 报 `sema.abstract-instantiation`。
3. **参数逆变（Contravariant）与实参个数**：
   - `src` 必填参数数 `minSrcParams <= len(dst.Params)`（与 `KindFunction` 一致，允许多余可选/默认参数或忽略尾部参数）。
   - 对每个位置 `i < min(len(src.Params), len(dst.Params))`，要求 `AssignableTo(dst.Params[i].Type, src.Params[i].Type)`。
4. **返回类型协变（Covariant）**：
   - 与普通函数（`dst.Result == void` 可忽略返回值）不同，构造器必须返回实例对象，严格检查 `AssignableTo(src.Result, dst.Result)`。
5. **结构化 `ConstructSignature` 检查**：
   - 目标 `dst` 为带 `ConstructSignatures` 的 `KindObject` 时，要求 `src` 的每个所需构造签名均被 `src` 满足（支持多构造签名重载：对 `dst` 的每个构造签名 `ds`，存在 `src` 的至少一个构造签名 `ss` 满足 `ss <: ds`），且 `src` 具备 `dst` 要求的所有静态 `Properties` / `Methods`。
6. **构造器重载与泛型构造器**：
   - **构造器重载**：SEMA 阶段在 `checkNewExpr()` 按重载签名列表自上而下匹配，唯一实现体在 Lowering 层仍为单一 `$ctor`（联合参数类型）；若接口包含多个 `ConstructSignature`，按相同规则匹配最佳签名。
   - **泛型构造器边界**：
     - **支持（Rank-1 外层参数化）**：`function instantiate<T>(Ctor: new (x: number) => T): T { return new Ctor(42); }`。调用点 `instantiate(Box)` 单态化 `T = Box`，构造器值签名为具体类型 `new (x: number) => Box`。
     - **第一阶段受控拒绝（Rank-2 高阶泛型构造器值）**：`type PolyCtor = new <T>(x: T) => Box<T>` 作为运行时一等值传递时，由于 Tynel 采用静态单态化而非类型擦除，运行时无法按未知类型 `T` 动态合成新布局与新方法表，第一阶段在 `compiler/capability` 明确报错 `cap.unsupported-higher-rank-ctor`。

### 6.3 `CallSignature` 的架构边界

针对 ROADMAP 中的可调用对象接口：
```typescript
interface Callable {
  (value: number): string;
}
interface TaggedCallable {
  (value: number): string;
  tag: string;
}
```
本设计明确其与一等类值的边界关系：
1. **绝不共享 `TypeKindConstructor`**：`CallSignature` 描述的是函数调用能力（`fn(x)`），`ConstructSignature` 描述的是对象构造与类身份能力（`new C(x)`、`x instanceof C`）。两者在 TS 类型系统与运行时语义上严格正交。
2. **纯 `CallSignature`（无额外属性/静态成员）**：在 SEMA 层等价于 `KindFunction`，Lowering 层可直接复用现有 `TypeKindFunction`（`OpClosure` / `OpInvoke`），零 NIR 扩展。
3. **带属性的混合可调用对象（`TaggedCallable`）**：未来在独立 RFC 中可将 `KindObject.CallSignatures` 降低为带隐藏 `$call: TypeKindFunction` 字段的对象结构体，与 `ConstructorValue` 保持彻底解耦。Stage 23 **不实现** `CallSignature`，仅在 `frontend.Type` 预留 `CallSignatures` 字段位置以防后续数据结构返工。

---

## 7. `new` 构造语义、`instanceof` 与 `new.target` 设计

### 7.1 构造执行链路（覆盖 7 类场景）

| 场景 | SEMA 检查 | Lowering 策略 | 运行时行为 |
| --- | --- | --- | --- |
| **1. 静态已知类** `new Foo(a)` | `checkNewClassExpression`（禁止 `abstract`） | 快速路径：`OpCall` 直接调 `$cls$<id>$Foo$ctor($cls$<id>$Foo$desc, a)` | 零间接调用开销；实例 `$classDesc = Foo.meta` |
| **2. 动态变量构造器** `new C(a)` | 校验 `C` 为非抽象 `KindConstructor` | 发射 `OpConstruct(C, [a])` | 经 `C.ctor(C.meta, a)` 构造并返回实例 |
| **3. 函数参数构造器** `fn(C: new (x: number) => T)` | 同上，支持泛型单态化 `T` | 单态化后对具体 `C` 发射 `OpConstruct` | 支持传入任意静态类或动态 `ClassExpression` |
| **4. 工厂返回构造器** `new makeBox()(1)` | 推导工厂返回 `KindConstructor` | 先求值工厂得 `tmpCtor`，再发射 `OpConstruct(tmpCtor, [1])` | 携带工厂闭包 `env` 执行构造 |
| **5. 继承构造与 `super()`** | `checkDerivedConstructorSuper` | `$ctor` 分配统一对象、写入 `$classDesc = newTarget`，调用 `$init($this, newTarget, ...)`，`super()` 透传 `newTarget` | 严格遵守 ECMA-262 初始化顺序 |
| **6. 构造器重载与参数校验** | SEMA 重载解析 + 默认/可选/剩余参数补全 | 按匹配签名补齐默认参数 `undefined` / 打包剩余参数数组后调用唯一 `$ctor` | 参数个数与类型在编译期 100% 保证 |
| **7. `abstract class` 构造限制** | `sema.abstract-instantiation` 硬拒绝 | NIR Verify 拒绝 `OpConstruct` 目标为 `Abstract == true` 的类型 | 绝不会在运行时解引用空 `ctor` |

### 7.2 动态 `instanceof` 机制（`OpInstanceOf`）

重新设计 `lhs instanceof rhs` 使其同时覆盖静态类、跨模块导入类、动态构造器变量、`Error` 子类及联合类型：

1. **实例 Class ID / 描述符获取**：
   - 若 `lhs` 为类实例对象（带 `$classDesc` 字段），直接读取 `lhs.$classDesc`（类型为 `*ClassMeta`）。
   - 若 `lhs` 为内置 `Error` 或自定义 `Error` 子类：将现有 `TynelError.class_id` 升级或映射到内置 `Error` / `TypeError` / `RangeError` / `SyntaxError` / `ReferenceError` 的 5 个静态只读 `ClassMeta`（`TypeError.parent = Error.meta` 等）；自定义 `Error` 子类在 `OpErrorAttach` 时同步绑定其 `ClassMeta` 指针，从而使 `catch (e)` 中的 `e instanceof MyCustomError` 与动态 `e instanceof DynamicErrCtor` 走完全统一的路径。
   - 若 `lhs` 为联合类型：继续复用现有 `OpIs` + `OpUnwrap` 短路框架，仅对可能为对象/Error 的成员分支执行 `OpInstanceOf`。
2. **继承关系判定算法**（无动态原型链篡改）：
   ```c
   static uint8_t tynel_instanceof(const TynelClassMeta* inst_meta, const TynelClassMeta* target_meta) {
     if (!inst_meta || !target_meta) return 0;
     for (const TynelClassMeta* cur = inst_meta; cur != NULL; cur = cur->parent) {
       if (cur == target_meta) return 1;
     }
     return 0;
   }
   ```
   - 时间复杂度 $O(D)$（$D$ 为单继承链深度，生产代码通常 $D \le 6$），零堆分配、零哈希查找。
   - **静态与动态互操作**：顶层静态 `export class Base {}` 在 `__init` 中注册了全局只读描述符 `$cls$...$desc`，当动态 `const Sub = class extends Base {}` 创建时，`Sub.meta->parent` 直接指向 `Base.meta`。因此：
     - `new Sub() instanceof Base` → 沿 `parent` 命中 `Base.meta` → `true`
     - `const Alias = Base; new Sub() instanceof Alias` → `Alias.meta == Base.meta` → `true`
     - `const DynBase: abstract new () => Base = Base; new Sub() instanceof DynBase` → `true`
   - **静态优化保留**：若 `rhs` 是编译期已知静态独立类且 `lhs` 静态类型已确定为同一非继承类，Lowering 仍可直接常量折叠为 `true`（仅保留副作用求值）。

### 7.3 `new.target`（`MetaProperty`）设计

针对派生类构造时的 `new.target` 语义：
```typescript
abstract class Base {
  readonly createdByDerived: boolean;
  constructor() {
    this.createdByDerived = new.target !== Base;
  }
}
class Derived extends Base {}
```
实现机制：
1. **显式沿着继承构造链传递 `$newTarget`**：
   - 将继承树类的初始化函数签名扩展为：
     `$cls$<id>$<Name>$init($this: UnifiedObj, $newTarget: ClassMetaRef, params...): void`
   - 在最派生类构造器 `$ctor($newTarget, params...)` 中：
     - 若由 `new Derived(...)` 直接触发，调用方传入 `Derived` 的描述符作为 `$newTarget`；
     - `$ctor` 将 `$newTarget` 写入 `$this.$classDesc`，再原样传入 `$init($this, $newTarget, params...)`；
     - `Derived$init` 调用 `super(...)` 时，将收到的 `$newTarget` 原样透传给 `Base$init($this, $newTarget, ...)`。
   - 在任意层级构造器体内，`MetaProperty(new.target)` 直接降低为读取参数 `$newTarget`（构造器描述符引用），支持：
     - `new.target === Base` / `new.target !== Derived`（`OpCompare` 比较 `meta` 指针）；
     - `const ctor = new.target`（作为一等构造器值传递或存储）。
2. **作用域限制**：
   - SEMA 与 Capability 规定 `new.target` 仅允许出现在类构造器（以及构造器内的箭头函数，按词法捕获 `$newTarget`）中；顶层或普通函数内使用 `new.target` 在第一阶段直接给出稳定诊断（或静态求值为 `undefined`），因为 Tynel 禁止对普通函数执行 `new fn()`。

---

## 8. 泛型与闭包捕获设计

### 8.1 `ClassExpression` 的闭包捕获（复用 `$box` 机制）

以任务给定示例说明完整降级链路：
```typescript
function createCounterClass(start: number) {
  let offset = 1;
  return class Counter {
    value = start + offset;
    inc(): number { offset += 1; this.value += 1; return this.value; }
    getValue(): number { return this.value; }
  };
}
```
1. **扩展扫描边界（`compiler/lower/closures.go`）**：
   - `collectBoxedDecls()` 将 `ClassExpression` 纳入词法作用域栈（与 `ArrowFunction`、`FunctionExpression` 同级）。上例中可变 `let offset` 被内层 `Counter` 捕获，因此自动装箱为 `$box` 堆单元 `{ v: number }`；若 `ClassExpression` 位于 `for (let i = 0; ...)` 循环体内，复用 `cloneBoxedForVar()` 每轮克隆新堆单元。
   - `analyzeCaptures()` 扫描 `ClassExpression` 的全部成员（构造器、实例字段初始化器、实例方法、getter/setter、静态字段初始化器、`static {}` 块），收集去重后的自由变量集合（不可变参数 `start: number`、可变堆单元 `offset: *Cell_number`、以及若外层是方法时的 `this`）。
2. **共享环境布局（零 `void*` 强类型方案）**：
   - 为每个捕获非空的 `ClassExpression` 在 NIR 类型表合成一个具名环境对象类型 `$cls_env$<id>`（普通 `nir.TypeKindObject`，字段为捕获项列表 `{ start: number, offset: *Cell_number }`）。
   - 在 `ClassExpression` 求值点，先通过 `OpObject` 分配唯一的 `$env` 实例，再将其作为 `OpClass` 的捕获项传入。
   - **构造器与实例方法共享环境**：
     - 构造器 `$ctor` 的前置捕获参数接收 `$env`；
     - 类实例对象的 NIR `TypeKindObject` 注入隐藏只读字段 `$env: $cls_env$<id>`，在 `$ctor` 分配 `$this` 后立即执行 `OpSetField($this, "$env", $cap_env)`；
     - 实例方法 `inc($this)` 通过 `OpField($this, "$env")` 读取共享环境，再通过 `OpField` / `OpSetField` 读写 `offset.v`；
     - 静态方法与 `static {}` 块直接通过 `OpClass` 绑定的捕获参数访问同一个 `$env`。
3. **生命周期关联**：
   - `ClassDescriptor.ctor.env` 持有 `$env` 指针；每个实例的 `$this.$env` 也持有同一 `$env` 指针。
   - 即使外层函数 `createCounterClass` 已经返回，只要类值本身或任意一个实例仍然存活，`$env` 及其内部所有 `$box` 堆单元对 Go GC 均完全可见；全部不可达后自动回收。C99 后端则由 `tynel_global_arena` 统一托管。

### 8.2 泛型类表达式（`Generic Class Expressions`）

针对示例：
```typescript
function createBox<T>() {
  return class Box {
    value: T;
    constructor(value: T) {
      this.value = value;
    }
  };
}
const NumBox = createBox<number>();
const StrBox = createBox<string>();
```
1. **SEMA 类型推导**：
   - `createBox<T>()` 的返回类型在 SEMA 中表示为 `KindConstructor{ Params: [{ name: "value", type: T }], Result: KindObject{ Name: "Box", Properties: [{ name: "value", type: T }] } }`。
   - 调用 `createBox<number>()` 时，SEMA 将 `T` 替换为 `number`，得到 `NumBox: new (value: number) => { value: number }`；`createBox<string>()` 得到 `StrBox: new (value: string) => { value: string }`。
2. **单态化与类身份正交性**：
   - Tynel Lowering 对 `createBox<number>` 与 `createBox<string>` 分别生成单态化函数 `createBox$1` 与 `createBox$4`。
   - 每次单态化内部都为 `Box` 生成独立的 NIR 实例对象类型（`Box$1 { $classDesc, value: number }`、`Box$4 { $classDesc, value: string }`）、独立的 `$ctor`（`$cls$<id>$Box$ctor$1`、`$cls$<id>$Box$ctor$4`）与成员函数。
   - 每次运行时调用 `createBox$1()` 或 `createBox$4()` 都会执行 `OpClass`（`ID: 0`），分配全局唯一的运行时 `class_id`。
   - 因此：**同一源码位置的不同类型实例化（`NumBox` vs `StrBox`）必然拥有不同的编译期布局与不同的运行时类身份**；即便相同类型实参调用两次（`createBox<number>()` vs `createBox<number>()`），也产生不同的类身份。
3. **同步清理现有泛型继承技术债**：
   - 将 `compiler/lower/classes.go` 中 `isHierarchyClass()` 禁止泛型基类的限制重构为“单态化实例按实际继承树注册 `$classDesc`”，使 `class Derived<T> extends Base<T>` 同样支持一等类值与动态 `instanceof`。

---

## 9. NIR Schema 7 变更提案

在不修改当前冻结的 NIR Schema 6（`tynel-nir/6-frozen`）的前提下，提出向后兼容的 **NIR Schema 7（`tynel-nir/7`）** 最小原语设计。

### 9.1 新增类型种类（+1 `TypeKind`）

在 `compiler/nir/types.go` 新增：
```go
const TypeKindConstructor = "constructor"
```
在 `TypeDef` 中新增 2 个可选字段（仅当 `Kind == TypeKindConstructor` 时允许出现）：
```go
type TypeDef struct {
    // ... 现有 Schema 6 字段保持不变 ...
    Abstract bool `json:"abstract,omitempty"` // 仅 constructor 使用：是否为抽象构造器
    Statics  int  `json:"statics,omitempty"`  // 仅 constructor 使用：可选静态字段对象类型 ID（0 表示无静态字段）
}
```
- `Params []int` 与 `Result int` 直接复用 `TypeDef` 现有字段。
- 校验规则：`Result` 必须为有效的 `TypeKindObject` 或 `TypeKindError`（不允许为 `TypeVoid`）；若 `Statics != 0`，必须指向有效的 `TypeKindObject`。

### 9.2 新增最小操作原语（+1 Stmt Op，+2 Expr Op）

严守最小原语原则，仅新增 3 个操作码（共 28 个 Stmt Op、32 个 Expr Op）：

| 操作码 | 分类 | 字段形状 | 语义与校验规则 |
| --- | --- | --- | --- |
| **`OpClass`** (`"class"`) | Stmt | `Name`, `Type` (`constructor`), `Function` (底层 `$ctor` 提升函数名，abstract 可为空), `Items` (捕获项列表), `Parent` (可选 `*Expr`, `constructor`), `Value` (可选 `*Expr`, 静态对象初始值), `ID` (int：`>0` 静态类 ID，`0` 动态运行时分配) | 创建一等类描述符并绑定到局部名 `Name`。校验：非抽象类时 `Function` 必须存在，且其参数表必须严格匹配 `[ClassMeta(newTarget)?, Items..., def.Params...]`，返回类型匹配 `def.Result`；若指定 `Parent`，其类型必须为 `constructor`；若指定 `Value`，其类型必须匹配 `def.Statics`。 |
| **`OpConstruct`** (`"construct"`) | Expr | `Callee *Expr`, `Args []Expr`, `Type int` | 通过运行时构造器值执行 `new Callee(...Args)`。校验：`Callee` 类型必须为 `constructor` 且 `Abstract == false`；`Args` 数量与类型严格匹配 `def.Params`；`Type == def.Result`。 |
| **`OpInstanceOf`** (`"instanceof"`) | Expr | `Left *Expr`, `Right *Expr` | 动态检查 `Left` 是否为 `Right` 或其派生类的实例。校验：`Left` 必须为 `object` 或 `error`；`Right` 必须为 `constructor`（允许 `Abstract == true`）；表达式结果类型固定为 `TypeBool`。 |

附加对现有 Op 的 2 处精确扩展：
1. **`OpCompare`（`===` / `!==`）**：允许两侧同为 `TypeKindConstructor` 时比较 `meta` 身份（与现有 `object` 引用比较一致）。
2. **`OpField` / `OpSetField`**：当 `Operand`/`Object` 为 `TypeKindConstructor` 且 `def.Statics != 0` 时，允许按属性名读写其静态结构体字段（避免额外引入 `OpStaticField` / `OpSetStaticField`）。

### 9.3 NIR Schema 7 代码示例与完整执行链路

以下源码：
```typescript
function makeCounter(step: number) {
  return class Counter {
    value: number;
    constructor(init: number) { this.value = init; }
    next(): number { this.value += step; return this.value; }
  };
}
const C = makeCounter(5);
const inst = new C(10);
const ok = inst instanceof C;
```
对应的 NIR Schema 7 核心片段：
```json
{
  "schemaVersion": 7,
  "types": [
    { "id": 8, "kind": "object", "name": "$cls_env$1",
      "properties": [{ "name": "step", "type": 1 }] },
    { "id": 9, "kind": "object", "name": "Counter",
      "properties": [
        { "name": "$env", "type": 8 },
        { "name": "value", "type": 1 }
      ] },
    { "id": 10, "kind": "constructor", "params": [1], "result": 9 }
  ],
  "entry": "__main",
  "functions": [
    {
      "name": "$cls$1$Counter$ctor",
      "params": [
        { "name": "$cap_env", "type": 8 },
        { "name": "init", "type": 1 }
      ],
      "result": 9,
      "body": [
        { "op": "alloc", "name": "$this", "type": 9 },
        { "op": "setField", "object": { "op": "local", "name": "$this" }, "name": "$env", "value": { "op": "param", "name": "$cap_env" } },
        { "op": "setField", "object": { "op": "local", "name": "$this" }, "name": "value", "value": { "op": "param", "name": "init" } },
        { "op": "return", "value": { "op": "local", "name": "$this" } }
      ]
    },
    {
      "name": "makeCounter",
      "params": [{ "name": "step", "type": 1 }],
      "result": 10,
      "body": [
        { "op": "object", "name": "$env", "type": 8,
          "fields": [{ "name": "step", "value": { "op": "param", "name": "step" } }] },
        { "op": "class", "name": "$cls_val", "type": 10, "id": 0,
          "function": "$cls$1$Counter$ctor",
          "items": [{ "op": "local", "name": "$env" }] },
        { "op": "return", "value": { "op": "local", "name": "$cls_val" } }
      ]
    },
    {
      "name": "__main",
      "params": [],
      "result": 3,
      "body": [
        { "op": "let", "name": "C", "value": { "op": "call", "function": "makeCounter", "args": [{ "op": "number", "bits": "0x4014000000000000" }] } },
        { "op": "let", "name": "inst", "value": { "op": "construct", "callee": { "op": "local", "name": "C" }, "args": [{ "op": "number", "bits": "0x4024000000000000" }], "type": 9 } },
        { "op": "let", "name": "ok", "value": { "op": "instanceof", "left": { "op": "local", "name": "inst" }, "right": { "op": "local", "name": "C" } } },
        { "op": "print", "value": { "op": "local", "name": "ok" } },
        { "op": "return" }
      ]
    }
  ]
}
```
*(注：当后端编译 `OpAlloc` 分配带有类身份的实例时，`$this.$classDesc` 由 `OpConstruct` 包装器或在 `$ctor` 接收的隐式 `$newTarget` 写入，保证实例头始终指向最派生 `ClassMeta`。)*

### 9.4 校验器一致性与序列化兼容
- **Go `nir.Verify`（`compiler/nir/verify.go`）与 `codec.go`**：严格校验 `TypeKindConstructor` 字段白名单及 3 个新 Op 的类型安全不变式。
- **纯 Tynel 独立 `nir-checker`（`tests/bootstrap/nir_checker/main.ts`）**：
  - 将 `schemaVersion` 合法集合从 `1..6` 扩展为 `1..7`；
  - `VALID_TYPE_KINDS` 新增 `"constructor"`；
  - 类型引用第二趟扫描新增校验 `statics` 字段；
  - `walkStmts` 新增校验 `op === "class"` 引用的 `function`、`parent`、`items`、`value`；
  - `countExprsAndCheck` 新增遍历 `construct`（`callee`、`args`）与 `instanceof`（`left`、`right`）。
- **版本迁移（`compiler/nir/version.go`）**：`SchemaVersion` 升级为 `7`，`MinReadableSchemaVersion` 仍保持 `1`，`Migrate()` 在 `case 6` 增加无损升级至 `7` 的 fallthrough 规则，所有历史 Schema 1..6 NIR 文件均可平滑读取。

---

## 10. GoFork 与 C99 双后端设计

### 10.1 GoFork 后端设计（`toolchain/go/overlay/cmd/compile/internal/tynel/`）

1. **类型映射（零 Go 内部类型暴露、零 `src/runtime` 补丁）**：
   - 在生成包内合成通用身份结构体：
     ```go
     type tynelClassMeta struct {
         id     uint64
         parent *tynelClassMeta
         flags  uint32
     }
     ```
   - 每个 `TypeKindConstructor`（ID = `T`）映射为强类型指针结构体：
     ```go
     type tynelCtor_T struct {
         meta    *tynelClassMeta
         ctor    func(newTarget *tynelClassMeta, p0 P0, ...) InstType // abstract 时为 nil
         statics *StaticsType                                         // 可选
     }
     ```
   - 凡需类身份的对象类型（`tynelObj_K`）首个隐藏字段为 `$classDesc *tynelClassMeta`。
2. **指令生成（经 `goir_adapter.go`）**：
   - `OpClass`：
     - 静态类（`ID > 0`）：分配一次 `*tynelClassMeta{id: uint64(ID), parent: parentMeta, flags: flags}` 并存入全局槽位。
     - 动态类（`ID == 0`）：调用 `runtime/tynelrt.NextClassID()`（基于 `sync/atomic.AddUint64`，起始 `1 << 32`）获取唯一 `id`，分配新 `*tynelClassMeta`；用 `irNewClosureFunc` 封装捕获项 `Items` 生成 `ctor` 闭包；组装 `*tynelCtor_T`。
   - `OpConstruct`：生成直接方法调用 `callee.ctor(callee.meta, args...)`。
   - `OpInstanceOf`：调用包内生成的 6 行纯 Go helper `tynelInstanceOf(left.$classDesc, right.meta)`，零 `reflect`、零 `unsafe`。
   - `OpCompare`（`===`/`!==`）：直接比较 `left.meta == right.meta`。
3. **GC 内存管理**：
   - `*tynelClassMeta`、`*tynelCtor_T`、`ctor` 闭包环境、`*StaticsType` 及实例 `$classDesc` 全部为标准 Go GC 可见指针。一旦某次循环求值产生的动态类及其全部实例不再被引用，Go GC 自动回收整棵对象图。

### 10.2 C99 后端设计（`internal/backend/c99/c99.go`）

1. **结构体布局（严格符合 C99 `-pedantic-errors`）**：
   ```c
   typedef struct TynelClassMeta {
     TynelObjectHeader header;
     uint64_t class_id;
     const struct TynelClassMeta* parent;
     uint32_t flags;
   } TynelClassMeta;

   typedef struct TynelConstructor {
     const TynelClassMeta* meta;
     TynelClosure ctor;   /* code: Inst (*)(void* env, const TynelClassMeta* newTarget, ...) */
     void* statics;
   } TynelConstructor;
   ```
2. **代码生成策略**：
   - **静态顶层类**：`TynelClassMeta` 直接发射为文件作用域 `static const TynelClassMeta tynel_cls_meta_<id>`，零运行时分配。
   - **动态 `ClassExpression`**：在 `tynel_global_arena` 中分配 `TynelClassMeta`、`TynelEnv_<idx>`（复用现有 `OpClosure` 的 thunk 生成模板）与 `statics`，使用单调静态计数器 `static uint64_t tynel_next_class_id = 0x100000000ULL;` 递增分配 `class_id`。
   - **构造调用 `OpConstruct`**：为每个 `TypeKindConstructor` 类型 ID 生成强类型静态分派函数 `tynel_construct_<typeID>(TynelConstructor _c, ...)`（与现有 `tynel_invoke_<typeID>` 完全对称），内部调用 `((fnPtr)_c.ctor.code)(_c.ctor.env, _c.meta, ...)`。
   - **动态 `instanceof`**：发射静态 helper `tynel_instanceof(inst->f__u24qclassDesc, rhs.meta)` 沿 `parent` 指针循环比对。
3. **Arena 复用与生命周期**：
   - 完整复用现有 `tynel_global_arena`（64KB chunk + 16 字节对齐 + `atexit` 释放），不引入新的内存分配器依赖。

### 10.3 双后端第一阶段能力矩阵对比

| 能力项 | GoFork 后端 | C99 后端 | 说明 |
| --- | --- | --- | --- |
| 顶层类一等值化、赋值、传参、返回 | Full | Full | 双后端完全一致 |
| 动态 `new Ctor(...)` & `OpConstruct` | Full | Full | 双后端完全一致 |
| 动态 `instanceof` & 静态/动态互操作 | Full | Full | 均采用只读 `parent` 链遍历 |
| 单继承 + `super()` + `new.target` | Full | Full | `$newTarget` 显式透传 |
| `ClassExpression` 闭包捕获（`$box`） | Full | Full | 复用现有 `$box` 与 thunk 机制 |
| 单态化泛型类表达式 | Full | Full | 编译期单态化，后端无感知 |
| 长期运行循环内高频创建动态类的内存回收 | Full（Go GC） | **Limited（短生命周期 Arena）** | C99 沿用 `arena-short-lived` 约束，进程退出前不单独回收旧动态类描述符 |
| `async` 方法 / `OpNative` 标准库交互 | Full | Unsupported | 沿用现有 C99 后端矩阵边界 |

---

## 11. Runtime ABI 影响评估

### 11.1 Runtime ABI v1（GoFork：`compiler/abi/abi.go`）
- **零破坏性变更**：现有 `number`、`boolean`、`string`、`object`、`array`、`tuple`、`union`、`function` 布局完全不变。
- **增量扩展**：
  - 在 `runtime/tynelrt` 新增 1 个纯 Go 原子函数 `NextClassID() uint64`（约 5 行代码，零 `unsafe`、零 `reflect`、纯 `CGO_ENABLED=0` 五平台兼容）。
  - 在 `compiler/abi/abi.go` 快照中新增 `constructor` 值布局条目（描述 `meta`、`ctor`、`statics` 的 GC 可见指针契约），无需触碰 Go `src/runtime`。

### 11.2 Runtime ABI v2（C99：`compiler/abi/v2.go`）
- **向后兼容增量**：在 `EmitCHeader()` 中追加 `TynelClassMeta` 与 `TynelConstructor` 两个 C99 结构体定义，复用现有 `TynelObjectHeader`、`TynelClosure` 与 `TynelAllocator`，无需改动 `TynelAllocator` 接口签名或退出码体系（沿用 `0..8`）。
- 建议随 NIR Schema 7 同步将 ABI 规范快照标记为 `tynel-runtime-abi/2`（兼容增量）或 `tynel-runtime-abi/3`（若与后续其他 Schema 7 变更合并发布，推荐单独以 ADR 锁定版本号）。

---

## 12. 实施阶段划分（建议实施顺序）

为降低跨层改动风险并保证每个切片均可独立回归，建议拆分为 **5 个渐进子阶段（S23.1 – S23.5）**：

| 阶段 | 核心内容 | 主要涉及包 | 里程碑验证 |
| --- | --- | --- | --- |
| **S23.1：NIR Schema 7 协议与校验器底座** | 升级 `SchemaVersion = 7`（保留 Schema 1..6 迁移）；新增 `TypeKindConstructor`、`OpClass`、`OpConstruct`、`OpInstanceOf`；同步更新 Go `nir.Verify`、`codec.go`、纯 Tynel `nir-checker` 及双后端 `FeatureMatrix` | `compiler/nir`、`tests/bootstrap/nir_checker`、`internal/backend/nircheck` | Schema 6→7 迁移单测、`nir.Verify` 与 `nir-checker` 一致性测试全绿 |
| **S23.2：前端 Facts 与 SEMA 构造器类型系统** | `bridge/tsgo/_adapter` 透传 `ClassExpression`、`ConstructorType`、`ConstructSignature`、`MetaProperty(new.target)`；`frontend.Type` 新增 `KindConstructor` / `ConstructSignatures`；`compiler/sema` 实现构造器型变、`abstract` 检查、与 `KindFunction` 互斥校验、动态 `new`/`instanceof` 检查与缩窄 | `bridge/tsgo/_adapter`、`compiler/frontend`、`compiler/sema`、`compiler/capability` | `TYNEL_CHECKER=sema` 与 `tsgo` 差分测试覆盖构造器型变、抽象类、重载与报错场景 |
| **S23.3：顶层类一等值化 + `new.target` + 双后端打通** | 顶层 `DeclClass` 在 `__init` 生成单例 `ClassDescriptor`；继承链 `$init` 透传 `$newTarget`；GoFork overlay 与 C99 后端实现 `TypeKindConstructor`、`OpClass`、`OpConstruct`、`OpInstanceOf`；打通静态类变量赋值、工厂传参、动态 `new`/`instanceof` 与 `new.target` | `compiler/lower`、`toolchain/go/overlay/.../tynel`、`internal/backend/c99`、`compiler/abi` | 双后端差分 + Node.js 差分通过；全套现有 Stage 0–22 测试零回归 |
| **S23.4：`ClassExpression` 闭包捕获与循环独立身份** | 扩展 `closures.go` 支持 `ClassExpression` 词法捕获与 `$box`；实现动态 `class_id` 分配、独立 `statics` 与 `static {}` 同步执行、具名类表达式内部绑定及私有品牌检查 | `compiler/lower`、`runtime/tynelrt` | 循环内类身份隔离、闭包共享修改、私有品牌越权拒绝等端到端测试双后端通过 |
| **S23.5：泛型类表达式、自举回归与 Grammar Inventory 同步** | 打通泛型函数内 `ClassExpression` 单态化及泛型继承 `$classDesc`；更新 `tools/grammar-inventory` 将 4 个节点由 `deferred` 迁至 `supported`；跑通 Stage 0/1/2 自举与全平台 CI 压测 | `compiler/lower/generic_classes.go`、`tools/grammar-inventory`、`docs/language/*` | `go run ./tools/grammar-inventory --check` 零漂移；`GOGC=1` / `-race` / ASan 压测全绿 |

---

## 13. 迁移与兼容性策略

1. **Schema 6 平滑过渡**：在 S23.1–S23.2 期间，不触发一等类值特性的源码可继续产出完全合法的 Schema 7 模块（与 Schema 6 结构等价）；`nir.Migrate()` 自动将历史 Schema 1..6 快照无损升版至 Schema 7。
2. **零性能回退（Pay-as-you-go）**：
   - 仅当静态 `DeclClass` 属于继承树、被作为值引用（逃逸）、或被 `ClassExpression` 声明时，才注入 `$classDesc` 与 `OpClass` 描述符；
   - 静态已知的 `new Foo(...)` 与非逃逸独立类继续走直接 `OpCall` 快速路径，保持既有零额外开销。
3. **跨模块合并兼容（`compiler/merge`）**：跨模块 `import { Base } from "./base.ts"` 导出类值时，依赖模块在拓扑排序后先于使用方完成 `$cls$<id>$Base$desc` 初始化，跨模块引用直接读取同一全局只读描述符槽位，保证全程序单一身份。
4. **工具链与诊断稳定**：`fmt`、`doc`、`lsp` 需同步适配 `ClassExpression` 与 `ConstructorType` 展示；未开放的高阶泛型构造器值（Rank-2）继续输出稳定能力错误码 `cap.unsupported-higher-rank-ctor`，不发生内部崩溃。

---

## 14. 风险清单

| 编号 | 风险描述 | 影响等级 | 缓解策略 |
| --- | --- | --- | --- |
| **R1** | **协变/逆变向上转型破坏构造器身份**：将 `DerivedCtor` 赋值给 `new () => Base` 时，若重新包装闭包而未复用原 `meta` 指针，会导致 `Alias === Derived` 失败或 `instanceof` 失效 | 高 | 强制约定任何构造器适配包装仅替换 `ctor` 转发闭包，**必须原样拷贝 `meta` 指针**；写入 NIR Verify 与 Conformance 必测项 |
| **R2** | **泛型类单态化与动态类身份交互复杂度**：泛型继承树（`class B<T> extends A<T>`）在当前 `isHierarchyClass()` 中被跳过，重构可能影响既有泛型类测试 | 中高 | 在 S23.5 单独推进，先用 S23.3 稳定非泛型继承树，再以属性测试与差分测试覆盖泛型基类 |
| **R3** | **独立 `nir-checker` 与 Go `nir.Verify` 校验漂移**：纯 Tynel `nir-checker` 目前校验粒度较粗，新增 Schema 7 节点后可能漏检 | 中 | 在 S23.1 同步扩展 `tests/bootstrap/nir_checker/main.ts` 与 `compiler/nir/conformance_test.go` 的正反例矩阵，CI 双向断言一致 |
| **R4** | **C99 后端短生命周期 Arena 内存增长**：循环内高频求值 `ClassExpression` 在 C99 进程退出前不会释放旧 `TynelClassMeta` 与 `statics` | 中 | 在 `FeatureMatrix` 与兼容性文档明确标注 C99 `arena-short-lived` 边界；生产长运行服务统一走 GoFork（Go GC） |
| **R5** | **私有成员在循环动态类间的跨实例品牌隔离**：同一源码位置 `ClassExpression` 的两次求值共享静态 `ownerID`，仅靠 `$priv$<ownerID>$<raw>` 编译期命名无法拦截 `C1` 实例传入 `C2` 静态方法 | 中 | 在 S23.4 为动态 `ClassExpression` 的 `#private` 访问生成 `inst.$classDesc === currentMeta` 轻量运行时品牌校验，不匹配抛出 `TypeError` |
| **R6** | **`bridge/tsgo` 适配层对复杂 `ConstructSignature` 的摘要保真度**：接口同时包含重载构造签名与静态属性时，需防止 `facts.go` 截断或丢失 `abstract` 标记 | 中 | S23.2 先补齐 `bridge/tsgo/_adapter/facts_test.go` 黄金快照测试，再接入 SEMA |

---

## 15. 可执行验收标准

Stage 23 全部实施完成后，须满足以下可机器执行的验收门禁：

1. **核心功能端到端矩阵（GoFork + C99 + Node.js 三方差分一致）**：
   - 类赋值变量、作为参数传递、工厂函数返回、存入数组/对象并执行 `new` 与 `instanceof`；
   - `ClassExpression` 匿名类与具名类（含内部自引用、外部不可见校验）；
   - 循环内多次求值 `ClassExpression`：`C1 !== C2`、`new C1() instanceof C1 === true`、`new C1() instanceof C2 === false`、静态字段 `C1.count` 与 `C2.count` 相互隔离；
   - 闭包捕获：捕获 `const`、可变 `let`（`$box`）、`for (let i)` 每轮独立环境，构造器与实例方法共享同一环境且修改互相可见；
   - 继承链 + `super()` + `new.target`：多层派生类中 `new.target` 精确等于最派生构造器，动态 `class extends Base` 与跨模块导入基类互操作正常；
   - `abstract class`：可赋值给 `abstract new (...) => T`、可用于 `instanceof`，直接 `new` 触发编译期拒绝；
   - 泛型类表达式：`createBox<number>()` 与 `createBox<string>()` 布局与类身份均独立，类型安全。
2. **类型系统与负向诊断门禁（`TYNEL_CHECKER=sema` 与默认模式一致）**：
   - `ConstructorType` 与 `FunctionType` 互赋报错；普通函数 `new fn()` 报错；构造器值直接 `Ctor()` 报错；
   - 构造器参数逆变、返回类型协变、必填参数个数与 `abstract` 方向性规则全部通过正反用例；
   - 动态类 `#private` 跨求值实例品牌检查抛出 `TypeError`；
   - 高阶泛型构造器值（Rank-2）给出稳定能力错误码 `cap.unsupported-higher-rank-ctor`。
3. **NIR Schema 7 与自举验证**：
   - `go test ./compiler/nir/...` 与纯 Tynel `nir-checker` 对 Schema 1..7 全部正反用例裁决 100% 一致；
   - Stage 0 → Stage 1 → Stage 2 编译器自举闭环全绿。
4. **工程质量与覆盖矩阵门禁**：
   - `go run ./tools/grammar-inventory --check` 零漂移，`ClassExpression`、`ConstructorType`、`ConstructSignature`、`MetaProperty`（`new.target`）状态准确反映；
   - `GOGC=1`、`-race`（GoFork）与 ASan/UBSan（C99）压测无竞态、无悬空指针、无泄漏；
   - `darwin/arm64`、`linux/amd64`、`windows/amd64` 全平台 CI 全绿。

---

## 附录：尚未解决的开放问题（供后续 RFC 评审讨论）

1. **`import.meta`（`MetaProperty` 的另一半）**：`MetaProperty` AST 节点同时涵盖 `new.target` 与 `import.meta`。Stage 23 建议仅开放 `new.target`，`import.meta`（如 `import.meta.url`）涉及静态模块路径与可复现构建安全边界，应单独评估。
2. **动态 `extends` 表达式（`class Sub extends getBase()`）**：若基类来自运行时表达式（Mixin 模式），父类实例字段布局在编译期未知，与 Tynel 静态定长对象布局冲突。Stage 23 第一阶段仅支持 `extends` 指向编译期已知静态类（或其单态化实例），动态 Mixin 需待更通用的结构接口/trait 布局 RFC 再议。
3. **Runtime ABI 版本号治理**：C99 后端新增 `TynelClassMeta` / `TynelConstructor` 属于纯增量结构，是保持 `tynel-runtime-abi/2`（次版本兼容）还是随 Schema 7 同步升至 `tynel-runtime-abi/3`，建议在 S23.1 启动前通过 ADR 正式锁定。
