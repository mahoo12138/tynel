# TypeScript 兼容性与运行时能力矩阵

> 文档版本：1.0（Stage 16 基线重建）
> 修订日期：2026-12-04
> 当前里程碑：Stage 16（Language Baseline）已完成；代码审计基线 `490f5f7`（含 Stage 15 收口 `7c303eaf` 及后续 Phase 3A/3B/3C 语言与类型演进提交）
> 语法基线：`microsoft/typescript-go` 标签 `typescript/v7.0.2`，提交 `2bd066d87f5b`
> 关联文档：[语言宪章](../../LANGUAGE.md)、[长期路线图](../../ROADMAP.md)、[v1 版本冻结规范](../reference/release-v1-freeze.md)、[操作支持表](../reference/support.md)、[语义索引](semantics/README.md)、[Stage 16 综合审计报告](../validation/stage-16-language-baseline.md)

## 1. 读法与四维评估模型

本矩阵以当前源码、自动化测试与 `./bin/tynel dump` 实时输出为唯一事实来源，按四个独立维度记录能力状态，杜绝把「Parser 能解析」误写成「语言已支持」：

| 维度 | 核心问题 | 取值说明 |
| --- | --- | --- |
| Grammar（语法） | 锁定前端 `typescript/v7.0.2` 能否识别；是否属于 Tynel 扩展 | `parsed`（前端可解析）、`tynel-ext`（Tynel 扩展）、`—`（非语法层） |
| Type Semantics（类型语义） | 是否由 `compiler/sema` 独立定义、检查并给出稳定诊断 | `SEMA`（Tynel 独立检查）、`SEMA+Facts`（SEMA 裁决并消费受控前端事实）、`拒绝`（能力/类型层明确拒绝）、`未定义` |
| Runtime Semantics（运行时语义） | 是否存在明确的 Tynel 运行时行为、错误与资源契约 | `已验证`（有原生运行证据）、`编译期擦除`（纯类型特性，零运行时指令）、`拒绝`（编译期拒绝）、`未实现` |
| Backend / Platform（后端与平台） | NIR Schema 6、Go Fork 生产后端与 C99 差分后端的覆盖情况 | `GoFork+C99`、`GoFork`（C99 显式拒绝）、`编译期擦除`、`拒绝` |

统一能力状态词汇（沿用[语言宪章](../../LANGUAGE.md)）：

| 状态 | 含义 |
| --- | --- |
| `supported` | Grammar、SEMA、NIR、Runtime（非纯类型）与 Go Fork 后端均通过正向/负向/边界/回归验证 |
| `syntax-only` | 前端可识别语法，尚无可执行路径或稳定拒绝路径 |
| `planned` | 已纳入 Stage 17–20 路线图，当前仍按稳定诊断拒绝或未开放 |
| `rejected` | 当前有明确编译期拒绝与稳定错误码（长期可能为 `planned`、`deferred` 或 `not-targeted`） |
| `deferred` | 技术方向未定，需独立 RFC 评估 |
| `not-targeted` | 明确不属于 Tynel 语言目标 |

## 2. 工程与版本基线（实测）

| 项目 | 当前基线值 |
| --- | --- |
| 编译器版本 | `tynel 0.1.0`（审计提交 `490f5f7`，Stage 15 收口基线 `7c303eaf`） |
| TypeScript 语法前端 | `microsoft/typescript-go` `typescript/v7.0.2`（提交 `2bd066d87f5b`，Apache-2.0） |
| 语义检查器 | `compiler/sema`（支持 `TYNEL_CHECKER=sema` 独立模式，零依赖 `bridge/tsgo` Checker 语义诊断） |
| 中间表示 | NIR Schema 6（`tynel-nir/6`，Go `nir.Verify` + 纯 Tynel `nir-checker` 双重验证） |
| Go 工具链 | `tynel-toolchain/1`（上游 `go1.27.3`，overlay 模式，零 `src/runtime` / `cmd/link` / `cmd/asm` 补丁） |
| 后端体系 | `gofork`（生产后端，Runtime ABI v1）；`c99`（差分与解耦验证后端，Runtime ABI v2，零 Go Runtime） |
| 标准库与 Native ABI | `tynel-stdlib/1`（**17 个 `@tynel/*` 模块**）；`tynel-native-abi/1`（**313 项原生绑定**） |
| 原生目标 | Tier 1 实机验证：`darwin/arm64`；Tier 2 纯 Go `CGO_ENABLED=0` 交叉编译：`linux/arm64`、`linux/amd64`、`windows/amd64`（`gofork` 同时登记 `darwin/amd64`） |
| 用户命令 | `version`、`init`、`pkg`、`fmt`、`check`、`test`、`doc`、`lsp`、`build`、`run`、`debug`、`profile` |
| 开发命令 | `dump`（`targets` / `toolchain` / `abi` / `natives` / `stdlib` / `facts` / `nir` / `graph` / `modules` / `init`）、`build-ir`、`toolchain` |

