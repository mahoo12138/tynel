# Tynel 语言语义索引

> 文档版本：1.0（Stage 16 基线对齐）
> 修订日期：2026-12-04
> 当前里程碑：Stage 16（Language Baseline）已完成（代码审计基线 `490f5f7`，NIR Schema `6`，独立 SEMA，`tynel-stdlib/1` 16 模块 / 249 项 Native ABI 绑定，详见 [Stage 16 综合审计报告](../../validation/stage-16-language-baseline.md)）；后续演进进入 **Stage 17–20（类型系统完备化、TypeScript 语言补齐、Go Runtime 并发能力扩展与全链路集成）**
> 关联文档：[语言宪章](../../../LANGUAGE.md)、[兼容性矩阵](../compatibility.md)、[长期路线图](../../../ROADMAP.md)、[v1 版本冻结规范](../../reference/release-v1-freeze.md)

## 1. 作用

本索引是 Tynel 语言语义的规范入口。每个语义领域在这里登记状态、规则摘要和详细文档；没有登记为「已定义」的行为，不能从当前实现、Go Runtime 或某个后端的偶然表现反推为语言规范。

状态分为六种：

| 状态 | 含义 |
| --- | --- |
| 已定义 | 有明确的 Tynel 规则、可执行用例和验证记录 |
| 部分定义 | 只覆盖 Preview 0 的子集，未覆盖部分不得类推 |
| 已确认 | 决策已记录，尚未实现，不能当成当前能力 |
| RFC 草案 | 已有设计提案，尚未决策 |
| 未定义 | 尚无 Tynel 规则，等待 RFC 或 ADR |
| 不适用 | 当前语言目标之外 |

## 2. 已定义的语义

