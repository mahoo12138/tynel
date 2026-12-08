# Stage 23 架构研究与设计提案：一等类值与构造器模型（First-Class Class Values & Constructor Model）

- **文档状态**：Architecture Research / Design Proposal v2（已吸收一轮架构评审修订，面向 NIR Schema 7 定稿）
- **日期**：2026-12-08
- **前置背景**：[ADR / RFC 0009（一等类值与构造器签名设计评估）](../decisions/0009-first-class-classes-rfc.md)、[ROADMAP.md](../../ROADMAP.md)
- **目标范围**：`ClassExpression`、`ConstructorType`（`new (...) => T` / `abstract new (...) => T`）、`ConstructSignature`（`{ new (...): T }`）、`MetaProperty`（`new.target`），并明确 `CallSignature` 的架构边界
- **架构约束**：严守静态安全红线（零 `any`、零 `Proxy`、零动态原型链篡改、零 JS 反射、零不安全类型断言、零 Go 内部类型暴露、零 `src/runtime` 补丁），保持 SEMA 与 NIR 前后端解耦

---

## 1. 当前实现架构分析

截至 Stage 22 收口（NIR Schema 6，`tynel-nir/6-frozen`），Tynel 已支持具名/默认导出 `ClassDeclaration`、单继承 `extends`、`abstract class`、实例字段、静态字段、构造器与 `super()`、实例方法、静态方法、`get`/`set` 访问器、`#private` 私有成员以及 `static {}` 静态初始化块。

但当前类系统采用**纯静态具名降级模型（Static Named Lowering）**，类仅在编译期作为声明符号存在，运行时并不存在代表类本身的一等值。各层真实代码实现如下：

### 1.1 前端事实层与跨模块合并（`compiler/frontend`、`compiler/merge`）
- **声明模型**（`compiler/frontend/facts.go`）：类由 `DeclClass` 表达，其成员（`DeclConstructor`、`DeclMethod`、`DeclField`、`DeclStaticField`、`DeclStaticBlock`）通过 `Owner: cls.ID` 关联；继承关系通过静态字段 `BaseClass`、`BaseModule`、`BaseName`、`BaseTypeArgs` 记录。
- **跨模块 ID 重映射**（`compiler/merge/merge.go`）：`merge.Build()` 在合并多模块时已为所有非 `.d.ts` 模块的声明分配全程序唯一递增 `nextID`（`1, 2, 3...`），并同步重映射 `Owner`、`BaseClass`、`Target`、`Callee`。
- **类型摘要**（`compiler/frontend/type.go`）：`frontend.Type` 目前包含 `KindObject`、`KindFunction`、`KindNamed`、`KindRef`、`KindTypeParameter` 等类别，**不存在**独立的构造器类型（`KindConstructor`）或接口构造签名槽位。类实例类型直接表示为带 `Name` 的 `KindObject`。

### 1.2 独立语义层与能力层（`compiler/sema`、`compiler/capability`）
- **类校验**（`compiler/sema/check.go`）：`checkClasses()` 负责继承环路检测、具体子类对 `abstract` 方法的完备实现检查、覆写签名兼容性检查及 `super(...)` 调用检查。
- **静态构造与 `instanceof`**（`compiler/sema/check.go`、`compiler/capability/classes.go`）：
  - `NewExpression` 要求 `n.Children[0].Target > 0` 且命中 `classesByID[target]`（或内置 `Error` 家族），随后调用 `checkNewClassExpression()`。
  - `matchInstanceofCheck()` 要求 `rhs` 必须静态解析到 `classesByID[rhs.Target]` 或内置 `Error` 构造器。
  - `capability/capability.go` 在 `case "ClassExpression"` 处直接报 `cap.unsupported-syntax`；`ConstructorType`、`ConstructSignature` 与 `MetaProperty` 均处于 `deferred` 状态。
- **私有成员隔离**（`compiler/sema/private_access.go`）：`#private` 字段与方法在适配层被规范化重命名为 `$priv$<ownerID>$<raw>`，`checkPrivateAccess()` 仅凭 `c.currentClass == ownerID` 在编译期完成严格词法隔离，运行时退化为普通对象字段/具名函数。

### 1.3 Lowering 层（`compiler/lower/classes.go`、`generic_classes.go`、`accessors_generic_base.go`、`closures.go`、`lower.go`）
- **继承树索引与统一对象布局**（`indexClasses()`、`registerHierarchyTypes()`）：
  - 对无继承且非 `Error` 子类的独立类，保持零开销 `nir.TypeKindObject`（不含 `$classId`）。
  - 对多类继承树（`len(classSubtree[rootID]) > 1`）或 `Error` 子类树，分配唯一的统一 `nir.TypeKindObject`，内置隐藏字段 `$classId: number`（以及 `Error` 子类额外的 `$err: Error`）与整棵树所有实例字段的并集。
- **静态函数与全局槽位展开**：
  - 继承树内的类生成 `$cls$<id>$<Name>$init($this, ...): void`（严格按 ECMA-262 顺序：`super()` 前语句 → `super()` → 参数属性 → 实例字段初始化 → `super()` 后语句）及 `$cls$<id>$<Name>$ctor(...): UnifiedObj`（`OpAlloc` → 写 `$classId` → 调 `$init` → 返回 `$this`）。
  - 静态字段降低为模块级 `nir.Global`（`$cls$<id>$<Name>$static$<field>`），与 `ClassStaticBlockDeclaration` 一同在 `initClassStatics()` 中按声明顺序执行。
  - 覆写方法与抽象方法由 `analyzeVirtualMethods()` / `lowerVirtualDispatch()` 生成受控虚分派函数 `$cls$<id>$<Name>$vcall$<method>`，内部对 `$this.$classId` 做静态 `if` 分支链分派。
- **表达式前置语句机制**（`compiler/lower/lower.go`）：
  - Tynel Lowering 全部表达式降低函数均返回三元组 `(*nir.Expr, []nir.Stmt, error)`，允许 `OpObject`、`OpArray`、`OpTuple`、`OpClosure`（`lower.go:4847`）等 Statement 形式原语在任意表达式位置展开前置准备语句并返回局部引用。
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
2. **`$classId` 仅覆盖非泛型多类继承树，且单态化共享 `cls.ID`**：`compiler/lower/classes.go:92` 的 `isHierarchyClass()` 明确对泛型基类返回 `false`，且单态化泛型类实例目前共用同一个 `cls.ID`（未分配独立类 ID）。同时独立类不含 `$classId` 字段。
3. **静态 `classSubtree` 展开无法支持动态类身份**：`lowerInstanceof()` 将继承判定静态展开为 `id_1 || id_2 || ...`，要求右操作数在编译期确定且子类集合封闭。若右操作数是函数参数 `Ctor` 或循环内求值的 `ClassExpression`，静态展开彻底失效。
4. **`$init` 链缺失 `new.target` 传播**：`lowerClassInit()` 签名固定为 `($this, params...): void`，父类构造器中无法得知实际触发 `new` 的最派生构造器身份。
5. **静态字段绑定在模块级单槽位 `nir.Global`**：对顶层 `DeclClass` 合理，但对位于函数或循环内的 `ClassExpression`，每次求值必须拥有独立的静态字段实例与同步可抛错的 `static {}` 初始化执行点，且静态方法内多态 `this` 需要支持继承静态成员读取与子类写入遮蔽。
6. **闭包分析器未覆盖类体及复杂词法边界**：`closures.go` 中的 `collectBoxedDecls()` 与 `analyzeCaptures()` 仅识别 `ArrowFunction` 与 `FunctionExpression`，未处理 `ClassExpression` 内部不同成员各异的 `this`、`super`、私有品牌与具名类表达式自引用语义。
7. **类型系统缺失构造签名维度**：`frontend.Type`、`sema.Evaluator.AssignableTo` 和 `nir.TypeDef` 只有 `KindFunction` / `TypeKindFunction`，无法表达 `new (...) => T`、`abstract new (...) => T`、多构造重载接口与普通函数 `(…) => T` 之间的互斥关系。

---

## 3. 方案 A / B / C 比较

针对运行时类值的核心表示模型，评估以下三种架构方案：