---

## 3. TypeScript Grammar 兼容性矩阵（S16.1）

### 3.1 基础值、复合结构与字面量

| 构造 | Grammar | Type Semantics | Runtime Semantics | Backend | 状态 | 边界说明与证据 |
| --- | --- | --- | --- | --- | --- | --- |
| `number`（IEEE 754 binary64） | `parsed` | `SEMA` | `已验证` | `GoFork+C99` | `supported` | NIR 保存 64 位位模式；`-0`、`NaN`、`±Inf` 差分一致 |
| `boolean` / `void` / `null` / `undefined` / `never` | `parsed` | `SEMA` | `已验证` | `GoFork+C99` | `supported` | 无隐式真假转换；`never` 作为底类型吸收联合 |
| `string`（字面量、模板插值、`+`、`length`、`===`/`!==`） | `parsed` | `SEMA` | `已验证` | `GoFork+C99` | `supported` | UTF-16 code unit 语义；模板插值 `` `${expr}` `` 已支持；`s[i]` 与字符串属性方法仍按 `cap.unknown-field`/`cap.unsupported-syntax` 拒绝（由 `@tynel/text` 提供） |
| 静态对象字面量、属性读写、可选属性、展开 `{...a, ...b}` | `parsed` | `SEMA` | `已验证` | `GoFork+C99` | `supported` | 支持字段读写、递归对象、`readonly` 检查（`sema.readonly-assign`）；`===` 比较引用身份 |
| 数组字面量、索引读写、`length`、展开 `[...xs]` | `parsed` | `SEMA` | `已验证` | `GoFork+C99` | `supported` | 同质数组；越界按数据错误退出码 `6`；数组方法语法继续拒绝（由 `@tynel/collections` 提供） |
| 定长元组与可变参数元组（`[A, ...B]`） | `parsed` | `SEMA` | `已验证` | `GoFork+C99` | `supported` | 常量索引编译期检查，越界拒绝；可变参数元组展平已在 `3ce2728` 落地 |
| `enum`（数字/字符串确定性枚举） | `parsed` | `SEMA` | `已验证` | `GoFork+C99` | `supported` | 支持 `switch` 穷尽与跨模块/命名空间读取；`const enum`、计算成员与反向映射继续按 `cap.unsupported-syntax` 拒绝 |
| `bigint` / `symbol`（除 `Symbol.iterator` 协议外） | `parsed` | `未定义` | `未实现` | `拒绝` | `deferred` | 类型枚举已预留 `KindBigInt`/`KindSymbol`，能力层按 `cap.bad-type` 拒绝 |

### 3.2 声明、函数与类

