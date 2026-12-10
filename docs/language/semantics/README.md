# Tynel 语言语义索引

> 文档版本：2.0（Stage 25 基线对齐）
> 修订日期：2026-12-10
> 当前里程碑：**Stage 25**（全仓加固、RE2 正则字面量与 `for...of` 解构循环变量；`tynel 0.1.0`，基线提交 `96a4179`，冻结 NIR Schema 7 / `tynel-nir/7` 与 Runtime ABI v4 / `tynel-runtime-abi/4`，独立 SEMA 支持 `default (tsgo + sema)` 与 `TYNEL_CHECKER=sema`，`tynel-stdlib/1` 共 **17 个 `@tynel/*` 模块 / 333 项 `tynel-native-abi/1` 绑定**；详见 [ADR 0011](../../decisions/0011-stage-24-language-and-abi-stabilization.md) 与 [Release Manifest](../../release-manifest.json)）
> 关联文档：[语言宪章](../../../LANGUAGE.md)、[兼容性矩阵](../compatibility.md)、[Grammar Inventory（351 个 `ast.Kind` / 114 条 `GrammarForm`）](../grammar-inventory-ts702.md)、[版本与兼容性政策](../versioning-policy.md)、[长期路线图](../../../ROADMAP.md)、[v1 版本冻结规范](../../reference/release-v1-freeze.md)

## 1. 作用

本索引是 Tynel 语言语义的规范入口。每个语义领域在这里登记状态、规则摘要和详细文档；没有登记为「已定义」的行为，不能从当前实现、Go Runtime 或某个后端的偶然表现反推为语言规范。

状态分为六种：

| 状态 | 含义 |
| --- | --- |
| 已定义 | 有明确的 Tynel 规则、可执行用例和验证记录 |
| 部分定义 | 仅覆盖已验收的受控子集（具体边界以 [Grammar Inventory](../grammar-inventory-ts702.md) 为准），未覆盖部分不得类推 |
| 已确认 | 决策已记录，尚未实现，不能当成当前能力 |
| RFC 草案 | 已有设计提案，尚未决策 |
| 未定义 | 尚无 Tynel 规则，等待 RFC 或 ADR |
| 不适用 | 当前语言目标之外 |

## 2. 已定义的语义