| 评估维度 | 方案 A：普通闭包包装构造器 | 方案 B：NIR Schema 7 一等类描述符（推荐） | 方案 C：构造器函数与静态元数据结构体组合 |
| --- | --- | --- | --- |
| **NIR 变更** | 零变更（复用 `TypeKindFunction` + `OpClosure`） | 最小扩展（+1 `TypeKindConstructor`，+3 Op） | 零新 Op（降级为 `TypeKindObject` 元组 `{ $ctor, $meta }`） |
| **区分构造调用与普通调用** | **无法区分**：`new C()` 与 `C()` 在 NIR 均为 `OpInvoke`，违反硬性约束 | **原生区分**：`OpConstruct` 仅接受非抽象 `constructor`，`OpInvoke` 仅接受 `function` | **仅前端区分**：NIR 层退化为普通对象字段读取 + `OpInvoke`，IR 验证器无法拦错 |
| **Constructor Identity (`===`)** | **失败**：`OpCompare` 不支持 `function`，且每次包装产生新闭包 | **原生支持**：`OpCompare` 比较描述符唯一身份指针 `meta` | 需比较 `$meta` 子字段，调用点易混同普通对象 |
| **多构造重载签名表达** | 无法表达 | `TypeDef.Signatures []ConstructorSignature` 原生保留完整重载集与参数基数 | 无法在 NIR 校验层表达 |
| **动态 `instanceof`** | **无法支持**（除非额外旁路传参破坏签名） | **原生支持**：`OpInstanceOf` 沿只读 `parent` 链遍历，$O(\text{depth})$ | 需在每个 `instanceof` 点内联展开 `while` 遍历 IR，代码膨胀且难以维护 |
| **`ClassExpression` 多次求值与静态块** | 无法分配独立类 ID 与执行独立静态块 | 每次 `OpClass` 分配新 `ClassMeta` + 独立 `statics` 并同步调用 `StaticInit` | 需暴露内部全局计数器与不透明字段约定 |
| **`abstract class` 值化与限制** | 无法传递抽象类作 `instanceof` / `abstract new` | 签名级 `Abstract: true`，允许传递和 `instanceof`，NIR Verify 禁止 `OpConstruct` | 需在对象里放空占位闭包，失去 NIR 静态防呆 |
| **GC 安全性与内存回收** | 良好 | **优秀**：全指针均 GC 可见，无全局 ID→Parent 映射表泄漏 | 若用整数 ID 查全局父表会导致动态类永不回收 |
| **双后端与独立 `nir-checker` 复杂度** | 低（但语义不完备） | **中低且边界清晰**：3 个原语语义正交，双后端与 `nir-checker` 易于保持一致 | 中高（Lowering 复杂、NIR 充斥脆弱的隐式 `$` 命名约定） |

### 结论与取舍
- **否定方案 A**：本质上是把类降级为普通函数，违背“明确区分构造器语义与普通函数调用语义”的核心原则，且无法完整支撑 `instanceof`、`===`、静态成员与 `abstract class`。
- **否定方案 C**：把类值编码为普通 `TypeKindObject` 会把大量隐式约定（`$ctor`、`$meta`、`$parent`、`while` 展开）推入 Lowering，使 `nir.Verify` 和独立 `nir-checker` 失去对构造语义的类型守卫能力，违背前后端解耦原则。
- **推荐方案 B（NIR Schema 7 一等类描述符）**：以 **1 个新 `TypeKind`（支持多构造签名）+ 3 个最小正交原语** 在 IR 层建立清晰的构造器代数，同时吸收方案 C 的务实边界——**不引入运行时反射表、动态方法字典或动态原型链**，实例方法分派与 `#private` 编译期归属继续保持静态化与受控 `$vcall$`。

---

## 4. 推荐的运行时类值模型

### 4.1 双层不可变描述符设计（`ClassMeta` + `ConstructorValue`）

为同时满足“**强类型构造调用**”、“**跨构造器签名的继承链遍历**”以及“**零不安全类型断言**”，将运行时类值拆分为两个紧密配合的逻辑层：

1. **身份与继承元数据 `ClassMeta`（签名无关、不可变）**：
   - `class_id: uint64`：类分派与诊断编号（**运行时类身份与 `===` / `OpInstanceOf` 严格以 `ClassMeta` 指针地址为准**，`class_id` 仅用于 `$vcall$` 快速分派及诊断输出）。
   - `parent: *ClassMeta`：指向直接父类 `ClassMeta` 的只读指针；无基类时为 `nil`/`NULL`。**永不在运行时修改，彻底杜绝动态原型链篡改**。
   - `flags: uint32`：位标志（`FLAG_ABSTRACT = 1 << 0`、`FLAG_DYNAMIC = 1 << 1`、`FLAG_ERROR_SUBCLASS = 1 << 2`）。

2. **一等构造器值 `ConstructorValue`（强类型、对应 NIR `TypeKindConstructor`）**：
   - `meta: *ClassMeta`：指向上述不可变身份节点。
   - `ctor: Closure(newTarget: *ClassMeta, ...normalizedArgs) -> Inst`：指向构造器实现函数及其词法捕获环境 `env` 的闭包；当所有签名均为 `Abstract: true` 时为空（`nil`/`NULL`）。
   - `statics: *StaticsObj`（可选，仅当该类或继承树存在静态字段时存在）：指向该类本次求值对应的静态字段结构体指针。

```text
                  ┌──────────────────────────────────────────┐
                  │  ConstructorValue (TypeKindConstructor)  │
                  ├──────────────────────────────────────────┤
                  │  meta    ─────────────────────────┐      │
                  │  ctor    ─► { code: $ctor, env }  │      │
                  │  statics ─► { ownMask, fields... }│      │
                  └───────────────────────────────────│──────┘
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

### 4.2 全程序类 ID 分配器与唯一性证明

针对“静态类 ID 是否具有全程序唯一性”的核心要求，**不再直接将 `DeclClass.ID` 复用为 `class_id`**，而是建立严格的**全程序类 ID 分配域**：

| ID 区间 | 用途 | 分配时机与唯一性保证 |
| --- | --- | --- |
| `0 .. 4` | 内置 `Error` 家族（`Error=0`, `TypeError=1`, `RangeError=2`, `SyntaxError=3`, `ReferenceError=4`） | 协议固定常量 |
| `5 .. 99` | 协议保留 | 不分配 |
| `100 .. 2^32 - 1` | 静态类与单态化泛型类（`l.nextStaticClassID`） | 在 `compiler/lower` 阶段对合并后的单一程序单元统一顺序分配 |
| `2^32 (0x1_0000_0000) .. 2^64 - 1` | 运行时动态 `ClassExpression` | GoFork `runtime/tynelrt.NextClassID()`（`atomic.AddUint64`）；C99 静态递增计数器 |

**唯一性证明**：
1. **多文件与跨模块合并无碰撞**：`compiler/merge/merge.go` 在进入 Lowering 前已把全部模块合并为唯一 `Merged.Facts`，并重映射全部声明 ID；Lowering 的 `l.nextStaticClassID` 在全程序范围单调递增，不存在跨模块重复。
2. **泛型单态化无碰撞**：`compiler/lower/generic_classes.go` 每次单态化一个新的 `(cls.ID, typeIDs...)` 组合时，都从 `l.nextStaticClassID` 领取一个全新的静态类 ID，因此 `Box<number>` 与 `Box<string>` 绝不会碰撞。
3. **静态 ID 与动态 ID 永不冲突**：编译期静态 ID 严格受限于 `< 2^32`（`nir.Verify` 校验 `OpClass.ID < 0x1_0000_0000`），运行时动态 ID 严格从 `2^32` 起步，两域数学上完全不相交。
4. **身份以 `ClassMeta` 指针为准**：运行时 `===` 和 `OpInstanceOf` 均比较 `ClassMeta*` 指针相等，即使未来引入动态加载也不会发生身份混淆；`class_id` 仅承担 `$vcall$` 编译期已知继承树的快速整数分派与诊断打印。

### 4.3 私有成员品牌校验（区分 Instance Private Brand 与 Static Private Brand）

`#private` 成员继续在编译期由 `compiler/sema/private_access.go` 校验词法归属（`$priv$<ownerID>$<raw>`）。在此基础上，针对运行时一等类值与循环中多次求值的 `ClassExpression`，必须**严格区分实例私有品牌与静态私有品牌**，绝不共用单一的 `$classDesc` 继承链比较：