| 构造 | Grammar | Type Semantics | Runtime Semantics | Backend | 状态 | 边界说明与证据 |
| --- | --- | --- | --- | --- | --- | --- |
| 顶层函数、直接/相互递归、参数、重载 | `parsed` | `SEMA` | `已验证` | `GoFork+C99` | `supported` | 支持尾部可选参数、默认参数、尾部剩余参数 `...args`、同文件函数/方法重载；禁用入口名 `main`（`cap.entry-name`） |
| 箭头函数、匿名函数表达式、`void` 函数值、词法闭包 | `parsed` | `SEMA` | `已验证` | `GoFork+C99` | `supported` | 支持可变捕获 `let` 堆单元装箱（`OpClosure`），保持 Go GC 指针可见 |
| 顶层 `const`、块内 `const`/`let`、跨模块只读 `const` | `parsed` | `SEMA` | `已验证` | `GoFork+C99` | `supported` | 模块 `Globals` 表 + `__init$N`；支持 TDZ 检查（`cap.const-tdz`）；模块级 `let` 仍按 `cap.module-let` 拒绝；`var` 按 `cap.unsupported-syntax` 拒绝 |
| 解构绑定与参数解构（含对象/数组/元组 `...rest`） | `parsed` | `SEMA` | `已验证` | `GoFork+C99` | `supported` | 对象、数组、元组解构及 `...rest` 剩余解构已在 `a2ead89` 落地 |
| `class` 基础、继承、多态、抽象类、`super`、`instanceof` | `parsed` | `SEMA` | `已验证` | `GoFork+C99` | `supported` | 支持 `constructor`、参数属性、实例/静态成员、`private`/`protected`/`readonly`、`implements`、`extends` 单继承、`abstract`、`override` 与 `Error` 子类化；未绑定方法逃逸按 `cap.unbound-method` 拒绝 |
| 泛型类、泛型方法、泛型基类继承、`get`/`set` 访问器 | `parsed` | `SEMA` | `已验证` | `GoFork+C99` | `supported` | 已在 `3ce2728` 与 `934e328` 落地（单态化与访问器降低），含 `tests/source/generics_protocol_test.go` 与 `phase3b_accessors_generic_base_test.go` |
| ECMAScript 私有字段 `#field`、私有方法与私有访问器 | `parsed` | `SEMA` | `已验证` | `GoFork+C99` | `supported` | Stage 18 `S18.1` 落地：按声明类 ID 词法隔离编码（`$priv$<id>$<name>`），支持实例/静态私有字段、`readonly #id`、`#method()`、`get #x`/`set #x`、同类他实例访问及子类同名 `#field` 隔离；外部越权访问在默认模式与 `TYNEL_CHECKER=sema` 均拒绝（`sema.private-access`） |
| `declare` / `.d.ts` 环境声明（用户源码侧） | `parsed` | `SEMA` | `编译期擦除` | `GoFork+C99` | `supported`（类型空间） | Stage 18 `S18.2` 落地：支持用户侧 `.d.ts` 声明文件的 `import type` / `export type` 消费（含混合环境签名 `.d.ts`）以及 `.ts` 内 `declare type`/`declare interface`；从 `.d.ts` 导入运行时值按 `cap.ambient-value-import` 拦截，`.ts` 内无实现的 `declare function/const/class` 继续按 `cap.unsupported-declaration` 拒绝 |
| TypeScript `namespace` 与模块增强 | `parsed` | `SEMA` | `已验证` | `GoFork+C99` | `supported` | Stage 18 `S18.3` 落地：支持同文件与跨模块 `export namespace`（常量/函数/类/枚举/嵌套 `A.B`/同名合并，确定性 `$ns$<Path>$<member>` 降级，零运行时对象开销）以及纯类型 `declare module` / `declare global` / `declare namespace`（编译期擦除）；非 `.d.ts` 中含值声明的 `declare module` 与 `declare namespace` 按 `cap.unsupported-declaration` 拒绝 |
| 装饰器（Decorators） | `parsed` | `拒绝` | `拒绝` | `拒绝` | `deferred` | Stage 18 `S18.7` 评估收口：Stage 3 与 legacy 装饰器依赖一等类构造器、运行期原型/方法替换与动态元数据，与当前静态类布局及冻结的 NIR Schema 6 冲突，继续延期至独立 RFC；前端与能力层已补齐类/方法/字段/访问器/参数装饰器的显式 `cap.unsupported-syntax` 拦截（杜绝静默忽略） |

### 3.3 表达式、运算符与控制流