| 领域 | 规则摘要 | 详细文档与证据 |
| --- | --- | --- |
| `number` 与数字字面量 | 固定为 IEEE 754 binary64；按 JavaScript `Number` 规则解析并在 NIR 保存 64 位位模式，不在后端重解析；负零、NaN 和正负无穷有固定行为 | [比较语义](../../reference/comparison.md)、[降低器](../../reference/lowering.md)、[03.02 验收](../../validation/03-02-compare.md) |
| 算术、位运算与幂运算 | `+` `-` `*` `/` `%`、一元 `-x` / `+x` / `~x`、幂运算 `**` / `**=`（复用 ECMA-262 `tynel.math.pow` 原语）与 32 位位运算（`&` `\|` `^` `<<` `>>` `>>>` 及对应复合赋值，遵循 `ToInt32`/`ToUint32`）；左右操作数按源码顺序求值 | [降低器](../../reference/lowering.md)、[兼容性矩阵](../compatibility.md) |
| 比较与严格相等 | `<` `<=` `>` `>=` 只接受 `number`；`===` `!==` 要求两侧类型兼容，对象与类实例比较引用身份，NaN 比较遵循 IEEE 754；永久拒绝宽松相等 `==` / `!=` | [比较语义](../../reference/comparison.md)、[03.02 验收](../../validation/03-02-compare.md) |
| `string` 与模板字面量（部分定义） | UTF-16 code unit 存储；支持字面量、`+` / `+=` 拼接、`length`、`===` / `!==`、`console.log`、模板字符串插值（`` `...${expr}...` ``）与标签模板（`` tag`...${x}...` ``）；字符串处理由 `@tynel/text` 提供，字符串下标访问 `str[i]` 与原型方法仍处于 `deferred` | [字符串 RFC](strings.md)、[S2.1 验收](../../validation/s2-01-nir-schema-3-string.md)、[Grammar Inventory](../grammar-inventory-ts702.md) |
| RE2 正则字面量（部分定义） | Stage 25.2 落地：支持线性时间 RE2 正则字面量 `/pattern/flags`（无状态 `i`/`m`/`s` 标志、`.test()`、`.source` 与 `RegExp` 传递），零 NIR/ABI 改动桥接 `@tynel/regex`；有状态或非 RE2 标志（`g`/`y`/`u`/`v`/`d`）与非法语法在能力层按 `cap.unsupported-regex-flag` / `cap.invalid-regex` 拒绝 | [Grammar Inventory](../grammar-inventory-ts702.md)、[兼容性矩阵](../compatibility.md) |
| 静态对象（部分定义） | 静态形状、必填与可选属性、简写属性 `{ x, y }`、字段读写、对象展开 `{ ...a, ...b }`、解构与 `...rest`、递归对象/接口、`for...in` 静态键枚举、引用身份 `===`；对象字面量内联方法/访问器与动态计算属性名（除内置 `Symbol.*` 协议外）仍未开放 | [对象与数组 RFC](objects-arrays.md)、[S2.2 验收](../../validation/s2-02-objects.md)、[S7.5 验收](../../validation/s7-05-spread-and-in-narrowing.md) |
| 数组与元组（部分定义） | 同质数组与定长/可变参数元组（含具名 `[x: T]` 与可选 `[y?: U]` 元组元素）；下标读写（数组越界按数据错误退出 `6` 且无部分写入，元组越界编译期拒绝）、`length`、展开 `[...xs]`、解构与空槽跳过；稀疏空槽 `[1, , 2]` 拒绝，集合操作通过 `@tynel/collections` 提供 | [对象与数组 RFC](objects-arrays.md)、[S2.3 验收](../../validation/s2-03-arrays.md)、[S7.5 验收](../../validation/s7-05-spread-and-in-narrowing.md) |
| 联合、`null` 与 `undefined` | 多成员联合、可空联合、判别联合与字面量类型；支持 `typeof`、`in`、`instanceof`、用户类型守卫（`x is T`）与断言函数（`asserts x` / `asserts x is T`）控制流缩窄、`??` / `??=`、`?.` / `?.[]` / `?.()`、`switch` 穷尽检查；标签不一致按数据错误退出 `6` | [联合与空值 RFC](unions-null.md)、[类型系统规范](type-system.md)、[S2.4 验收](../../validation/s2-04-nullable-unions.md) |
| 函数值、闭包与生成器（部分定义） | 顶层具名函数（含重载）、箭头函数（表达式体/块体/`void`/`async`）、函数表达式、词法闭包（可变 `let` 堆装箱捕获）、可选/默认/剩余参数与参数解构、间接调用、同步/异步生成器（`function*` / `async function*` / `yield` / `yield*`）；块内嵌套 `function` 声明、生成器函数表达式与 `Generator.next(arg)` 双向传参仍 `deferred` | [函数与闭包 RFC](functions.md)、[组合语义规范](compositional-semantics.md)、[S2.5 验收](../../validation/s2-05-function-values.md) |
| 泛型（函数、接口、别名、类与方法） | 支持泛型函数、泛型接口、泛型类型别名、泛型类与泛型方法，`extends` 约束、默认类型参数、`in`/`out` 型变标注、显式与多轮上下文类型推导；按具体类型单态化，NIR 不保留类型参数；泛型函数的可选/默认/剩余参数仍 `deferred` | [泛型 RFC](generics.md)、[组合语义规范](compositional-semantics.md)、[S2.6 验收](../../validation/s2-06-generics.md) |
| 高级类型系统与独立语义层（SEMA） | 独立语义检查器 `compiler/sema`（支持 `default` 与 `TYNEL_CHECKER=sema`），覆盖协归纳结构子类型与递归类型、交叉类型 `A & B`、`keyof T`、索引访问 `T[K]`、条件类型与 `infer`（含联合分布与型变感知合并）、映射类型（`±readonly`/`±?`/`as` 键重映射）、模板字面量类型与内置字符串变换（展开上限 `128`）、标准工具类型、`unknown` / `satisfies`、`typeof x`（`TypeQuery`）、多态 `this` 类型，以及确定性求值深度/缓存/步数预算（`maxEvalDepth=64`、`defaultMaxEvalSteps=10_000`） | [类型系统规范](type-system.md)、[兼容性矩阵](../compatibility.md) |
| `boolean` 与 `void` | `true` / `false` 为独立标量，不做隐式真假转换，`!` 只接受 `boolean`；`void` 表示无值，一元 `void expr` 求值操作数并产生 `undefined` | [输出格式](../../reference/output.md)、[03.01 验收](../../validation/03-01-boolean.md)、[02.06 验收](../../validation/02-06-void.md) |
| 求值顺序、条件与短路 | 调用实参、二元操作数、条件与分支准备语句按源码顺序求值；`if` / `while` 条件必须为 `boolean`；`&&` / `\|\|` / `??` 及对应逻辑复合赋值（`&&=` / `\|\|=` / `??=`）严格短路，三元式未选中分支不求值；有值函数每条路径必须返回 | [降低器](../../reference/lowering.md)、[分支](../../reference/branches.md)、[返回路径](../../reference/returns.md)、[短路求值](../../reference/short-circuit.md)、[三元式](../../reference/ternary.md) |
| 声明、可变性与确定性资源释放 | 块级 `const` / `let`、模块级 `const`（禁止模块级 `let` 与 `var`）；独立赋值、复合赋值与 `++` / `--`（仅独立语句或 `for` 更新）；块级 `using` / `await using` 按严格 LIFO 顺序及异常展开调用 `[Symbol.dispose]` / `[Symbol.asyncDispose]` | [声明与可变存储](../../reference/mutability.md)、[04.01 验收](../../validation/04-01-mutability.md)、[S3.12 验收](../../validation/s3-12-compound-assign-inc-dec.md) |
| 循环与跳转 | 函数/块内 `while`、`do...while`、经典 `for`、`for...in`（静态对象/类实例）、`for...of` / `for await...of`（数组、Generator、`[Symbol.iterator]`/`[Symbol.asyncIterator]`，含 Stage 25.3 解构循环变量 `for (const [k, v] of ...)` / `for (const { a, b } of ...)`）；支持无标签与带标签 `break` / `continue`（含穿透 `try/finally` 与 `using` 释放） | [循环跳转](../../reference/jumps.md)、[04.03 验收](../../validation/04-03-while.md)、[S3.11 验收](../../validation/s3-11-labeled-loops.md) |
| 递归与调用层 | 直接递归和相互递归共用签名预登记规则；每层调用持有独立参数和局部值 | [递归与调用层](../../reference/recursion.md)、[04.05 验收](../../validation/04-05-recursion.md) |
| 模块、命名空间与初始化 | ESM 相对 `.ts`/`.d.ts`、`@tynel/*` 与本地包导入导出（含默认导出、`export *`、`export * as ns` 聚合再导出与冲突检测）；`namespace` 确定性降级；模块按源码导入顺序深度优先初始化一次，合并为统一 NIR（Schema 7），纯类型导入不产生运行时绑定 | [跨模块名称绑定](../../reference/module-bindings.md)、[初始化顺序](../../reference/init-order.md)、[合并模块](../../reference/merged-program.md)、[S7.6 验收](../../validation/s7-06-enum-overloads-and-modules.md) |
| 输出 | `console.log` 按固定格式输出 `number`、`boolean`、`string` 等基本值；有限值最短可回读，负零、NaN、正负无穷有固定拼写；字符串在输出边界转为 UTF-8 | [输出格式](../../reference/output.md)、[02.06 验收](../../validation/02-06-void.md) |
| 错误分类与语言级异常 | 9 级进程退出码（`0` 成功、`1` 源码错误、`2` CLI 用法错误、`3` 能力限制、`4` 环境缺失、`5` 内部故障、`6` 数据错误、`7` 测试断言失败、`8` 未捕获语言级异常）严格分界；支持 `try` / `catch` / `finally` / `throw`、内置 `Error`（含 `TypeError` / `RangeError` / `SyntaxError` / `ReferenceError`、用户子类、`.ts` 源码栈回溯与 Runtime ABI v4 标准化 `TynelError.payload`）及跨模块/跨闭包/异步展开；禁止 `throw` 非 `Error` 值 | [错误模型 RFC](errors.md)、[S7.1 验收](../../validation/s7-01-errors-and-unwinding.md)、[S7.2 验收](../../validation/s7-02-error-subtypes-and-cross-boundary-unwinding.md)、[ADR 0011](../../decisions/0011-stage-24-language-and-abi-stabilization.md) |
| 一等类、继承与构造器模型 | 静态 `class`、`ClassExpression`、`constructor`、参数属性、`#private` 字段/方法/访问器、静态字段与 `static {}` 初始化块、单继承、`abstract`、`super(...)` / `super.m()`、`new.target`、一等构造器类型（`new (...) => T` / `abstract new (...) => T` / `{ new (...): T }`）与构造器值（`new Ctor(...)`、`C1 === C2`、`x instanceof Ctor`）及静态虚表派发；编译期拒绝抽象类实例化与未绑定方法逃逸 | [一等类与构造器模型规范](classes-and-constructors.md)、[ADR 0009](../../decisions/0009-first-class-classes-rfc.md)、[ADR 0010](../../decisions/0010-nir-schema-7-and-runtime-abi-v3.md)、[ADR 0011](../../decisions/0011-stage-24-language-and-abi-stabilization.md) |
| 泛型、类、闭包与异步组合语义 | 泛型类/方法单态化与构造器工厂、箭头函数词法 `this` 与可变装箱捕获、`ClassExpression` 独立运行时身份、`async` 方法跨 `await` 的 `this` 存活与 `try/catch/finally` 异常转拒绝；GoFork 与 C99 双后端（统一 Runtime ABI v4）严格对拍 | [组合语义规范](compositional-semantics.md)、[泛型 RFC](generics.md)、[函数与闭包 RFC](functions.md) |
| 展开（`spread`）与 `in` 缩窄 | 静态形状下的 `[...xs]`、`{ ...a, ...b }`、`fn(...args)` 调用点展开与静态字符串键 `"prop" in obj` 缩窄；保持从左到右求值与数组引用隔离；泛型与原生调用点展开仍 `deferred` | [S7.5 验收](../../validation/s7-05-spread-and-in-narrowing.md) |
| `enum` 与函数/方法重载 | 确定性数字/字符串 `enum`（含 `switch` 穷尽检查）、同文件函数/方法重载；`const enum`、运行时计算成员、反向映射与局部块内 `enum` 仍 `deferred` | [S7.6 验收](../../validation/s7-06-enum-overloads-and-modules.md) |
| 异步与结构化并发 | `async`/`await`（含顶层 `await`）、`Promise<T>`（单次落定与异常转拒绝）、`Promise.resolve/reject/all/race/allSettled`、`@tynel/async`（`Task`/`TaskGroup`/`CancellationToken`/`Deferred`/`Timer`/`Ticker`/`mapConcurrent`/`runtimeStats`/`runtimeGc`）与 `@tynel/sync`（`Channel`/`Select`/`Mutex`/`RWMutex`/`Semaphore`/`Cond`/`WaitGroup`/`Once`/`AtomicInt`/`AtomicBool`） | [异步与并发规范](async-concurrency.md)、[组合语义规范](compositional-semantics.md) |
| 并发内存模型与对象身份 | DRF-SC 内存模型：冻结程序顺序、模块初始化、Task Spawn/Await、Deferred、Channel、Mutex/RWMutex/Semaphore/WaitGroup/Once 及 Atomic SeqCst 的 Happens-Before 偏序规则；静态对象与 `class` 实例保持引用身份（`===` 比较指针）与跨任务 GC 可见性 | [并发内存模型规范](memory-model.md)、[Runtime ABI 规范](../../reference/runtime-abi.md)、[ADR 0011](../../decisions/0011-stage-24-language-and-abi-stabilization.md) |
| `@tynel/*` 标准库与 Native ABI v1 | `tynel-stdlib/1` 包含 **17 个内置模块**、**333 项 `tynel-native-abi/1` 绑定**（零 Go 内部类型泄漏）：`@tynel/math`、`@tynel/text`（含 `StringBuilder`）、`@tynel/collections`（`List`/`Map`/`Set`，`SameValueZero` 与受控不变品牌句柄）、`@tynel/bytes`、`@tynel/encoding`、`@tynel/json`、`@tynel/regex`、`@tynel/crypto`、`@tynel/path`、`@tynel/fs`、`@tynel/io`、`@tynel/process`、`@tynel/time`、`@tynel/async`、`@tynel/sync`、`@tynel/net`、`@tynel/test` | [Release Manifest](../../release-manifest.json)、[兼容性矩阵](../compatibility.md)、[Stage 20 综合验收](../../validation/stage-20-language-and-runtime-integration.md) |