| 私有成员类别 | 品牌归属 | 运行时品牌校验规则 | 合法场景 | 拒绝场景（抛出 `TypeError`） |
| --- | --- | --- | --- | --- |
| **实例私有字段** (`#x`) | Instance Private Brand | `tynel_instanceof(obj.$classDesc, ownerMeta)`（沿 `parent` 链命中声明类 `ownerMeta`，且对象已完成该层初始化） | `Derived extends Base` 的实例调用 `Base` 方法读写 `this.#x` | 循环另一轮产生的 `C2` 实例传入 `C1` 方法访问 `#x` |
| **实例私有方法** (`#m()`) | Instance Private Brand | 同上：`tynel_instanceof(obj.$classDesc, ownerMeta)` | `Derived` 实例经 `Base` 公共方法调用 `this.#m()` | 跨求值轮次 `C2` 实例调用 `C1.#m()` |
| **实例私有访问器** (`get #p` / `set #p`) | Instance Private Brand | 同上：`tynel_instanceof(obj.$classDesc, ownerMeta)` | `Derived` 实例经 `Base` 方法访问 `this.#p` | 跨求值轮次 `C2` 实例访问 `C1.#p` |
| **静态私有字段** (`static #s`) | **Static Private Brand** | **精确身份相等**：`thisCtor.meta === ownerMeta`（**严禁沿 `parent` 链匹配**） | `Base.read()` 中 `this === Base` 读取 `this.#s` | `Derived.read()` 中 `this === Derived` 访问 `Base` 的 `this.#s` → **抛出 `TypeError`** |
| **静态私有方法 / 静态私有访问器** (`static #sm()` / `static get #sp`) | **Static Private Brand** | **精确身份相等**：`thisCtor.meta === ownerMeta`（**严禁沿 `parent` 链匹配**） | `Base.run()` 中 `this === Base` 调用 `this.#sm()` | `Derived.run()` 中 `this === Derived` 调用 `Base` 的 `this.#sm()` → **抛出 `TypeError`** |

> **优化**：对静态非动态顶层类且调用点 `this` 静态可证为声明类自身时（如 `Base.#s` 直接具名访问），编译期即可消除冗余运行时品牌检查；对动态 `ClassExpression` 或多态静态方法中的 `this.#s` / `obj.#x`，发射精确的品牌检查并在失败时经 `OpThrow` 抛出 `TypeError`。

---

## 5. `ClassExpression` 语义设计

### 5.1 匿名类、局部命名类与作用域隔离
- **匿名类表达式**（`const A = class { ... }`）：生成合成内部名 `$cls_expr$<declID>`；类名不可在外部引用。
- **具名类表达式**（`const A = class B { static self() { return B; } }`）：
  - `B` 是类体内部的**只读局部绑定**（外部作用域不可见，内部试图重新赋值 `B = ...` 由 SEMA 报 `sema.immutable-assign`）。
  - 在 `OpClass` 执行时，`ConstructorValue` 绑定至局部名并写入共享环境（供静态方法、实例方法与 `static {}` 访问），保证类体内部 `B === A` 恒为 `true`。

### 5.2 循环中多次求值的类身份与独立静态状态
```typescript
function makeCounterClass(step: number) {
  return class Counter {
    static created = 0;
    static { Counter.created += 10; }
    value = 0;
    constructor() { Counter.created += 1; }
    inc(): number { this.value += step; return this.value; }
  };
}
const C1 = makeCounterClass(1);
const C2 = makeCounterClass(2);
```
- **独立类身份**：每次执行 `OpClass`（`ID == 0`）分配全新的 `ClassMeta`（新指针 + 新动态 `class_id`），因此 `C1 !== C2`。
- **独立 `instanceof`**：`new C1() instanceof C1 === true`，`new C1() instanceof C2 === false`。
- **独立静态状态与同步初始化**：每次执行 `OpClass` 分配新的 `statics` 结构体并同步调用 `StaticInit` 执行静态字段初始化和 `static {}` 代码块，因此 `C1.created` 与 `C2.created` 完全隔离。

### 5.3 任意嵌套表达式中的求值与 Lowering 前置语句展开规范

本设计**保留 `OpClass` 为 NIR Statement**（与现有 NIR 中 `OpObject`、`OpArray`、`OpTuple`、`OpClosure` 全部作为 Statement 的设计哲学严格一致），并正式定义 Lowering 表达式前置语句展开机制（复用 `compiler/lower/lower.go` 中既有的 `(*nir.Expr, []nir.Stmt, error)` 三元组通道）：

1. **单表达式位置**（`return class {}`、`const C = class {}`）：
   - `lowerClassExpression()` 产出 `pre = [OpObject($env)?, OpClass("$cls_tmp", ...)]`，返回表达式 `OpLocal("$cls_tmp")`；调用方将 `pre` 提升至当前语句之前。
2. **条件表达式（三元运算 `cond ? class A {} : class B {}`）**：
   - Lowering 复用 `OpSelect`：`class A` 的 `pre` 放入 `OpSelect.Then`，`ThenValue = OpLocal("$cls_A")`；`class B` 的 `pre` 放入 `OpSelect.Else`，`ElseValue = OpLocal("$cls_B")`；
   - **语义保证**：未命中分支的 `OpClass` 与 `StaticInit` 绝不执行，零意外副作用。
3. **短路逻辑表达式（`flag && class A {}`、`existing ?? class B {}`）**：
   - 映射为 `OpShort` 或 `OpIf`，将右侧 `class` 的 `pre` 严格放入条件命中后的子语句块（`Right` / `Else`），保证短路时不求值、不触发 `static {}`。
4. **数组/对象字面量与函数调用实参（`[f(), class A {}, g()]`、`foo(f(), class A {}, g())`）**：
   - 按源码从左到右逐项求值：依次将 `f()` 的 `pre` + 物化临时变量、`class A` 的 `pre`（`OpClass` + `StaticInit`）、`g()` 的 `pre` + 物化临时变量顺序拼接至共享前置语句流，再执行 `OpArray` / `OpCall`，**保证从左到右严格求值顺序与异常传播顺序**。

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
- **`ConstructorType`**（`type NumberFactory = new (value: number) => Box<number>`、`type AbstractFactory = abstract new () => Base`）：表示为 `KindConstructor`，携带 `Signatures []Signature`（单签名构造器为长度为 1 的切片，便于与多构造重载接口统一处理）。
- **`ConstructSignature`**（`interface Factory { new (): User; new (name: string): User; version: string; }`）：在 `KindObject` 上新增 `ConstructSignatures []Signature` 字段；接口的静态属性与静态方法复用 `Properties` / `Methods`。
- **具名类值类型**：当 `DeclClass` 作为值表达式被引用时，SEMA 赋予其构造器类型（包含该类构造签名列表、`Abstract` 标记与全部静态成员）。

### 6.2 SEMA 类型兼容性与型变规则（`compiler/sema/types.go`）

在 `Evaluator.assignableTo()` 中新增 `KindConstructor` 与带 `ConstructSignatures` 对象的独立规则，并与现有函数类型共用同一套经过验证的参数兼容算法：

1. **构造器与普通函数严格互斥**：
   - `AssignableTo(KindFunction, KindConstructor) == false`
   - `AssignableTo(KindConstructor, KindFunction) == false`
   - 直接调用构造器值 `Ctor(1)` 报 `sema.not-callable`；对普通函数执行 `new fn(1)` 报 `sema.not-constructable`。
2. **`abstract` 方向性约束**：
   - 具体构造器可赋值给抽象构造器：`{ abstract: false } <: { abstract: true }`；
   - 抽象构造器**不可**赋值给具体构造器：`{ abstract: true } </: { abstract: false }`；
   - 对所有签名均为 `abstract: true` 的构造器执行 `new Ctor(...)` 报 `sema.abstract-instantiation`。