| 构造 | Grammar | Type Semantics | Runtime Semantics | Backend | 状态 | 边界说明与证据 |
| --- | --- | --- | --- | --- | --- | --- |
| 算术 `+ - * / %`、一元 `- ~ !`、32 位位运算 `& \| ^ << >> >>>` | `parsed` | `SEMA` | `已验证` | `GoFork+C99` | `supported` | 遵循 binary64 与 ECMA-262 `ToInt32`/`ToUint32`；`==` / `!=` 按 `cap.bad-operator` 拒绝 |
| 比较 `< <= > >= === !==`、短路 `&& \|\|`、三元 `? :` | `parsed` | `SEMA` | `已验证` | `GoFork+C99` | `supported` | 从左到右严格求值；未选中分支不执行 |
| 空值合并 `??` 与可选链 `?.` / `?.[]` / `?.()` | `parsed` | `SEMA` | `已验证` | `GoFork+C99` | `supported` | 左侧只求值一次，右侧惰性求值 |
| 复合赋值（`+= -= *= /= %= &= \|= ^= <<= >>= >>>=`）与 `++`/`--` | `parsed` | `SEMA` | `已验证` | `GoFork+C99` | `supported` | 仅允许独立语句与 `for` 更新；值位置赋值按 `cap.assignment-value` 拒绝 |
| `typeof`、`"prop" in obj`、`instanceof` 缩窄 | `parsed` | `SEMA` | `已验证` | `GoFork+C99` | `supported` | 均具备独立 SEMA CFG 缩窄验证 |
| `if`/`else`、`while`、`do...while`、经典 `for`、`switch`、循环标签 | `parsed` | `SEMA` | `已验证` | `GoFork+C99` | `supported` | `switch` 支持判别联合与枚举穷尽检查，非空穿透按 `cap.switch-fallthrough` 拒绝 |
| `try` / `catch` / `finally` / `throw` 与 `Error` 栈展开 | `parsed` | `SEMA` | `已验证` | `GoFork+C99` | `supported` | 支持 `Error` 及内置/用户子类，跨闭包/跨模块展开，未捕获异常退出码 `8`；`throw` 非 `Error` 按 `cap.throw-non-error` 拒绝 |
| `async` / `await` 与 `Promise<T>` 组合器 | `parsed` | `SEMA` | `已验证` | `GoFork` | `supported` | 支持 `Promise.resolve`/`reject`/`all`/`race`/`allSettled`；C99 后端按 `backend.unsupported-nir-feature` 构建前显式拒绝 |
| `for...of`、静态 `[Symbol.iterator]()`、`function*` / `yield` / `yield*` | `parsed` | `SEMA` | `已验证` | `GoFork+C99` | `supported` | 已在 `490f5f7` 落地：支持数组、`Generator<T>`（`.next()`）与实现 `[Symbol.iterator]()` 的类；`Generator.next(arg)` 双向传参仍按 `cap.arg-count` 拒绝 |
| `async function*` 与 `for await...of`（Async Iterator） | `parsed` | `SEMA` | `已验证` | `GoFork` | `supported` | Stage 18 `S18.5` 落地：支持 `async function*`、`yield`/`yield Promise`/`yield*`、`AsyncGenerator<T>`（`await .next()`）、`for await...of`（含 `break` 保持游标、`Promise<T>[]` 与同步可迭代）、`[Symbol.asyncIterator]()` 类与 `async *[Symbol.asyncIterator]()`；`AsyncGenerator.next(arg)` 双向传参仍按 `cap.arg-count` 拒绝，非 `async` 函数内 `for await...of` 按 `sema.invalid-await` 拒绝，C99 后端按 `backend.unsupported-nir-feature` 显式拒绝 |
| `using` / `await using`（Explicit Resource Management） | `parsed` | `SEMA` | `已验证` | `GoFork+C99`（`await using` 限 `GoFork`） | `supported` | Stage 18 `S18.6` 落地：支持块级 `using`（`[Symbol.dispose]()`）与异步 `await using`（`[Symbol.asyncDispose]()` 或回退 `[Symbol.dispose]()`），涵盖单/多声明严格 LIFO 释放、提前 `return`/`break`/`continue`/`throw` 栈展开、继承覆写虚分派与可空 `T \| null`/`T \| undefined` 保护；模块顶层 `using` 按 `cap.unsupported-syntax` 拒绝，非 `async` 函数内 `await using` 按 `sema.invalid-await` 拒绝 |
| `for...in` | `parsed` | `SEMA` | `已验证` | `GoFork+C99` | `supported` | Stage 18 `S18.7` 落地：支持静态形状对象、接口、交叉对象（`A & B`）及类实例（含继承字段）的键枚举，自动跳过 `#private` 私有字段与未赋值可选属性，支持 `break`/`continue`/循环标签与 `let` 闭包捕获，零 NIR Schema 6 扩展；数组与模块级 `for...in` 继续按 `cap.unsupported-syntax` 拒绝 |
| `satisfies` 约束检查表达式 | `parsed` | `SEMA` | `编译期擦除` | `GoFork+C99` | `supported` | Stage 17 `S17.1` 落地：SEMA 独立校验约束且保留原表达式精确类型，NIR 零开销擦除；`satisfies any` 仍按 `cap.any` 拒绝 |
| `as` / `<T>x` / `x!` | `parsed` | `拒绝` | `拒绝` | `拒绝` | `rejected` | 继续按 `cap.type-escape` 严格拒绝，保持零不安全类型逃逸红线 |
| `eval` / 动态 `Function` / `with` | `parsed` | `拒绝` | `拒绝` | `拒绝` | `not-targeted` | `cap.forbidden-global` / `cap.unsupported-syntax`，永久不纳入目标 |
| JSX / TSX | `parsed` | `未定义` | `未实现` | `拒绝` | `deferred` | 非 Stage 18 默认阻塞项，需独立需求与 RFC |

### 3.4 模块系统