标为「部分定义」的行只覆盖已经实现并通过验证的受控子集；每个多上下文 AST 节点的细粒度支持与受限边界（114 条 `GrammarForm` 及可执行测试证据）均以 [TypeScript 7.0.2 Grammar Inventory](../grammar-inventory-ts702.md) 为唯一真源，未覆盖部分不得从当前实现类推。

## 3. 未定义、延期与边界语义

以下领域尚未纳入当前冻结基线（NIR Schema 7 / Runtime ABI v4），或属于明确拒绝/不纳入目标的边界。在通过独立 RFC/ADR 并完成六层门禁验收前，均维持当前显式拒绝状态（详见 [Grammar Inventory 缺口台账](../grammar-inventory-ts702.md#2-已审计的真实缺口台账planned--deferred)）。

| 领域 | 状态 | 必须先决定的问题 / 边界说明 | 决策入口 |
| --- | --- | --- | --- |
| JSX / TSX（14 项 AST/Token 节点） | `deferred` | 独立 UI/跨端组件语义与渲染协议，保留给独立 RFC | [Grammar Inventory](../grammar-inventory-ts702.md) |
| 装饰器（`Decorator`） | `deferred` | 类/方法/字段/访问器/参数装饰器的编译期元编程与执行时机语义 | [Grammar Inventory](../grammar-inventory-ts702.md) |
| `BigInt`（`BigIntLiteral` / `BigIntKeyword`） | `deferred` | 任意精度整数表示、NIR 编码、跨后端 ABI 与运算符语义（类型枚举已预留 `KindBigInt`） | [Grammar Inventory](../grammar-inventory-ts702.md) |
| 通用 `symbol` 与 `unique symbol` | `deferred` | 除内置 `Symbol.iterator`/`asyncIterator`/`dispose`/`asyncDispose` 协议外，通用符号值与身份语义尚未定义 | [Grammar Inventory](../grammar-inventory-ts702.md) |
| 动态索引与可调用对象类型签名 | `deferred` | 动态索引签名 `{ [k: string]: V }`（推荐改用 `Map<K, V>`）与可调用对象接口签名 `{ (x: T): R }` 的静态布局语义 | [Grammar Inventory](../grammar-inventory-ts702.md) |
| 对象字面量方法/访问器与字符串下标 | `deferred` | 对象字面量内联方法/getter/setter（`{ m() {}, get x() {} }`）及字符串下标访问 `str[i]`（当前使用 `@tynel/text`） | [Grammar Inventory](../grammar-inventory-ts702.md) |
| 其余延期语法形态 | `deferred` | `accessor` 自动访问器、`import defer`、`ImportType`、`ImportAttributes`（`with { ... }`）、`debugger`、构造器外 `new.target` 与 `import.meta`、模块顶层控制流、局部块内嵌套 `function`/`class`/`enum`、`const enum`、泛型函数可选/默认/剩余参数与 `Generator.next(arg)` | [Grammar Inventory](../grammar-inventory-ts702.md) |
| 通用 C FFI 与外部原生扩展 | 未定义 | `tynel-native-abi/1` 当前仅承载受控内置标准库（333 项绑定向后兼容演进）；面向用户代码的通用 C FFI 与跨语言生命周期管理待独立 RFC | [Runtime ABI 规范](../../reference/runtime-abi.md) |
| 类型逃逸、宽松相等与动态 JS 特性 | 不适用 / `rejected` | `any`、`as`/`<T>x`/`x!`、`==`/`!=`、`var` 为永久拒绝红线；`with`、`delete`、`eval`、CommonJS `import = require` / `export =`、UMD `export as namespace` 永久不纳入目标 | [语言宪章](../../../LANGUAGE.md) |

## 4. 语义文档的最低内容

每个从「未定义」转为「已定义」的领域，至少需要说明：

1. 哪些源码写法属于该语义；
2. 可观察行为和求值顺序；
3. 边界值、错误行为和未选中路径的处理；
4. 与其他特性的组合规则；
5. 对应的正向、负向和运行时用例；
6. 哪些实现选择不属于语言契约。

语义文档先描述行为，再解释当前后端如何实现。不得把「Go 这样实现」写成「Tynel 规定如此」。

## 5. 变更流程

- 影响语言语义的改动先写 ADR 或 RFC，再修改本索引与[兼容性矩阵](../compatibility.md)。
- 新增 `supported` 能力必须同时更新矩阵、本索引和验证记录。
- 发现实现细节正在未经记录地决定用户可见行为时，先补语义文档，再决定是否保留该行为。
- 完成标签不可移动；语义修订用独立文档提交记录。