3. **参数基数与逆变兼容算法（修正公式，与函数类型共用）**：
   设源签名为 `srcSig`，目标签名为 `dstSig`：
   - 定义 `minRequired(sig)` 为签名的必填参数数量（不含 `Optional`、`HasDefault`、`Rest` 的参数个数）。
   - **必填基数守卫**：必须满足
     $$\text{minRequired}(\text{srcSig}) \le \text{minRequired}(\text{dstSig})$$
     *(反例验证：目标为 `new (value?: number) => User` 时 $\text{minRequired}(\text{dstSig}) = 0$，源为 `new (value: number) => User` 时 $\text{minRequired}(\text{srcSig}) = 1$；$1 \le 0$ 为假，正确拒绝，防止调用方合法执行 `new dst()` 时导致源构造器缺失必填参数。)*
   - **逐位参数逆变**：对每个有效调用位置 `i`（展开 `dstSig` 的定长参数及可选/剩余参数）：
     - 若 `i >= len(srcSig.Params)` 且 `srcSig` 无 `Rest` 参数，合法（源构造器允许忽略多余实参，符合 TS 语义）；
     - 否则取目标位置 `i` 的类型 `dstT`（若目标该位为 `Optional`/`HasDefault`，则有效实参类型为 `dstT | undefined`）与源位置 `i` 的类型 `srcT`（若源该位为 `Optional`/`HasDefault`，则源接受 `srcT | undefined`），要求逆变：
       $$\text{AssignableTo}(\text{dstT}, \text{srcT})$$
     - 若 `dstSig` 含 `Rest` 参数 `...r: R[]`：若 `srcSig` 在对应尾部存在非可选定长参数或 `Rest` 参数 `...s: S[]`，要求 `AssignableTo(R, S)`（或逐位满足逆变）。
4. **返回类型协变（Covariant）**：
   - 构造器返回类型不能是 `void`，严格检查 `AssignableTo(srcSig.Result, dstSig.Result)`。
5. **多构造重载与结构化接口检查**：
   - 当目标 `dst` 包含多个 `ConstructSignatures`（如 `Factory` 的 3 组重载）时，要求对 `dst` 的**每一个**构造签名 `ds`，`src` 中都存在**至少一个**构造签名 `ss` 满足 `signatureAssignable(ss, ds)`，且 `src` 具备 `dst` 要求的所有静态 `Properties` / `Methods`。
6. **泛型构造器边界**：
   - **支持（Rank-1 外层参数化）**：`function instantiate<T>(Ctor: new (x: number) => T): T { return new Ctor(42); }`。调用点单态化 `T` 后构造器为具体单态签名。
   - **第一阶段受控拒绝（Rank-2 高阶泛型构造器值）**：`type PolyCtor = new <T>(x: T) => Box<T>` 作为一等运行时值传递时，在 `compiler/capability` 明确报错 `cap.unsupported-higher-rank-ctor`。

### 6.3 `CallSignature` 的架构边界

针对 `interface Callable { (value: number): string; }` 与 `interface TaggedCallable { (value: number): string; tag: string; }`：
1. **绝不共享 `TypeKindConstructor`**：`CallSignature` 与 `ConstructSignature` 在类型与运行时语义上严格正交。
2. **纯 `CallSignature`（无额外属性）**：在 SEMA 层等价于 `KindFunction`，Lowering 层可直接复用现有 `TypeKindFunction`（`OpClosure` / `OpInvoke`）。
3. **带属性的混合可调用对象**：留待独立 RFC（在对象上附加 `$call` 闭包槽位），Stage 23 不实现 `CallSignature`，仅在 `frontend.Type` 预留 `CallSignatures` 字段位置。

---

## 7. `new` 构造语义、静态继承、`instanceof` 与 `new.target` 设计

### 7.1 构造执行链路（覆盖 7 类场景）

| 场景 | SEMA 检查 | Lowering 策略 | 运行时行为 |
| --- | --- | --- | --- |
| **1. 静态已知类** `new Foo(a)` | `checkNewClassExpression`（禁止 `abstract`） | 快速路径：`OpCall` 直接调 `$cls$<id>$Foo$ctor($cls$<id>$Foo$desc, a)` | 零间接调用开销；实例 `$classDesc = Foo.meta` |
| **2. 动态变量构造器** `new C(a)` | 校验 `C` 为非抽象构造器并匹配签名索引 `sigIdx` | 发射 `OpConstruct(Callee: C, Signature: sigIdx, Args: [a])` | 经 `C.ctor(C.meta, ...normalizedArgs)` 构造返回实例 |
| **3. 函数参数构造器** `fn(C: new (x: number) => T)` | 支持泛型单态化 `T` | 单态化后发射 `OpConstruct` | 支持传入静态类或动态 `ClassExpression` |
| **4. 工厂返回构造器** `new makeBox()(1)` | 推导工厂返回构造器类型 | 先物化工厂返回值 `tmpCtor`，再发射 `OpConstruct(tmpCtor, ...)` | 携带工厂闭包 `env` 执行构造 |
| **5. 继承构造与 `super()`** | `checkDerivedConstructorSuper` | `$ctor` 分配统一对象、写入 `$classDesc = newTarget`，调 `$init($this, newTarget, ...)`，`super()` 透传 `newTarget` | 严格遵守 ECMA-262 初始化顺序 |
| **6. 多构造重载与参数校验** | SEMA 按重载列表自上而下决议唯一 `sigIdx` | 按 `sigIdx` 补齐可选/默认参数 `undefined` 与 rest 数组，发射带 `Signature: sigIdx` 的 `OpConstruct` | 编译期完全决议重载，零运行时反射分派 |
| **7. `abstract class` 构造限制** | `sema.abstract-instantiation` 硬拒绝 | NIR Verify 拒绝 `OpConstruct` 选中 `Abstract == true` 的签名 | 绝不会解引用空 `ctor` |

### 7.2 继承类的静态成员访问与写入语义

针对继承链上的静态属性读取、静态方法多态 `this` 及子类写入遮蔽：
```typescript
class Base {
  static version = 1;
  static getVersion(): number { return this.version; }
}
class Derived extends Base {}
Derived.getVersion(); // => 1
Derived.version = 2;
Derived.getVersion(); // => 2，同时 Base.version 仍为 1
```
实现机制（零动态属性字典、零反射）：
1. **统一继承静态布局 + `ownMask` 位图**：
   - 对存在继承树的类，为其静态存储生成统一的 `Statics` 对象布局（与实例统一对象布局对称），包含：
     - `$parentStatics: *Statics`（指向直接父类的 `Statics` 结构体，根类为 `nil`/`NULL`）；
     - `$ownMask: uint64`（按字段索引位标记该类自身是否已显式定义或写入某静态字段，支持最多 64 个静态字段；超过时扩展为位数组）；
     - 整棵继承树所有静态字段的并集槽位。
2. **静态方法显式接收 `$thisCtor`**：
   - 当静态方法内部引用 `this`（如 `Base.getVersion()` 中 `this.version`）时，静态方法签名接收 `$thisCtor: TypeKindConstructor`（通过 `Derived.getVersion()` 调用时传入 `Derived` 描述符）。
3. **读沿继承链、写落自身（Copy-on-Write / Shadowing）**：
   - **读取 `this.version`（字段位 `k`）**：沿 `cur = $thisCtor.statics` 检查 `(cur.$ownMask & (1 << k)) != 0`；命中则返回 `cur.version`，否则 `cur = cur.$parentStatics` 继续向上，直至根类。
   - **写入 `Derived.version = 2`（或 `this.version = 2`）**：仅写入当前类自身的 `statics.version = 2`，并置位 `statics.$ownMask |= (1 << k)`，**绝不修改 `Base.statics.version`**。
   - **静态已知快速路径**：若读写目标在编译期静态确定为非多态无继承类，仍可直接走模块 `OpGlobal` 零开销读写。

### 7.3 动态 `instanceof` 机制（`OpInstanceOf`）

1. **实例描述符获取**：
   - 类实例直接读取隐藏字段 `lhs.$classDesc`（`*ClassMeta`）。
   - 内置 `Error` / `TypeError` / `RangeError` / `SyntaxError` / `ReferenceError` 对应 5 个静态只读 `ClassMeta`（如 `TypeError.parent = Error.meta`）；自定义 `Error` 子类在 `OpErrorAttach` 时同步挂载其 `ClassMeta*`，实现 `Error` 与用户类的完全统一判定。
   - 联合类型继续通过 `OpIs` + `OpUnwrap` 短路框架仅对对象/Error 成员执行 `OpInstanceOf`。