| 构造 | Grammar | Type Semantics | Runtime Semantics | Backend | 状态 | 边界说明与证据 |
| --- | --- | --- | --- | --- | --- | --- |
| 显式相对 `.ts` 命名/默认/命名空间/类型/副作用导入导出 | `parsed` | `SEMA` | `已验证` | `GoFork+C99` | `supported` | 支持 `export * from` 与冲突检测（`module.duplicate-export`）、无环依赖图（`graph.cycle`）与确定性初始化顺序 |
| `@tynel/*` 内置标准库模块与本地包（`tynel.json`/`tynel.lock`） | `tynel-ext` | `SEMA` | `已验证` | `GoFork` | `supported` | 16 个内置模块与本地 `path`/`archive` 依赖；未知裸说明符按 `project.bare-module` 拒绝 |
| 动态 `import()` | `parsed` | `未定义` | `未实现` | `拒绝` | `deferred` | 需在 Stage 18 `S18.3` 评估 AOT 静态依赖图边界 |
| CommonJS `require` / npm 解析 / JSON 模块 | `—` | `未定义` | `未实现` | `拒绝` | `not-targeted` | 不以 Node.js / npm 生态兼容为目标 |

### 3.5 Tynel 独立扩展登记（与原生 TypeScript 区分）

| 扩展项 | 层次 | 说明 |
| --- | --- | --- |
| `@tynel/*` 16 个内置标准库模块 | 模块与标准库 | 编译器内置模块命名空间，提供严格类型化系统/集合/文本/网络/异步/测试能力，替代 JS 全局宿主对象（如 `Math`、`Date`、Node API） |
| 不变品牌值类型（`List<T>`、`Map<K, V>`、`Set<T>`、`Bytes`、`StringBuilder`） | 类型与运行时 | 仅可通过 `import type` 引入并由标准库构造，防止结构伪造，保持 Go GC 指针可见 |
| 确定性 9 级进程退出码契约（`0`–`8`） | 运行时 ABI | 严格区分成功（`0`）、源码/语义错误（`1`）、CLI 用法（`2`）、能力限制（`3`）、环境/供应链（`4`）、内部故障（`5`）、数据错误（`6`）、断言失败（`7`）、未捕获异常（`8`） |

---

## 4. TypeScript Type System 兼容性矩阵（S16.2）

> 审计范围：`compiler/sema/`（`types.go`、`type_eval.go`、`check.go`、`flow.go`、`soundness.go`、`stdlib_check.go`），支持 `TYNEL_CHECKER=sema` 完全脱离 `tsgo` Checker 诊断独立运行。

### 4.1 类型构造与 SEMA 裁决状态

| 类型能力 | Grammar | Type Semantics | Runtime Semantics | 状态 | 边界说明与证据 |
| --- | --- | --- | --- | --- | --- |
| 标量、字面量类型、非递归与递归对象/接口、结构子类型 | `parsed` | `SEMA` | `编译期擦除` | `supported` | 协归纳结构子类型与递归类型等价，含属性测试 `compiler/sema/property_test.go` |
| 多成员联合、判别联合、交叉类型 `A & B`（对象合并） | `parsed` | `SEMA` | `已验证` | `supported` | 冲突交叉属性报 `sema.intersection-conflict` |
| `keyof T`、索引访问 `T[K]`（对象/数组/元组/键联合） | `parsed` | `SEMA` | `编译期擦除` | `supported` | 由 `Evaluator.KeyOf` 与 `evalIndexAccess` 在编译期求值规范化 |
| 泛型函数/接口/别名/类/方法、约束 `extends`、默认类型参数、协议约束 | `parsed` | `SEMA` | `编译期擦除` | `supported` | 单态化生成具体 NIR 实例，不泄漏类型参数到运行时 |
| 条件类型 `T extends U ? X : Y`、`infer` 模式匹配、联合分布求值 | `parsed` | `SEMA` | `编译期擦除` | `supported` | 已在 `ed6c2b0` 落地（`evalConditional` / `matchInfer`），含模板字面量 `infer` 与递归条件类型 |
| 映射类型 `{ [K in keyof T]: ... }`、`±readonly`/`±?`、Key Remapping `as` | `parsed` | `SEMA` | `编译期擦除` | `supported` | 已在 `ed6c2b0` 落地（`evalMapped`），支持同态修饰符保留与 `never` 键过滤 |
| 模板字面量类型与内置字符串变换（`Uppercase`/`Lowercase`/`Capitalize`/`Uncapitalize`） | `parsed` | `SEMA` | `编译期擦除` | `supported` | 已在 `ed6c2b0` 落地（`evalTemplateLiteral` / `evalStringIntrinsic`），含笛卡尔积展开上限 `128` |
| 标准工具类型（`Partial`/`Required`/`Readonly`/`Pick`/`Omit`/`Record`/`Exclude`/`Extract`/`NonNullable`/`ReturnType`/`Parameters`/`Awaited`） | `parsed` | `SEMA` | `编译期擦除` | `supported` | 全部由 SEMA 编译期求值，见 `compiler/sema/type_level_test.go` |
| 控制流缩窄（`if`/`switch`/`while`/`do...while`/`try`/`catch`/`finally`）、用户类型守卫 `x is T`、断言函数 `asserts x` / `asserts x is T` | `parsed` | `SEMA` | `编译期擦除` | `supported` | 含 `cfg_soundness_test.go`（赋值/循环/闭包/方法调用后的缩窄失效与可达性分析） |
| `unknown`（安全顶层类型） | `parsed` | `SEMA` | `编译期擦除` / `受控边界` | `supported`（类型空间） | Stage 17 `S17.1` 落地：与 `any` 彻底分离为 `KindUnknown`，SEMA 完整实现顶层代数、安全缩窄（`typeof`/`instanceof`/nullish/谓词）与未缩窄操作拒绝；无界运行时值槽位受 NIR Schema 6 静态布局约束按 `cap.unknown-runtime` 显式拒绝 |
| `satisfies` 运算符 | `parsed` | `SEMA` | `编译期擦除` | `supported` | Stage 17 `S17.1` 落地：纯编译期约束校验，保留原表达式精确类型，零运行时开销（Go Fork 与 C99 一致） |
| `any`、`as`、`<T>x`、非空断言 `x!` | `parsed` | `拒绝` | `拒绝` | `rejected` | `cap.any` / `cap.type-escape`；保持零 `any` 与零不安全逃逸红线 |
| 高级泛型上下文推导（高阶回调/可选属性/可空联合/交叉模式/BCT 合并） | `parsed` | `SEMA` | `编译期擦除` | `supported` | Stage 17 `S17.5` 落地：SEMA 独立多轮上下文推导（`compiler/sema/generic_infer.go`），支持回调省略尾部参数、对象可选属性、`T \| null`/`T \| undefined` 拆包、交叉约束模式与多点 BCT 合并；展开实参（`...args`）与无上下文可推断的仅返回值类型参数统一报 `sema.unsupported-generic` |