| 领域 | 规则摘要 | 详细文档与证据 |
| --- | --- | --- |
| `number` 表示 | 固定为 IEEE 754 binary64；NIR 保存 64 位位模式；负零、NaN 和正负无穷有固定行为 | [比较语义](../../reference/comparison.md)、[03.02 验收](../../validation/03-02-compare.md) |
| 数字字面量 | 按 JavaScript `Number` 规则解析，不在后端做十进制重解析 | [降低器](../../reference/lowering.md)、[02.05 验收](../../validation/02-05-lower.md) |
| 算术运算 | `+` `-` `*` `/` 接受两个 `number`；左右操作数按源码顺序求值 | [降低器](../../reference/lowering.md) |
| 比较与严格相等 | `<` `<=` `>` `>=` 只接受 `number`；`===` `!==` 要求两侧同为 `number`、`boolean`、`string` 或同一对象形状；对象比较引用身份；NaN 比较遵循 IEEE 754 | [比较语义](../../reference/comparison.md)、[03.02 验收](../../validation/03-02-compare.md) |
| `string`（部分定义） | UTF-16 code unit 存储；字面量、`+` 拼接、`length`、`===` / `!==` 和 `console.log` 可用；索引、`slice`、模板插值和字符串方法未定义 | [字符串 RFC](strings.md)、[S2.1 验收](../../validation/s2-01-nir-schema-3-string.md) |
| 静态对象（部分定义） | 静态形状、必填属性、对象字面量、字段读取和引用身份；对象 `===` 不比较内容 | [对象与数组 RFC](objects-arrays.md)、[S2.2 验收](../../validation/s2-02-objects.md) |
| 数组与元组（部分定义） | 同质数组与定长元组；字面量按源码顺序求值，索引先求值数组再求值下标；`length` 返回当前元素个数；S4.4 `@tynel/collections` 提供独立复制的 `T[]` 辅助函数；数组越界按数据错误退出 6，元组越界在编译期拒绝；方法语法与数组 `===` 仍未开放 | [对象与数组 RFC](objects-arrays.md)、[S2.3 验收](../../validation/s2-03-arrays.md)、[S4.4 验收](../../validation/s4-04-collections-module.md) |
| 可空联合（部分定义） | `T \| null` / `T \| undefined`；空值比较生成标签检查；前端缩窄后的成员读取由降低器显式拆箱；标签不一致按数据错误退出 6 | [联合与空值 RFC](unions-null.md)、[S2.4 验收](../../validation/s2-04-nullable-unions.md) |
| 函数值（部分定义） | 无捕获箭头（表达式体或块体）与匿名函数表达式提升成合成具名函数；顶层函数值、函数类型参数/返回值和间接调用；函数值不能输出，也没有身份比较 | [函数与闭包 RFC](functions.md)、[S2.5 验收](../../validation/s2-05-function-values.md)、[S3.4 验收](../../validation/s3-04-block-functions.md) |
| 泛型函数（部分定义） | 调用点从实参推断类型实参，按具体类型单态化成独立函数；NIR 不保留类型参数；泛型接口和约束驱动操作未定义 | [泛型 RFC](generics.md)、[S2.6 验收](../../validation/s2-06-generics.md) |
| `boolean` | `true` / `false` 是独立标量；不做数字真假转换；`!` 只接受 `boolean` | [03.01 验收](../../validation/03-01-boolean.md) |
| `void` | 只表示「没有值」；只能作为函数返回类型和调用语句的结果 | [输出格式](../../reference/output.md)、[02.06 验收](../../validation/02-06-void.md) |
| 求值顺序 | 调用实参、二元操作数、条件与分支准备语句按源码顺序执行；右侧准备语句不能提前到左侧之前 | [降低器](../../reference/lowering.md)、[03.07 验收](../../validation/03-07-combine.md) |
| 条件求值 | `if` 和 `while` 的条件必须是 `boolean`；条件只求值一次；未选中的分支不执行但照样检查 | [分支](../../reference/branches.md)、[03.03 验收](../../validation/03-03-branch.md) |
| 返回路径 | 有值函数的每条路径都必须结束；`if` 只有两臂都结束才算覆盖 | [返回路径](../../reference/returns.md)、[03.04 验收](../../validation/03-04-returns.md) |
| 布尔短路 | `&&` / `||` 左侧求值一次；未选中的右侧不执行；结果绑定到临时值 | [短路求值](../../reference/short-circuit.md)、[03.05 验收](../../validation/03-05-short.md) |
| 三元式 | 条件求值一次；只有选中的分支执行；两臂必须同为标量、同一对象形状、同一数组或同一元组 | [三元式](../../reference/ternary.md)、[03.06 验收](../../validation/03-06-ternary.md) |
| 声明与可变性 | `const` 不可赋值；`let` 必须带初值；赋值右值先求值再写入；简单赋值、`+=` / `-=` / `*=` / `/=` 与 `++` / `--` 只作为独立语句或 `for` 更新 | [声明与可变存储](../../reference/mutability.md)、[04.01 验收](../../validation/04-01-mutability.md)、[S3.12 验收](../../validation/s3-12-compound-assign-inc-dec.md) |
| 循环与跳转 | `while` 每轮重新检查条件，可能零次执行；经典 `for`、同质数组 `for...of` 与至少执行一次的 `do...while` 可用；`break` / `continue` 无标签时作用于最近循环，带标签时跨层指向同名循环，`continue` 执行目标循环的更新或条件步骤；循环体有独立作用域 | [循环跳转](../../reference/jumps.md)、[04.03 验收](../../validation/04-03-while.md)、[S3.11 验收](../../validation/s3-11-labeled-loops.md) |
| 递归与调用层 | 直接递归和相互递归共用签名预登记规则；每层调用持有独立参数和局部值 | [递归与调用层](../../reference/recursion.md)、[04.05 验收](../../validation/04-05-recursion.md) |
| 模块绑定 | 命名导入绑定到导出声明的完整身份；类型导入不产生运行时绑定 | [跨模块名称绑定](../../reference/module-bindings.md)、[05.04 验收](../../validation/05-04-bindings.md) |
| 模块初始化 | 按源码导入顺序深度优先；共享依赖只执行一次；纯类型依赖不执行 | [初始化顺序](../../reference/init-order.md)、[05.05 验收](../../validation/05-05-init.md) |
| 模块合并 | 全部模块合并成一个 NIR；模块函数加前缀，模块体变成 `__init$N`；入口按顺序调度 | [合并模块](../../reference/merged-program.md)、[05.06 验收](../../validation/05-06-merge.md) |
| 输出 | `console.log` 只接受一个 `number`、`boolean` 或 `string`；有限值最短可回读，负零、NaN、正负无穷有固定拼写；字符串在输出边界转成 UTF-8 | [输出格式](../../reference/output.md)、[02.06 验收](../../validation/02-06-void.md) |
| `@tynel/math` 与 Native ABI v1（部分定义） | 8 个编译期 binary64 常量与 22 个纯数学函数（命名与重命名导入），实参从左到右求值，`round` / `pow` / `min` / `max` 遵守 ECMA-262 与负零/NaN 规则；原生函数暂不可直接作函数值，全局 `Math` 保持拒绝 | [S4.1 规格](../../specs/s4-01-math-module/spec.md)、[S4.1 验收](../../validation/s4-01-math-module.md) |
| `@tynel/text`（部分定义） | 21 个定长 UTF-16 纯文本函数（`slice`/`substring`/`indexOf`/`lastIndexOf`/前后缀/`trim`/`charAt`/`charCodeAt`/`fromCharCode`/`repeat`），保留孤立代理项、`NaN` 与 ECMA-262 空白集边界；`repeat` 非法次数按状态 `6` 退出，字符串下标与方法仍拒绝 | [S4.2 规格](../../specs/s4-02-text-module/spec.md)、[S4.2 验收](../../validation/s4-02-text-module.md) |
| `@tynel/process` 与 `@tynel/io`（部分定义） | `@tynel/process` 提供 `argCount`、`argAt`（越界退出 `6`）与受控 `exit`；`@tynel/io` 提供按源码顺序的 UTF-8 `writeStdout*` 与 `writeStderr*`；`tynel run -- <args...>` 透传参数，stdin 与环境变量仍未定义 | [S4.3 规格](../../specs/s4-03-process-io-modules/spec.md)、[S4.3 验收](../../validation/s4-03-process-io-modules.md) |
| `@tynel/collections`（部分定义） | 导出受控不变品牌类型 `List<T>`（纯类型导入、`*struct { items []T }` 引用身份 `===`/`!==`）与 `17` 个集合/数组函数（`alloc`/`read`/`mutate`/`pure` 副作用分类、ECMA-262 切片、非法下标/容量/空弹出退出 `6`）；`Map` / `Set`、`.push()` 与未确定泛型调用仍未定义 | [S4.4 规格](../../specs/s4-04-collections-module/spec.md)、[S4.4 验收](../../validation/s4-04-collections-module.md) |
| `@tynel/path` 与 `@tynel/fs`（部分定义） | `@tynel/path` 提供 POSIX 纯词法路径常量/函数（UTF-16、`parse`/`format`、`ParsedPath`）；`@tynel/fs` 采用无异常扁平 `FsStatus` / `FsResult<T>` / `FsStat` 显式错误返回（UTF-8、`64 MiB` 读取上限、`EINVAL`/`ENOENT`/`EACCES`/`EISDIR`/`ENOTDIR`）；流句柄与二进制字节缓冲仍未定义 | [S4.5 规格](../../specs/s4-05-path-fs-modules/spec.md)、[S4.5 验收](../../validation/s4-05-path-fs-modules.md) |
| `@tynel/time` 与标准库清单（部分定义） | `@tynel/time` 提供毫秒常量（`MILLISECOND`..`DAY`）、墙上/单调时钟与同步休眠（`clock` 副作用，非法休眠退出 `6`），以及无异常 `TimeResult<T>` / `UtcDateTime` 严格 UTC 历法与 RFC 3339 解析格式化（`[0000..9999]`）；`tynel-stdlib/1` 清单（9 模块、111 项 `tynel-native-abi/1` 绑定）经 `dump stdlib` 与 `release.json` v3 校验；本地时区与异步定时器仍未定义 | [S4.6 规格](../../specs/s4-06-time-stdlib-release/spec.md)、[S4.6 验收](../../validation/s4-06-time-stdlib-release.md)、[Stage 6 综合验收](../../validation/stage-6-tooling.md) |
| `@tynel/test`（部分定义） | Stage 6 `S6.3` 新增第 9 个内置标准库模块，提供 10 项类型安全原生断言原语；`runtime/testrt` 在断言失败时以专用退出码 `7` 终止测试用例；与 `tynel test` 子进程隔离发现器配合工作 | [S6.3 规格](../../specs/s6-03-test-runner/spec.md)、[S6.3 验收](../../validation/s6-03-test-runner.md) |
| 错误分类与语言级异常 | 源码错误（退出 1）、能力限制（退出 3）、数据错误（退出 6）、断言失败（退出 7）与未捕获语言级 `Error` 异常（退出 8）严格分界；支持 `try` / `catch` / `finally` / `throw`、内置 `Error`（含 `TypeError` / `RangeError` / `SyntaxError` / `ReferenceError` 及 `.ts` 源码栈回溯）与跨模块/跨闭包展开 | [错误模型 RFC](errors.md)、[S7.1 验收](../../validation/s7-01-errors-and-unwinding.md)、[S7.2 验收](../../validation/s7-02-error-subtypes-and-cross-boundary-unwinding.md) |
| 一等类、继承与构造器模型 | 静态 `class`、`ClassExpression`、`constructor`、参数属性、`#private`/静态字段与 `static {}` 初始化块、单继承、`abstract`、`super(...)`/`super.m()`、`new.target`、一等构造器值（`new Ctor(...)`、`C1 === C2`、`x instanceof Ctor`）及静态虚表派发；编译期拒绝抽象类实例化与未绑定方法逃逸 | [一等类与构造器模型规范](classes-and-constructors.md)、[ADR 0009](../../decisions/0009-first-class-classes-rfc.md)、[ADR 0010](../../decisions/0010-nir-schema-7-and-runtime-abi-v3.md) |
| 泛型、类、闭包与异步组合语义 | 泛型类/方法单态化与构造器工厂、箭头函数词法 `this` 与可变装箱捕获、`ClassExpression` 独立运行时身份、`async` 方法跨 `await` 的 `this` 存活与 `try/catch/finally` 异常转拒绝；GoFork 与 C99 双后端严格对拍 | [组合语义规范](compositional-semantics.md)、[泛型 RFC](generics.md)、[函数与闭包 RFC](functions.md) |
| 展开（`spread`）与 `in` 缩窄 | 静态形状下的 `[...xs]`、`{ ...a, ...b }`、`fn(...args)` 调用点展开与静态字符串键 `"prop" in obj` 缩窄；保持从左到右求值与数组引用隔离 | [S7.5 验收](../../validation/s7-05-spread-and-in-narrowing.md) |
| `enum`、函数重载与模块默认导出/`export *` | 确定性数字/字符串 `enum`（含 `switch` 穷尽检查）、同文件函数/方法重载、`export default` / 默认与混合导入、`export * from`（含冲突导出检测）；拒绝 `const enum`、计算成员与反向映射 | [S7.6 验收](../../validation/s7-06-enum-overloads-and-modules.md) |
| 内存与对象身份（部分定义） | 静态对象与 `class` 实例有用户可见的引用身份：`===` 比较指针，不比较字段；数组和元组暂时没有身份比较。ABI v1 预览固定了对象、数组、元组、联合、类实例与字符串的 GC 可见指针布局；长期独立 GC 契约仍未定义 | [Runtime ABI v1](../../reference/runtime-abi.md)、[S2.2 验收](../../validation/s2-02-objects.md)、[Stage 7 综合验收](../../validation/stage-7-errors-and-syntax.md) |