2. **只读 `parent` 链遍历**（零动态原型链篡改）：
   ```c
   static uint8_t tynel_instanceof(const TynelClassMeta* inst_meta, const TynelClassMeta* target_meta) {
     if (!inst_meta || !target_meta) return 0;
     for (const TynelClassMeta* cur = inst_meta; cur != NULL; cur = cur->parent) {
       if (cur == target_meta) return 1;
     }
     return 0;
   }
   ```
   时间复杂度 $O(D)$，零堆分配、零全局哈希表、天然支持静态导入类与动态 `ClassExpression` 互操作，且多重构造器别名因共享同一 `meta` 指针而保持完全相同的类身份。

### 7.4 `new.target`（`MetaProperty`）设计

- 继承链 `$init($this, $newTarget, params...)` 显式沿着 `super(...)` 链透传最派生类描述符 `$newTarget`；
- 在任意层级构造器内，`new.target` 直接读取 `$newTarget`，支持 `new.target === Base` 身份比较及作为一等构造器值传递；
- SEMA 与 Capability 规定 `new.target` 仅允许出现在类构造器（及构造器内的箭头函数词法捕获）中。

---

## 8. 泛型与闭包捕获设计

### 8.1 `ClassExpression` 的严格词法作用域与闭包捕获规则

类的不同组成部分拥有完全不同的 `this`、`super` 与词法绑定语义，**绝不能让所有类成员共享同一个外层 `this` 捕获**。本设计严格划分 `ClassExpression` 各组成部分的词法上下文矩阵：

| 类表达式组成部分 | `this` 语义 | `super` 语义 | 外层普通变量 (`const`/`let`/形参) | `new.target` |
| --- | --- | --- | --- | --- |
| **`extends` 表达式** | 外层词法 `this`（若外层存在则捕获） | 外层词法 `super` | 可捕获 | 外层 `new.target` |
| **Computed Property Name** *(预留，当前子集拒绝)* | 外层词法 `this` | 外层词法 `super` | 可捕获 | 外层 `new.target` |
| **构造器 (`constructor`)** | 新建实例 `$this`（**不捕获外层 `this`**） | 基类 `$init` / 基类实例方法 | 可捕获（经 `$env`） | 当前构造器 `$newTarget` |
| **实例字段初始化器** | 新建实例 `$this`（**不捕获外层 `this`**） | 基类实例方法 | 可捕获（经 `$env`） | `undefined`（或按 TS 规则禁读） |
| **实例方法 / 实例访问器** | 调用时接收者 `$this`（**不捕获外层 `this`**） | 基类实例方法 | 可捕获（经 `$env`） | 禁止（非构造器） |
| **静态字段初始化器** | 当前类构造器 `$thisCtor`（**不捕获外层 `this`**） | 基类静态成员 | 可捕获（经 `$env`） | 禁止 |
| **静态方法 / 静态访问器** | 调用时类构造器 `$thisCtor`（**不捕获外层 `this`**） | 基类静态成员（透传 `$thisCtor`） | 可捕获（经 `$env`） | 禁止 |
| **`static {}` 初始化块** | 当前类构造器 `$thisCtor`（**不捕获外层 `this`**） | 基类静态成员（透传 `$thisCtor`） | 可捕获（经 `$env`） | 禁止 |

#### 6 类特殊标识符的独立处理规范
1. **`this`**：`analyzeCaptures()` 在进入 `ClassExpression` 类体后立即**屏蔽外层 `this` 捕获**（仅在扫描 `extends` 节点时允许捕获外层 `this`）；类体内分别绑定到实例 `$this` 或类构造器 `$thisCtor`。
2. **`super`**：不作为闭包自由变量捕获，而是静态关联到该类的 `Parent` 描述符（实例方法内解析为基类实例方法，静态方法/`static {}` 内解析为基类静态方法并透传 `$thisCtor`）。
3. **`arguments`**：Tynel 严格模式不开放隐式 `arguments` 对象，不纳入捕获分析（使用 `...args` 剩余参数替代）。
4. **私有名称（`#private`）**：若嵌套类表达式内部访问外层类的 `#private` 成员，除捕获外层类实例外，还需自动捕获外层类的 `ownerMeta` 用于运行期品牌校验。
5. **具名类表达式内部名（`class B {}`）**：作为类体内部只读绑定挂载到 `$env`（或 `StaticInit` 参数），不向外层作用域泄漏。
6. **嵌套 `ArrowFunction`**：箭头函数透明继承其直接词法宿主绑定——实例方法内箭头函数捕获该方法 `$this`，静态方法/`static {}` 内箭头函数捕获 `$thisCtor`，构造器内箭头函数按需捕获 `$this` 与 `$newTarget`。

#### `$box` 复用与共享环境布局
- `collectBoxedDecls()` 扩展覆盖 `ClassExpression`，将类体内部读/写的外层可变 `let` 装箱为 `{ v: T }` 堆单元（`$box`）；位于 `for (let i)` 内时复用 `cloneBoxedForVar()` 每轮克隆。
- 为每个有捕获的 `ClassExpression` 合成强类型环境对象 `$cls_env$<id>`（普通 `nir.TypeKindObject`），同时绑定到 `OpClass`（供 `$ctor`、`StaticInit` 与静态方法使用）并写入实例隐藏字段 `$this.$env`（供实例方法直接读取），**全程强类型、零 `void*` 强转**。
- 只要类描述符或任意一个实例存活，`$env` 与 `$box` 均保持存活；全部不可达后由 Go GC 自动回收（C99 托管于进程 Arena）。

### 8.2 泛型类表达式（`Generic Class Expressions`）

对 `function createBox<T>() { return class Box { value: T; constructor(value: T) { this.value = value; } }; }`：
1. **SEMA 表达**：返回类型为 `KindConstructor{ Signatures: [{ Params: [{ name: "value", type: T }], Result: Box<T> }] }`。
2. **单态化与独立类身份**：`createBox<number>()` 与 `createBox<string>()` 分别单态化为 `createBox$1` 与 `createBox$4`，各自生成独立实例布局（`Box$1` / `Box$4`）、独立 `$ctor` 与方法函数，并在运行时通过 `OpClass(ID: 0)` 分配全局唯一动态 `class_id`。同一源码位置的不同类型实例化不仅布局不同，运行时也是完全独立的类身份；同一类型实参的两次调用也产生不同类身份。
3. **修复泛型继承技术债**：移除 `isHierarchyClass()` 对泛型类的硬排除，按单态化后的实际继承树分配静态类 ID 并注入 `$classDesc`。

---

## 9. NIR Schema 7 变更提案

在不修改当前冻结的 NIR Schema 6（`tynel-nir/6-frozen`）的前提下，提出 **NIR Schema 7（`tynel-nir/7`）** 的完整最小原语设计。

### 9.1 新增类型种类与多构造重载签名（+1 `TypeKind`）

在 `compiler/nir/types.go` 新增 `TypeKindConstructor = "constructor"`，采用**方案一（TypeDef 内嵌签名集合）**以完整表达多构造重载、参数基数（必填/可选/默认/Rest）与泛型占位：

```go
const TypeKindConstructor = "constructor"

// ConstructorParam 描述构造签名中的一个形参及其基数属性。
type ConstructorParam struct {
    Type       int  `json:"type"`
    Optional   bool `json:"optional,omitempty"`
    HasDefault bool `json:"hasDefault,omitempty"`
    Rest       bool `json:"rest,omitempty"`
}

// ConstructorSignature 描述构造器类型的一组构造签名（支持重载）。
type ConstructorSignature struct {
    Abstract   bool               `json:"abstract,omitempty"`
    TypeParams []int              `json:"typeParams,omitempty"` // 预留高阶泛型构造签名占位；Stage 23 第一阶段要求为空
    Params     []ConstructorParam `json:"params,omitempty"`
    Result     int                `json:"result"`
}

type TypeDef struct {
    // ... 现有 Schema 6 字段保持不变 ...
    Signatures []ConstructorSignature `json:"signatures,omitempty"` // 仅 constructor 使用，至少 1 组
    Statics    int                    `json:"statics,omitempty"`    // 仅 constructor 使用：可选静态结构体类型 ID
}
```