### 4.2 类型计算预算与终止性约束（S17.2 已加固）

| 约束维度 | 当前实现 | 位置 | 状态 |
| --- | --- | --- | --- |
| 类型摘要验证深度/节点数 | `maxTypeDepth = 32`、`maxTypeNodes = 4096` | `compiler/frontend/type.go` | `supported` |
| SEMA 类型求值递归深度 | `maxEvalDepth = 64`（超限统一返回 `EvalBudgetError` 并报 `sema.type-complexity`，移除静默回退） | `compiler/sema/types.go`、`compiler/sema/type_eval.go` | `supported`（S17.2） |
| 模板字面量笛卡尔展开上限 | `maxTemplateExpansion = 128`（超限安全退化为 `string`，含预算测试） | `compiler/sema/type_eval.go`、`compiler/sema/type_level_test.go` | `supported`（S17.2） |
| 类型实例化缓存与总步数预算 | 跨调用实例化 memo 缓存（`maxMemoEntries = 4096`、值隔离拷贝）、直接/互递归循环实例化即时拦截、单次求值总步数预算 `defaultMaxEvalSteps = 10_000`（超限报 `sema.type-complexity` 且不污染缓存） | `compiler/sema/type_memo.go`、`compiler/sema/types.go`、`compiler/sema/type_eval.go` | `supported`（S17.2） |

---

## 5. Go Runtime / Tynel Runtime 能力矩阵（S16.3）

> 审计范围：`runtime/*`（18 个包）与 `compiler/stdlib/declarations/*.d.ts`（17 个模块，313 项 Native ABI 绑定）。本表严格区分 Go 底层能力与 Tynel 公共契约，禁止暴露 Go 内部类型。