标为「部分定义」的行只覆盖已经实现并通过验证的子集：字符串有最小闭环，对象有静态形状第一个切片，数组和元组有字面量、索引与长度，联合有可空两成员切片，函数值有无捕获箭头与间接调用切片，泛型有函数单态化切片；未覆盖部分不能从当前实现类推。

## 3. 未定义的语义

以下领域尚未形成完整的 Tynel 规范，或仅处于 Stage 6B 规划状态。实现中出现的任何布局、指针或运行时行为都只是当前后端选择，不能作为语言语义引用。Stage 2 的五份 RFC 已经确认；Stage 3 与 Stage 4–6 已验收项已回填至第 2 节与[兼容性矩阵](../compatibility.md)；Stage 6B 的 14 个工作包边界见 [ADR 0006](../../decisions/0006-bootstrap-readiness-language-and-stdlib.md) 与 [Stage 6B 实施计划](../../plans/stage-6b.md)，在未实现并验收前仍维持当前拒绝或未定义状态。

| 领域 | 状态 | 必须先决定的问题 | 决策入口 |
| --- | --- | --- | --- |
| 对象模型（扩展） | 已确认（S3.9 已实现可选属性；写入与递归规划于 `S6B.1`/`S6B.4`） | 字段写入求值顺序与局部变更（`S6B.1`）；递归对象/接口（`S6B.4`）；显式 `undefined` 字段值与结构性放宽 | [对象与数组 RFC](objects-arrays.md)、[Stage 6B 计划](../../plans/stage-6b.md) |
| 数组模型（扩展） | 已确认（下标写入规划于 `S6B.1`） | 数组下标原位写入与越界无部分写入不变量（`S6B.1`）；方法语法、扩容与身份比较；首版只做同质字面量、索引和长度 | [对象与数组 RFC](objects-arrays.md)、[Stage 6B 计划](../../plans/stage-6b.md) |
| 联合、`null` 与 `undefined`（扩展） | 已确认（多成员/判别联合与 `switch` 规划于 `S6B.5`） | 字面量类型、多成员/判别联合、`tag` 与 `typeof` 缩窄及 `switch` 语义（`S6B.5`）；嵌套链；显式 `undefined` 字段值与 `in` 缩窄 | [联合与空值 RFC](unions-null.md)、[ADR 0006](../../decisions/0006-bootstrap-readiness-language-and-stdlib.md) |
| 函数值、闭包与参数/模块装配（扩展） | 已确认（`S6B.3`/`S6B.6`/`S6B.7`） | 模块级 `const` 函数内读取与 `Globals`（`S6B.3`）；默认/剩余参数与解构/再导出（`S6B.6`）；`void` 匿名函数、闭包装箱捕获与循环变量作用域（`S6B.7`） | [函数与闭包 RFC](functions.md)、[Stage 6B 计划](../../plans/stage-6b.md) |
| 泛型表示（扩展） | 已确认（泛型接口与类型别名规划于 `S6B.4`） | 泛型接口与泛型别名单态化（`S6B.4`）；显式类型实参、默认类型参数与约束驱动操作 | [泛型 RFC](generics.md)、[Stage 6B 计划](../../plans/stage-6b.md) |
| 一元取负 `-x`、取余 `%` 与 32 位位运算 | 已计划（`S6B.2`） | `math.Mod` 与 `-0`/`NaN` 边界、ECMA-262 `ToInt32`/`ToUint32` 与移位掩码（`S6B.2`）；`bigint` 与定宽整数继续延后 | [ADR 0006](../../decisions/0006-bootstrap-readiness-language-and-stdlib.md)、[Stage 6B 计划](../../plans/stage-6b.md) |
| 模板插值与工程级 `@tynel/*` 标准库扩展 | 已计划（`S6B.6`、`S6B.8`–`S6B.12`） | 模板插值格式化边界（`S6B.6`）；`Map`/`Set` `SameValueZero`（`S6B.8`）；`StringBuilder`/UTF-8 换算（`S6B.9`）；`Bytes`/SHA-256/`fs` 二进制（`S6B.10`）；无反射 `JsonValue`（`S6B.11`）；stdin 与受控 `exec`（`S6B.12`） | [ADR 0006](../../decisions/0006-bootstrap-readiness-language-and-stdlib.md)、[Stage 6B 计划](../../plans/stage-6b.md) |
| 异步与 Promise | RFC 草案（规划于 `S8.1`–`S8.2`） | `Promise<T>` 语义；受控调度器；`async` / `await` 求值顺序；与 `@tynel/net` 及原生 I/O 的关系 | [异步与并发 RFC](async-concurrency.md)、[Stage 8 计划](../../plans/stage-8.md) |
| 内存管理与 GC（预览） | 已确认（Runtime ABI v2 解耦规划于 Stage 10） | ABI v1 已固定 GC 可见指针布局与退出状态；Stage 10 抽离 Runtime ABI v2 并解耦 Go 内部布局绑定 | [Runtime ABI v1](../../reference/runtime-abi.md)、[ADR 0007](../../decisions/0007-defer-bootstrap-and-language-completeness-roadmap.md) |
| 用户态并发 | RFC 草案（规划于 `S8.2`） | 结构化并发任务模型、取消与超时；不向公共语言面暴露 goroutine 或 channel | [异步与并发 RFC](async-concurrency.md)、[Stage 8 计划](../../plans/stage-8.md) |
| FFI 与 Native ABI | 部分定义（Stage 6B/7 保持 196 项绑定零破坏兼容） | `tynel-native-abi/1` 向后兼容增补；通用 C FFI 与跨语言生命周期待后续切片 | [Stage 7 综合验收](../../validation/stage-7-errors-and-syntax.md) |
| 高级类型演算与自有类型检查器 | 已计划（规划于 Stage 9） | 自有 Checker 下的交叉/`keyof`/索引访问/映射类型与泛型约束（Stage 9）；`bigint` 延后 | [ADR 0007](../../decisions/0007-defer-bootstrap-and-language-completeness-roadmap.md) |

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