**校验不变式（`checkTypeFields`）**：
- `Kind == TypeKindConstructor` 时，`Signatures` 长度必须 $\ge 1$；旧字段 `Params`、`Result` 在 `constructor` 类型中必须为空（避免与 `Signatures` 二义性）。
- 每组 `ConstructorSignature` 中：`Result` 必须是有效的 `object` 或 `error` 类型（严禁 `void`）；`Rest: true` 只能出现在最后一个参数且其 `Type` 必须为 `array`；`Optional`/`HasDefault` 之后不得出现必填非剩余参数；Stage 23 第一阶段要求 `len(TypeParams) == 0`。
- 若 `Statics != 0`，必须指向有效的 `TypeKindObject`。

### 9.2 新增最小操作原语（+1 Stmt Op，+2 Expr Op）

| 操作码 | 分类 | 字段形状 | 语义与校验规则 |
| --- | --- | --- | --- |
| **`OpClass`** (`"class"`) | Stmt | `Name`, `Type` (`constructor`), `Function` (底层 `$ctor` 提升函数名，全 abstract 签名时可为空), `StaticInit` (可选，静态初始化函数名), `Items` (捕获项列表), `Parent` (可选 `*Expr`, `constructor`), `ID` (int：`100..2^32-1` 为静态类 ID，`0` 表示运行时动态分配) | 创建一等类描述符并绑定到局部名 `Name`。执行顺序：(1) 分配 `ClassMeta`（新 `class_id` + `parent`）与零值 `statics` 结构体；(2) 绑定 `ConstructorValue` 至 `Name`；(3) 若 `StaticInit != ""`，同步调用 `StaticInit(selfDesc, Items...)` 按源码顺序执行静态字段初始化与 `static {}` 代码块（异常正常向外传播）。 |
| **`OpConstruct`** (`"construct"`) | Expr | `Callee *Expr`, `Signature int` (选中的重载签名索引 `0..len(Signatures)-1`), `Args []Expr`, `Type int` | 通过运行时构造器值执行 `new Callee(...Args)`。校验：`Callee` 为 `constructor`；`0 <= Signature < len(def.Signatures)`；所选签名 `Abstract == false`；`Args` 数量与类型严格满足该签名 `Params`（含可选/默认/Rest 规则）；`Type == sig.Result`。 |
| **`OpInstanceOf`** (`"instanceof"`) | Expr | `Left *Expr`, `Right *Expr` | 动态检查 `Left` 是否为 `Right` 或其派生类的实例。校验：`Left` 为 `object` 或 `error`；`Right` 为 `constructor`（允许全 `Abstract == true`）；结果类型固定为 `TypeBool`。 |

附加对现有 Op 的 2 处精确扩展：
1. **`OpCompare`（`===` / `!==`）**：允许两侧同为 `TypeKindConstructor` 时比较 `meta` 身份指针。
2. **`OpField` / `OpSetField`**：当操作数为 `TypeKindConstructor` 且 `def.Statics != 0` 时，按属性名读写静态结构体字段（继承树静态字段按 7.2 节 `ownMask` 规则读写）。

### 9.3 NIR Schema 7 代码示例（含静态块 + 闭包捕获 + 多重载构造签名）

源码：
```typescript
function makeCounter(step: number) {
  return class Counter {
    static created = 0;
    static { Counter.created += 10; }
    value: number;
    constructor(init?: number) {
      Counter.created += 1;
      this.value = init ?? 0;
    }
    next(): number { this.value += step; return this.value; }
  };
}
const C = makeCounter(5);
const a = new C();
const b = new C(10);
const ok = a instanceof C;
```
对应的 NIR Schema 7 核心片段：
```json
{
  "schemaVersion": 7,
  "types": [
    { "id": 8, "kind": "object", "name": "$cls_env$1",
      "properties": [{ "name": "step", "type": 1 }] },
    { "id": 9, "kind": "object", "name": "$cls_statics$1",
      "properties": [{ "name": "created", "type": 1 }] },
    { "id": 10, "kind": "union", "members": [1, 6] },
    { "id": 11, "kind": "object", "name": "Counter",
      "properties": [
        { "name": "$env", "type": 8 },
        { "name": "value", "type": 1 }
      ] },
    { "id": 12, "kind": "constructor", "statics": 9,
      "signatures": [
        { "params": [{ "type": 1, "optional": true }], "result": 11 }
      ] }
  ],
  "entry": "__main",
  "functions": [
    {
      "name": "$cls$1$Counter$static_init",
      "params": [
        { "name": "$self", "type": 12 },
        { "name": "$cap_env", "type": 8 }
      ],
      "result": 3,
      "body": [
        { "op": "setField", "object": { "op": "param", "name": "$self" }, "name": "created", "value": { "op": "number", "bits": "0x0000000000000000" } },
        { "op": "setField", "object": { "op": "param", "name": "$self" }, "name": "created",
          "value": { "op": "binary", "operator": "+",
            "left": { "op": "field", "name": "created", "operand": { "op": "param", "name": "$self" } },
            "right": { "op": "number", "bits": "0x4024000000000000" } } },
        { "op": "return" }
      ]
    },
    {
      "name": "makeCounter",
      "params": [{ "name": "step", "type": 1 }],
      "result": 12,
      "body": [
        { "op": "object", "name": "$env", "type": 8,
          "fields": [{ "name": "step", "value": { "op": "param", "name": "step" } }] },
        { "op": "class", "name": "$cls_val", "type": 12, "id": 0,
          "function": "$cls$1$Counter$ctor",
          "staticInit": "$cls$1$Counter$static_init",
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
        { "op": "let", "name": "a", "value": { "op": "construct", "callee": { "op": "local", "name": "C" }, "signature": 0, "args": [], "type": 11 } },
        { "op": "let", "name": "b", "value": { "op": "construct", "callee": { "op": "local", "name": "C" }, "signature": 0, "args": [{ "op": "number", "bits": "0x4024000000000000" }], "type": 11 } },
        { "op": "let", "name": "ok", "value": { "op": "instanceof", "left": { "op": "local", "name": "a" }, "right": { "op": "local", "name": "C" } } },
        { "op": "print", "value": { "op": "local", "name": "ok" } },
        { "op": "return" }
      ]
    }
  ]
}
```

### 9.4 校验器一致性与版本兼容性精确定义

1. **校验器双端同步**：
   - Go `compiler/nir/verify.go` & `codec.go`：严格校验 `TypeKindConstructor`、`Signatures`、`ConstructorParam`、`OpClass`（含 `StaticInit` 签名与 `ID < 2^32`）、`OpConstruct`（含 `Signature` 越界与 `Abstract` 禁止）、`OpInstanceOf`。
   - 纯 Tynel `tests/bootstrap/nir_checker/main.ts`：同步将 `schemaVersion` 合法范围扩展至 `1..7`，`VALID_TYPE_KINDS` 增加 `"constructor"`，校验 `signatures[*].params[*].type`、`signatures[*].result`、`statics` 类型引用，以及 `OpClass` 的 `function`/`staticInit`/`parent`/`items`、`OpConstruct`、`OpInstanceOf`。
2. **版本兼容性精确定义（区分读取兼容、迁移兼容与写入版本）**：
   - **读取兼容（Reader Compatibility）**：Schema 7 编译器解码器支持读取历史 `schemaVersion: 1..6` 以及当前 `schemaVersion: 7` 的 NIR 文件（`MinReadableSchemaVersion = 1`）。
   - **迁移兼容（Migration Compatibility）**：`nir.Migrate()` 将已解码的 Schema 1..6 模块无损迁移至内存态 Schema 7 结构（新编译器**向前兼容旧 NIR 输入**）。
   - **写入版本（Emit Version）**：Schema 7 编译器默认产出 `schemaVersion: 7` 的 NIR 文件。
   - **旧版编译器行为**：旧版 Schema 6 编译器**不能**读取 Schema 7 文件，会由 `nir.CanRead()` 按 `nir.version` 明确拒绝，不存在静默降级或误解析。

---

## 10. GoFork 与 C99 双后端设计

### 10.1 GoFork 后端设计（`toolchain/go/overlay/cmd/compile/internal/tynel/`）