| Go Runtime 能力域 | Go 底层能力 | Tynel 当前已暴露 API | 当前状态 | 缺口与 Stage 19 规划 |
| --- | --- | --- | --- | --- |
| GC、对象分配与生命周期 | Go 并发三色 GC、写屏障、栈逃逸分析 | GC 可见对象/数组/闭包布局（`tynel-runtime-abi/1`），`GOGC=1` 压测通过；`tynelrt.ResourceScope`（内部） | `supported` | 语言层 `using`/`await using`（S18.6）接入 `ResourceScope` |
| 异步结果与任务调度 | goroutine 调度器、work-stealing | `Promise<T>`、`async`/`await`、`Promise.all`/`race`/`allSettled`；`@tynel/async`（32 项导出：含 Stage 19 `S19.1` 落地的 `Task<T>`、`taskSpawn`/`taskSpawnWithToken`/`taskAwait`/`taskCancel`/`taskIsDone`/`taskIsCancelled` 与结构化 `TaskGroup` 有界并发/fail-fast 取消原语） | `supported` | S19.1 已完成；后续在 S19.6 补齐可取消定时与运行时诊断原语 |
| 通道通信与多路选择 | Go `chan`、`select` | `@tynel/sync`（`Channel<T>`、`ChannelRecv<T>`、`SelectCase`、`channelNew`/`channelSend`/`channelTrySend`/`channelRecv`/`channelTryRecv`/`channelClose`/`channelIsClosed`/`channelLen`/`channelCap`、`selectRecv`/`selectSend`/`selectTimeout`/`selectWait`/`selectTry`） | `supported` | S19.2 `Channel<T>` 与 S19.3 零 reflect 异构多路选择 `Select` 已全部落地 |
| 互斥、读写锁与同步原语 | `sync.Mutex`、`RWMutex`、`WaitGroup`、`Once`、`Cond`、信号量 | `@tynel/sync`（`Mutex`、`RWMutex`、`WaitGroup`、`Once`、`Semaphore`、`Cond` 及全部 27 项异步/非阻塞操作） | `supported` | S19.4 已完成，全量受控 Error 校验、零协程泄漏 |
| 原子操作与内存模型 | `sync/atomic`、Go Memory Model | `@tynel/sync`（`AtomicInt`/`AtomicBool` 及 `Load`/`Store`/`Add`/`Swap`/`CompareAndSwap` 共 11 项顺序一致原语） | `supported` | S19.5 已完成：安全整数范围 `±(2^53-1)` 溢出保护 + 下文 happens-before 规范 |
| 定时器与周期触发 | `time.Timer`、`time.Ticker` | `@tynel/time` 同步 `sleepMs`、墙上/单调时钟、UTC 历法；`@tynel/async` `sleep` / `withTimeout` | `supported`（基础） | 缺少可取消 `Timer` / `Ticker` 与任务上下文传播（S19.6） |
| 网络轮询、DNS/TCP/TLS/HTTP | Go netpoller、`net`、`crypto/tls`、`net/http` | `@tynel/net`（25 项导出：DNS、TCP、TLS、HTTP Client/Server 含超时控制） | `supported` | 已具备生产基础，Stage 19/20 补齐与 `TaskGroup`/`CancellationToken` 集成 |
| 文件、路径、进程与 I/O | `os`、`path/filepath`、`os/exec` | `@tynel/fs`（21 项）、`@tynel/path`（15 项）、`@tynel/process`（11 项）、`@tynel/io`（8 项） | `supported` | 已支持文本/二进制读写、临时目录、stdin、环境变量与受控 `exec` |
| 文本、集合、字节、编码、正则、JSON、加密、数学、测试 | Go stdlib 与自研线性正则/UTF-16 实现 | `@tynel/text`（46）、`@tynel/collections`（41）、`@tynel/math`（30）、`@tynel/bytes`（18）、`@tynel/json`（17）、`@tynel/encoding`（16）、`@tynel/regex`（13）、`@tynel/test`（10）、`@tynel/crypto`（3） | `supported` | 公共 `.d.ts` 经 `governance_audit_test.go` 守卫零 Go 类型泄漏 |
| 运行时统计、诊断与性能观测 | `runtime.MemStats`、`runtime/pprof`、DWARF | CLI 层 `tynel debug`（DWARF/DAP）、`tynel profile`（CPU/Mem `.pprof`） | `supported`（CLI） | 缺少面向 Tynel 用户代码的基础运行时统计/调度诊断 API（S19.6） |

---

## 6. 工具链、后端与平台矩阵

| 能力 | 状态 | 说明 |
| --- | --- | --- |
| `version`（含 `--json`）、`check`、`build`、`run`、`build-ir` | `supported` | CLI 契约稳定，含退出码 `0`–`8` 与 `--diagnostics=json` |
| `init`、`pkg`、`fmt`、`test`、`doc`、`lsp`、`debug`、`profile` | `supported` | Stage 14 生产工具链验收通过；Stage 17–19 新增语法/API 需在 Stage 20 `S20.4` 同步全量适配 |
| `gofork` 生产后端 | `supported` | 覆盖全部 NIR Schema 6 操作码与 16 个 `@tynel/*` 模块（`TypeKindIntersect` 标为 `limited`，在 SEMA/Lower 展平） |
| `c99` 差分后端 | `supported`（子集） | 支持基础类型、控制流、对象/数组/元组/联合、字符串、闭包、异常（Arena 内存模型）；对 `async`/`Promise`、`Native ABI`、`List`/`Map`/`Set`/`Bytes`/`StringBuilder`、`OpToString` 在构建前通过 `FeatureMatrix` 显式拒绝 |
| `darwin/arm64` | `supported` | Tier 1（`compile-and-run-verified`） |
| `linux/arm64`、`linux/amd64`、`windows/amd64` | `planned` | 本地 `dump targets` 为 Tier 2（`cross-compile-verified`，纯 Go `CGO_ENABLED=0`）；CI 矩阵已配置多平台验证，晋升 Tier 1 需持续保持实机运行门禁 |

---

## 7. TypeScript 基线升级检查流程

升级 `bridge/tsgo` 锁定的 `typescript-go` 版本时，必须按以下顺序执行，禁止无验证追随上游主线：

1. **锁定与差异审查**：记录目标上游 tag 与 commit，审查 `bridge/tsgo/_adapter/` 适配补丁冲突。
2. **语法与诊断回归**：运行 `go test ./compiler/frontend/... ./compiler/capability/... ./compiler/sema/... ./tests/source/...`，核对语法错误码、能力诊断码与 SEMA 独立模式（`TYNEL_CHECKER=sema`）无漂移。
3. **工具链回归**：运行 `compiler/format`、`compiler/docgen`、`internal/lsp` 测试，确认新增 AST 节点不会触发格式化或 LSP 崩溃。
4. **矩阵与版本同步**：更新本文件第 2–4 节、`docs/reference/release-v1-freeze.md` 与验证报告后方可合入。

## 8. 维护规则

1. 特性仅在满足「Parser → Facts → SEMA → NIR/Verify → Runtime/ABI → Go Fork → C99 差分或显式拒绝 → 工具链适配 → 正/负/边界/组合测试」全部 9 项条件后，方可标记为 `supported`。
2. 能力状态变化时，同步更新本表、[操作支持表](../reference/support.md)与[语义索引](semantics/README.md)。
3. 严禁使用含糊的「部分支持」掩盖阻塞层；若仅完成切片，必须明确列出支持与拒绝的具体写法。

## 9. 并发内存模型与 Happens-Before 契约（Stage 19 `S19.5`）

Tynel 并发程序运行在 Go 内存模型之上，全部公开同步与原子原语提供如下跨任务 **happens-before** 保证（程序内无同步原语保护的并发读写构成数据竞争，属于未定义行为）：

1. **任务派发与汇合（`@tynel/async`）**：`taskSpawn` / `taskGroupSpawn` 调用 happens-before 子任务体开始执行；子任务落定 happens-before 对应的 `taskAwait` / `taskGroupWait` 返回。
2. **通道与多路选择（`@tynel/sync`）**：向 `Channel<T>` 发送一个值（含 `selectSend`）happens-before 对应 `channelRecv` / `channelTryRecv` / `selectRecv` 完成接收；`channelClose` happens-before 观察到 `closed === true` 的接收返回。
3. **锁、信号量、等待组与单次执行（`@tynel/sync`）**：
   - `mutexUnlock` happens-before 后续获取同一 `Mutex` 的 `mutexLock` / `mutexTryLock` 返回；`rwMutexUnlock` happens-before 后续 `rwMutexRLock`/`rwMutexLock` 返回；`rwMutexRUnlock` happens-before 后续 `rwMutexLock` 返回。
   - `waitGroupDone`（使计数归零）happens-before `waitGroupWait` 返回；`semaphoreRelease` happens-before 被其唤醒的 `semaphoreAcquire` 返回；`onceDo` 中首次回调执行完毕 happens-before 任何 `onceDo` 返回或 `onceIsDone` 返回 `true`。
   - `condWait` 原子释放关联 `Mutex` 并在被 `condSignal`/`condBroadcast` 唤醒且重新持有 `Mutex` 后返回。
4. **顺序一致原子操作（`AtomicInt` / `AtomicBool`）**：全部原子读写与 RMW 操作（`Load`/`Store`/`Add`/`Swap`/`CompareAndSwap`）均按顺序一致（Sequentially Consistent）全序执行；任意对某原子变量的写操作若被另一任务的读/RMW 观察到，则该写操作 happens-before 该读/RMW 操作。`AtomicInt` 严格限制在 IEEE-754 安全整数范围 `[-9007199254740991, 9007199254740991]` 内，非整数或算术溢出抛出受控 `RangeError` 且不产生部分写入。