1. **类型映射（零 Go 内部类型暴露、零 `src/runtime` 补丁）**：
   - 包内合成统一身份结构：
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
         ctor    func(newTarget *tynelClassMeta, ...normalizedParams) InstType // 全 abstract 时为 nil
         statics *StaticsType                                                  // 可选
     }
     ```
   - 需要类身份的对象类型首个隐藏字段为 `$classDesc *tynelClassMeta`。
2. **指令生成（经 `goir_adapter.go`）**：
   - `OpClass`：静态类（`ID > 0`）分配单例 `*tynelClassMeta`；动态类（`ID == 0`）调用 `runtime/tynelrt.NextClassID()`（`atomic.AddUint64`，起始 `1 << 32`）获取唯一 `id`；分配零值 `statics`；用 `irNewClosureFunc` 封装 `Items` 构建 `ctor` 闭包；绑定 `Name` 后，若 `StaticInit != ""` 立即同步调用 `StaticInit(selfDesc, Items...)`。
   - `OpConstruct`：按 `Signature` 规范化补齐可选/默认 `undefined` 与 rest 切片后，直接调用 `callee.ctor(callee.meta, args...)`。
   - `OpInstanceOf`：调用包内 6 行纯 Go helper `tynelInstanceOf(left.$classDesc, right.meta)`，零 `reflect`、零 `unsafe`。
   - `OpCompare`（`===`/`!==`）：比较 `left.meta == right.meta`。
3. **GC 内存管理**：`*tynelClassMeta`、`*tynelCtor_T`、闭包环境、`*StaticsType` 与 `$classDesc` 全部为标准 Go GC 可见指针，动态类及其全部实例不可达时由 Go GC 自动回收。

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
   - **静态顶层类**：`TynelClassMeta` 发射为文件作用域 `static const TynelClassMeta tynel_cls_meta_<id>`，零运行时分配。
   - **动态 `ClassExpression`**：在 `tynel_global_arena` 分配 `TynelClassMeta`、`TynelEnv_<idx>` 与 `statics`，使用单调计数器 `static uint64_t tynel_next_class_id = 0x100000000ULL;` 递增分配 `class_id`，随后同步调用 `fn_<StaticInit>(self, ...)`。
   - **构造调用 `OpConstruct`**：为每个 `(typeID, sigIdx)` 生成强类型静态分派函数 `tynel_construct_<typeID>_<sigIdx>(TynelConstructor _c, ...)`，与现有 `tynel_invoke_<typeID>` 对称。
   - **动态 `instanceof`**：发射静态 helper `tynel_instanceof(inst->f__u24qclassDesc, rhs.meta)` 沿 `parent` 指针循环比对。
3. **Arena 复用与定位**：
   - 保留现有进程级 `tynel_global_arena`（64KB chunk + 16 字节对齐 + `atexit` 释放），**不为 Stage 23 强迫 C99 差分后端实现新 GC**，但必须在后端 `FeatureMatrix` 与文档中显式声明长期运行动态类内存回收为 `Limited`。

### 10.3 双后端能力矩阵（语义能力与内存生命周期分离）

| 能力维度 | GoFork 后端 | C99 后端 | 说明 |
| --- | --- | --- | --- |
| **`ClassExpression` 语义（含嵌套表达式与 `static {}`）** | Full | Full | 双后端行为与副作用顺序一致 |
| **动态类身份（`===`、循环多次求值隔离）** | Full | Full | 均采用 `ClassMeta*` 身份与 `2^32` 起步动态 ID |
| **构造器调用（`OpConstruct`、多重载、`abstract` 限制）** | Full | Full | 编译期决议重载，强类型分派 |
| **动态 `instanceof`（静/动态互操作、`Error` 子类）** | Full | Full | 均采用 $O(D)$ 只读 `parent` 链遍历 |
| **单继承 + `super()` + `new.target` + 静态继承** | Full | Full | `$newTarget` 透传 + `ownMask` 遮蔽语义 |
| **闭包捕获（`$box`、共享 `$env`、双品牌私有校验）** | Full | Full | 复用现有 `$box` 与 thunk 机制 |
| **单态化泛型类表达式** | Full | Full | 编译期单态化，后端无感知 |
| **长期运行动态类内存回收** | **Full（Go GC）** | **Limited（`arena-short-lived`）** | C99 进程级 Arena 在退出前不回收旧动态 `ClassMeta`/`statics`，正式写入 `FeatureMatrix` 声明 |
| **`async` 方法 / `OpNative` 标准库交互** | Full | Unsupported | 沿用现有 C99 后端矩阵边界 |

---

## 11. Runtime ABI 版本策略与影响评估

**锁定决策**：Runtime ABI 版本策略**不在实现阶段留待悬决**，在 S23.1 启动前通过独立 **ADR 0010（NIR Schema 7 & Runtime ABI v3）** 正式锁定如下方案：

1. **后端中立契约统一升级至 `tynel-runtime-abi/3`**（`compiler/abi`）：
   - 正式将 `TynelClassMeta`、`TynelConstructor`、构造器闭包调用契约（`void* env, const TynelClassMeta* newTarget, ...`）以及动态 `class_id` 分段约定（静态 `< 2^32`，动态 `>= 2^32`）固化进 ABI v3 规范快照与 `EmitCHeader()`。
   - 现有 `TynelObjectHeader`、`TynelString`、`TynelSlice`、`TynelClosure`、`TynelError`、`TynelPromise`、`TynelAllocator` 布局与退出码 `0..8` 保持二进制兼容，零破坏性重写。
2. **GoFork 运行时增量**：
   - 在 `runtime/tynelrt` 新增 1 个纯 Go 原子函数 `NextClassID() uint64`（`CGO_ENABLED=0` 五平台兼容，零 `unsafe`、零 `reflect`、零 Go `src/runtime` 补丁）。
   - `compiler/abi/abi.go` 同步登记 `constructor` 的 GC 可见指针契约（`meta`、`ctor` 闭包环境、`statics`）。

---

## 12. 实施阶段划分（建议实施顺序）

| 阶段 | 核心内容 | 主要涉及包 | 里程碑验证 |
| --- | --- | --- | --- |
| **S23.0：ADR 0010 锁定** | 正式批准 NIR Schema 7 协议与 `tynel-runtime-abi/3` 版本锁定 | `docs/decisions/0010-*.md` | ADR 合入，版本契约冻结 |
| **S23.1：NIR Schema 7 协议与校验器底座** | 升级 `SchemaVersion = 7`（保留 1..6 迁移）；新增 `TypeKindConstructor`（含 `Signatures` / `ConstructorParam`）、`OpClass`（含 `StaticInit`）、`OpConstruct`（含 `Signature`）、`OpInstanceOf`；同步更新 Go `nir.Verify`、`codec.go`、纯 Tynel `nir-checker` 及双后端 `FeatureMatrix` | `compiler/nir`、`tests/bootstrap/nir_checker`、`internal/backend/nircheck`、`compiler/abi` | Schema 1..6 迁移单测、`nir.Verify` 与 `nir-checker` 正反例 100% 一致 |
| **S23.2：前端 Facts 与 SEMA 构造器类型系统** | `bridge/tsgo/_adapter` 透传 `ClassExpression`、`ConstructorType`、`ConstructSignature`、`MetaProperty(new.target)`；`frontend.Type` 新增 `KindConstructor` / `ConstructSignatures`；`compiler/sema` 实现构造器型变（含 `minRequired(src) <= minRequired(dst)`）、`abstract`、与 `KindFunction` 互斥、重载决议及动态 `new`/`instanceof` 缩窄 | `bridge/tsgo/_adapter`、`compiler/frontend`、`compiler/sema`、`compiler/capability` | `TYNEL_CHECKER=sema` 与 `tsgo` 差分测试覆盖重载、可选参数逆变、抽象类与报错场景 |
| **S23.3：顶层类一等值化 + `new.target` + 静态继承 + 双后端打通** | 全程序静态类 ID 分配器；顶层 `DeclClass` 单例描述符；继承链 `$init` 透传 `$newTarget`；静态继承 `ownMask` 读写遮蔽；GoFork overlay 与 C99 后端实现全部 Schema 7 新原语 | `compiler/lower`、`toolchain/go/overlay/.../tynel`、`internal/backend/c99` | 双后端 + Node.js 三方差分通过；现有 Stage 0–22 零回归 |
| **S23.4：`ClassExpression` 表达式展开、闭包捕获与双品牌私有校验** | 嵌套表达式前置语句展开（三元/短路/数组/实参求值顺序）；严格词法作用域 `closures.go` 捕获（隔离外层 `this`）；动态 `class_id`、`StaticInit` 同步执行与异常传播；Instance / Static Private Brand 分离校验 | `compiler/lower`、`runtime/tynelrt` | 副作用顺序测试、循环类身份与静态块隔离、双品牌私有 `TypeError` 测试双后端全绿 |
| **S23.5：泛型类表达式、自举回归与 Grammar Inventory 同步** | 打通泛型函数内 `ClassExpression` 单态化及泛型继承 `$classDesc`；更新 `tools/grammar-inventory`；跑通 Stage 0/1/2 自举与三平台 CI 压测 | `compiler/lower/generic_classes.go`、`tools/grammar-inventory`、`docs/language/*` | `go run ./tools/grammar-inventory --check` 零漂移；`GOGC=1` / `-race` / ASan 全绿 |

---

## 13. 迁移与兼容性策略

1. **旧 NIR 读取与迁移**：Schema 7 编译器无损读取并迁移 Schema 1..6 NIR 快照；旧版 Schema 6 编译器按 `nir.version` 拒绝 Schema 7 文件。
2. **Pay-as-you-go 零性能回退**：非逃逸且无继承的静态 `DeclClass` 保持无 `$classDesc` 零开销布局；静态已知 `new Foo(...)` 走直接 `OpCall` 快速路径。
3. **跨模块合并兼容（`compiler/merge`）**：按模块依赖拓扑顺序先初始化被依赖模块的全局只读描述符 `$cls$<id>$<Name>$desc`，保证跨模块共享同一 `ClassMeta*` 身份。
4. **工具链与诊断稳定**：`fmt`、`doc`、`lsp` 同步适配 `ClassExpression`、`ConstructorType`、`ConstructSignature`；Rank-2 高阶泛型构造器值输出稳定错误码 `cap.unsupported-higher-rank-ctor`。

---

## 14. 风险清单

| 编号 | 风险描述 | 影响等级 | 缓解策略 |
| --- | --- | --- | --- |
| **R1** | **向上转型适配器丢失构造器身份**：把 `DerivedCtor` 赋给 `new () => Base` 或重载接口包装适配闭包时若未复用原 `meta` 指针，将破坏 `===` 与 `instanceof` | 高 | 强制约定适配器包装**必须原样拷贝 `meta` 与 `statics` 指针**；写入 Conformance 必测项 |
| **R2** | **嵌套表达式展开破坏短路或副作用顺序**：条件表达式未命中分支或短路右侧若提前执行 `OpClass`/`StaticInit`，会触发非法副作用 | 高 | 严格绑定至 `OpSelect.Then/Else`、`OpShort.Right` 与从左到右前置语句流，并建立专项副作用顺序回归测试 |
| **R3** | **多构造重载参数基数与逆变边界遗漏**：源/目标含可选、默认、Rest 参数混合时易出现假阴性或假阳性 | 中高 | SEMA 构造签名与函数类型共享同一套参数兼容算法，并以 Property-based + `tsgo` 差分测试验证 |
| **R4** | **泛型继承树重构回归**：放开 `isHierarchyClass()` 对泛型类的限制可能影响既有泛型类布局测试 | 中高 | 独立归入 S23.5，结合全程序 `l.nextStaticClassID` 分配器与泛型差分套件验证 |
| **R5** | **静态私有品牌误用继承链**：若 `Derived.read()` 误放行 `Base` 的 `static #secret`，会违背 ECMA-262 封装语义 | 中 | 强制分离 Instance Private Brand（`tynel_instanceof`）与 Static Private Brand（`meta === ownerMeta`），覆盖全部 5 类私有成员单测 |
| **R6** | **独立 `nir-checker` 与 Go `nir.Verify` 校验漂移** | 中 | S23.1 同步扩展 `tests/bootstrap/nir_checker/main.ts`，CI 对两校验器跑同一份 Schema 7 正反例矩阵 |
| **R7** | **C99 长期运行循环创建动态类的 Arena 增长** | 中 | 在 `FeatureMatrix` 显式声明长期运行动态类内存回收为 `Limited`（`arena-short-lived`），生产长运行服务走 GoFork |

---

## 15. 可执行验收标准

Stage 23 全部实施完成后，须满足以下可机器执行的验收门禁：

1. **核心功能端到端矩阵（GoFork + C99 + Node.js 三方差分一致）**：
   - 类赋值变量、作为参数传递、工厂返回、存入数组/对象并执行 `new` 与 `instanceof`；
   - 多构造重载接口（如 3 组 `ConstructSignature`）及可选/默认/Rest 参数构造器调用；
   - **嵌套表达式副作用顺序测试**：`cond ? class A { static { log("A") } } : class B { static { log("B") } }` 短路不触发未选分支；`[log(1), class { static { log(2) } }, log(3)]` 严格输出 `1, 2, 3`；`static {}` 抛错可被外层 `try/catch` 捕获；
   - 循环内多次求值 `ClassExpression`：`C1 !== C2`、`new C1() instanceof C1 === true`、`new C1() instanceof C2 === false`、静态字段与 `static {}` 状态完全隔离；
   - 继承静态成员：`Derived.getVersion()` 经 `this.version` 读取基类静态字段，`Derived.version = 2` 遮蔽自身且不修改 `Base.version`；
   - 闭包捕获：覆盖 `const`、可变 `let`（`$box`）、`for (let i)` 每轮独立环境、外层 `this` 仅在 `extends` 可见而类体内不误捕、嵌套箭头函数透明继承宿主 `this`/`new.target`；
   - 继承链 + `super()` + `new.target`：多层派生类中 `new.target` 精确等于最派生构造器；
   - `abstract class`：可赋值给 `abstract new (...) => T`、可用于 `instanceof`，直接 `new` 编译期拒绝；
   - 泛型类表达式：`createBox<number>()` 与 `createBox<string>()` 布局与类身份均独立。
2. **双品牌私有成员与负向诊断门禁（`TYNEL_CHECKER=sema` 与默认模式一致）**：
   - 实例私有字段/方法/访问器：`Derived` 实例经 `Base` 方法访问合法，循环另一轮 `C2` 实例传入 `C1` 方法抛 `TypeError`；
   - 静态私有字段/方法/访问器：`Base` 自身访问合法，`Derived` 调用继承静态方法访问 `Base` 静态私有成员抛 `TypeError`；
   - `ConstructorType` 与 `FunctionType` 互赋报错；`new (x: number) => U` 赋值给 `new (x?: number) => U` 报错（验证 `minRequired(src) <= minRequired(dst)`）；
   - Rank-2 高阶泛型构造器值报 `cap.unsupported-higher-rank-ctor`。
3. **NIR Schema 7、ABI v3 与自举验证**：
   - `go test ./compiler/nir/...` 与纯 Tynel `nir-checker` 对 Schema 1..7 正反例裁决 100% 一致；
   - `compiler/abi` v3 快照与 C99 `-std=c99 -pedantic-errors` 编译全绿；
   - Stage 0 → Stage 1 → Stage 2 编译器自举闭环全绿。
4. **工程质量与覆盖矩阵门禁**：
   - `go run ./tools/grammar-inventory --check` 零漂移；
   - `GOGC=1`、`-race`（GoFork）与 ASan/UBSan（C99）压测无竞态、无悬空指针、无泄漏；
   - `darwin/arm64`、`linux/amd64`、`windows/amd64` 全平台 CI 全绿。

---

## 附录：剩余开放问题（供后续独立 RFC 评估）

1. **`import.meta`（`MetaProperty` 的另一半）**：Stage 23 仅开放 `new.target`；`import.meta`（如 `import.meta.url`）涉及静态模块路径与可复现构建边界，留待独立评估。
2. **动态 `extends` 表达式（Mixin 模式 `class Sub extends getBase()`）**：因运行时未知基类实例布局与静态定长对象模型冲突，Stage 23 第一阶段仅支持 `extends` 指向编译期已知静态类（或其单态化实例），动态 Mixin 留待通用接口/trait 布局 RFC 再议。
