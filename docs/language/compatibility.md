# TypeScript 兼容性矩阵

> 文档版本：0.5
> 修订日期：2026-12-02
> 当前里程碑：Stage 7（错误模型与核心 TypeScript 语法补齐）已完成（`S7.0`–`S7.7`，NIR schema `5`，见 [Stage 7 综合验收报告](../validation/stage-7-errors-and-syntax.md)）；下一阶段为 **Stage 8（并发模型与通用生态标准库）**
> 语法基线：`microsoft/typescript-go` 标签 `typescript/v7.0.2`，提交 `2bd066d8…`  
> 关联文档：[语言宪章](../../LANGUAGE.md)、[长期路线图](../../ROADMAP.md)、[ADR 0006](../decisions/0006-bootstrap-readiness-language-and-stdlib.md)、[操作支持表](../reference/support.md)

## 1. 读法

本表分别记录语法、类型和运行时三层状态，避免把「Parser 能解析」误写成「语言已支持」。

| 列 | 取值 | 含义 |
| --- | --- | --- |
| 语法 | `tsgo` | 锁定前端能按 TypeScript 语法解析 |
| 语法 | `未验证` | 尚未逐项验证基线前端对该写法的处理 |
| 语法 | `—` | 不属于语法层，例如包解析或平台目标 |
| 类型 | `tsgo` | 当前由 TypeScript Checker 给出类型结论，Tynel 尚未定义独立规则 |
| 类型 | `Tynel` | Tynel 已定义类型或能力规则 |
| 类型 | `拒绝` | Tynel 在类型或能力层明确拒绝 |
| 类型 | `未定义` | 尚无 Tynel 规则，不能从实现推定 |
| 运行时 | `已验证` | 有原生运行证据 |
| 运行时 | `拒绝` | 编译期明确拒绝，不生成程序 |
| 运行时 | `未实现` | 没有原生表示或执行路径 |
| 运行时 | `未定义` | 语义尚未决定 |

类型列的 `拒绝` 表示 Tynel 在类型或能力层拒绝该类型构造；`tsgo` 表示类型检查本身由前端接受，阻塞发生在运行时或能力层。

状态词汇沿用[语言宪章](../../LANGUAGE.md)：

| 状态 | 含义 |
| --- | --- |
| `supported` | 语法、Tynel 类型规则和原生运行时语义均通过验收 |
| `syntax-only` | 能识别语法，尚不能生成可执行程序，也没有稳定拒绝路径 |
| `planned` | 已确定方向，尚未实现 |
| `rejected` | 当前明确拒绝，诊断稳定 |
| `deferred` | 技术方向未定，等待 RFC |
| `not-targeted` | 明确不属于当前语言目标 |

一个能力可以同时「当前 `rejected`」和「长期 `planned`」。`planned` 和 `deferred` 行如果当前不在子集内，编译器仍会拒绝；这两个状态描述长期方向，不表示今天可以编译。`rejected` 行表示当前有明确拒绝路径，长期方向可能是 `planned`、`deferred` 或 `not-targeted`。本表不使用「部分支持」；必须说明卡在哪一层、哪些写法不支持。

Stage 2 的[字符串 RFC](semantics/strings.md)、[对象与数组 RFC](semantics/objects-arrays.md)、[联合与空值 RFC](semantics/unions-null.md)、[函数 RFC](semantics/functions.md)、[泛型 RFC](semantics/generics.md)以及 [NIR schema 3 类型表设计](../design/nir-schema-3-types.md)已经确认。字符串最小闭环（字面量、拼接、`length`、严格相等和输出）已实现并有原生回归；索引、`slice`、模板插值和字符串方法仍未实现。对象第一个切片（必填属性、字面量、字段读取和引用身份）也已实现；S3.9 补上可选属性读取与省略字段对象字面量，显式 `undefined` 字段值、字段写入和结构性放宽仍拒绝。数组与元组第一个切片（字面量、索引、`length`、常量元组索引）已实现，数组方法、展开、赋值和身份比较仍拒绝。可空联合第一个切片（`T | null` / `T | undefined`、空值比较和前端缩窄）已实现；S3.1 补上 `??`，支持可空联合与非空具体类型的左侧、右侧惰性和单次求值；多成员联合和显式 `undefined` 字段值仍未实现。函数值第一个切片（无捕获箭头、顶层函数值、函数类型和间接调用）已实现；闭包捕获、块体箭头、`void` 箭头、函数表达式和函数值身份比较仍拒绝。泛型函数第一个切片（调用点推断与单态化）已实现；泛型接口、泛型别名、默认类型参数和约束驱动操作仍拒绝。S3.2 补上经典 `for` 循环，循环变量作用域、`break` / `continue` 和 `return` 均可生成原生程序；省略条件的写法仍拒绝。S3.3 补上尾部可选参数：省略或显式传 `undefined` 都生成联合值，函数体用 `??` 或空值比较处理；默认参数仍拒绝。S3.4 补上无捕获的块体箭头与匿名函数表达式；闭包捕获和 `void` 匿名函数仍拒绝。S3.5 补上 `?.` 的对象字段与 string/数组 `length`；S3.6 补上数组 `?.[]` 与下标惰性求值；S3.7 补上可空函数值的 `?.()`，实参只在非空分支求值，结果 `R | undefined`；S3.8 补上同质数组的 `for...of`，可迭代对象只求值一次；S3.9 补上可选属性读取与省略字段的对象字面量；S3.10 补上 `do...while`，循环体至少执行一次且 `continue` 先检查条件；S3.11 补上循环标签，带标签的 `break` / `continue` 可以跨层跳转；S3.12 补上独立语句与经典 `for` 更新中的 `+=` / `-=` / `*=` / `/=` 与 `++` / `--`；嵌套链、元组索引、字符串/元组迭代、显式 `undefined` 字段值和字段写入仍拒绝。Stage 4 落地 8 个内置标准库模块（`tynel-stdlib/1`），Stage 5 建立自主 Go Fork 工具链（`tynel-toolchain/1`、`44` 个测试包与源码行号映射），Stage 6（`64d12a9`）交付 `init` / `pkg` / `fmt` / `test`（`@tynel/test`，共 `9` 模块 `111` 项原生绑定）/ `doc` / `lsp` / `debug` / `profile` 与四目标分层交叉构建。面向编译器自举前置的 [ADR 0006](../decisions/0006-bootstrap-readiness-language-and-stdlib.md) 与 [Stage 6B 实施计划](../plans/stage-6b.md)（`S6B.0`–`S6B.13`）已定稿规划项标注；在对应工作包完成实现与运行时验收前，下表中的 `rejected` 与 `planned` 状态不发生改变。

## 2. 基线

| 项目 | 当前值 |
| --- | --- |
| 语法与诊断基线 | `typescript-go`，`typescript/v7.0.2`，提交 `2bd066d8…` |
| Go 工具链 | `tynel-toolchain/1`（锁定上游 `go1.27.3` + 受控 Fork 补丁集，零 `src/runtime` 补丁） |
| 原生目标 | `darwin/arm64`（Tier 1 实机运行验证）；`linux/arm64`、`linux/amd64`、`windows/amd64`（Tier 2 纯 Go `CGO_ENABLED=0` 交叉编译与格式验证） |
| 用户命令 | `version`、`init`、`pkg`、`fmt`、`check`、`test`、`doc`、`lsp`、`build`、`run`、`debug`、`profile` |
| 开发接口 | `dump`（`targets` / `toolchain` / `abi` / `natives` / `stdlib` / `facts` / `nir` / `graph` / `modules` / `init`）、`build-ir`、`toolchain` |

语法基线表示 Tynel 使用该版本的 TypeScript 语法和诊断，不等于承诺 TypeScript 7.0 的全部类型规则或 JavaScript 运行时行为。上游升级流程见[语言宪章](../../LANGUAGE.md)与[前端适配](../reference/frontend.md)。

## 3. 值与类型

| 能力 | 语法 | 类型 | 运行时 | 状态 | 说明与后续 |
| --- | --- | --- | --- | --- | --- |
| `number` | `tsgo` | `Tynel` | `已验证` | `supported` | binary64；负零、NaN、无穷和求值顺序有验证记录。见[比较语义](../reference/comparison.md) |
| `boolean` | `tsgo` | `Tynel` | `已验证` | `supported` | `true` / `false`，不做数字真假转换。见[03.01 验收](../validation/03-01-boolean.md) |
| `void` | `tsgo` | `Tynel` | `已验证` | `supported` | 只用于函数返回类型和调用语句。见[输出格式](../reference/output.md) |
| `type X = number` / `boolean` | `tsgo` | `Tynel` | `已验证` | `supported` | 非递归别名，只活在类型空间。见[类型别名](../reference/type-aliases.md) |
| `string`：字面量、`+` 拼接、`length`、`===` / `!==`、输出 | `tsgo` | `Tynel` | `已验证` | `supported` | UTF-16 code unit 语义；ASCII、中文、emoji 与空字符串有原生输出。见[字符串 RFC](semantics/strings.md) |
| `string`：索引、`slice`、模板插值、方法 | `tsgo` | `Tynel` | `拒绝` | `rejected` | `slice` / 字符串查找与码元已由 S4.2 `@tynel/text`（`S6B.9` 计划补 `split`/`join`/`replace`/`StringBuilder`/UTF-8 换算）提供函数形式；模板插值规划于 `S6B.6`；属性方法语法与 `s[i]` 仍拒绝 |
| 静态对象：必填属性、字面量、字段读取、引用相等 | `tsgo` | `Tynel` | `已验证` | `supported` | 静态形状布局；对象 `===` 比较引用身份；嵌套对象可用。见[对象与数组 RFC](semantics/objects-arrays.md) |
| 对象：可选属性读取与省略字段 | `tsgo` | `Tynel` | `已验证` | `supported` | `y?: T` 存储为 `T \| undefined`；`o.y` / `o?.y` 得到 `T \| undefined`；字面量可省略字段。显式 `undefined` 字段值、多成员可选类型仍拒绝 |
| 对象：字段写入、结构性放宽 | `tsgo` | `Tynel` | `拒绝` | `rejected` | 字段写入当前按 `cap.assign-target` 拒绝（规划于 `S6B.1`）；结构性放宽仍按 `cap.object-shape` 拒绝 |
| 递归对象与递归接口类型 | `tsgo` | `拒绝` | `拒绝` | `rejected` | 当前受 `depth > 16` 嵌套预算、内联 Facts 与后端 `s.building` 环检测拒绝；前端 `TypeTable` 与自引用具名结构体规划于 `S6B.4` |
| `interface`（对象形状） | `tsgo` | `Tynel` | `已验证` | `supported` | 接口展开成静态对象形状；非对象接口与递归形状当前仍拒绝 |
| 数组与元组：字面量、索引、`length`、常量索引 | `tsgo` | `Tynel` | `已验证` | `supported` | 同质数组与定长元组；索引越界按数据错误退出 6，元组越界在编译期拒绝。见[对象与数组 RFC](semantics/objects-arrays.md) |
| 数组：原位下标写入、方法、展开、身份比较 | `tsgo` | `Tynel` | `拒绝` | `rejected` | `xs[i] = v` 按 `cap.assign-target` 拒绝（规划于 `S6B.1`）；`xs.push(...)` 方法语法、`[...xs]` 与数组 `===` 仍拒绝；动态可变列表由 `@tynel/collections` 的 `List<T>` 提供 |
| 可空联合：`T \| null`、`T \| undefined` | `tsgo` | `Tynel` | `已验证` | `supported` | 空值比较、前端缩窄、`??`、`?.` 的对象字段/`length`、数组 `?.[]`、`?.()` 和可选属性；多成员联合仍未实现 |
| 多成员联合与判别联合 | `tsgo` | `Tynel` | `已验证` | `supported` | S6B.5 已实现多成员联合、判别联合、`typeof` 与 tag 字段缩窄；S7.5 补齐静态字符串键 `in` 缩窄 |
| 字面量类型 | `tsgo` | `Tynel` | `已验证` | `supported` | S6B.5 已实现字符串/数字/布尔字面量类型及联合缩窄 |
| `any` / `unknown` | `tsgo` | `拒绝` | `拒绝` | `rejected` | `cap.any`；不作为原生表示目标，继续严守零 `any` |
| `enum` | `tsgo` | `Tynel` | `已验证` | `supported` | S7.6 已实现确定性数字/字符串 `enum`（含 `switch` 穷尽与跨模块/命名空间读取）；`const enum`、计算成员与反向映射继续拒绝 |
| 泛型函数（单态化） | `tsgo` | `Tynel` | `已验证` | `supported` | 调用点从实参推断类型实参，为每组具体类型生成一个 `identity$tN` 实例；NIR 不保留类型参数。见[泛型 RFC](semantics/generics.md) |
| 泛型接口、泛型别名 | `tsgo` | `Tynel` | `已验证` | `supported` | S6B.4 已实现递归对象/接口与泛型接口、泛型类型别名；默认类型参数留待 Stage 9 |
| 约束驱动操作、条件类型、映射类型 | `tsgo` | `未定义` | `拒绝` | `rejected` | 约束由 TypeScript 检查，函数体仍受当前能力子集限制；条件/映射类型规划于 Stage 9 |
| `class`（基础与单继承） | `tsgo` | `Tynel` | `已验证` | `supported` | S7.3–S7.4 已实现 `class`、`constructor`、参数属性、实例/静态字段与方法、`private`/`protected`/`readonly`、`implements`、`extends` 单继承、`abstract`、`super`、静态虚表与 `instanceof`（含 `Error` 子类化）；泛型类、getter/setter、私有 `#field` 与未绑定方法逃逸继续拒绝 |
| 类型断言、`as`、`satisfies`、非空断言 | `tsgo` | `拒绝` | `拒绝` | `rejected` | `cap.type-escape`；保留诊断，不作为绕过检查的通道 |
| `bigint` | `tsgo` | `未定义` | `未实现` | `deferred` | 定宽整数与 `bigint` 尚未排期 |

## 4. 声明与函数

| 能力 | 语法 | 类型 | 运行时 | 状态 | 说明与后续 |
| --- | --- | --- | --- | --- | --- |
| 顶层具名函数声明 | `tsgo` | `Tynel` | `已验证` | `supported` | 不能占用固定入口名 `main`。见[能力白名单](../reference/capability.md) |
| 必填参数与返回值 | `tsgo` | `Tynel` | `已验证` | `supported` | 参数限 `number` / `boolean` / `string` / 静态对象 / 数组 / 元组 / 可空联合 / 函数类型，返回再加 `void` |
| 直接递归与相互递归 | `tsgo` | `Tynel` | `已验证` | `supported` | 见[递归与调用层](../reference/recursion.md) |
| 顶层 `const` | `tsgo` | `Tynel` | `已验证` | `supported` | 初始化表达式按源码顺序求值 |
| 块内 `const` / 带初值 `let` | `tsgo` | `Tynel` | `已验证` | `supported` | 块级作用域，同名遮蔽。见[声明与可变存储](../reference/mutability.md) |
| 模块级 `let` | `tsgo` | `拒绝` | `拒绝` | `rejected` | `cap.module-let`；模块变量捕获需单独设计 |
| 函数读取模块级 `const` | `tsgo` | `拒绝` | `拒绝` | `rejected` | `cap.module-const-in-function`（跨模块边界 `module.captured-variable`）；模块 `Globals` 表与函数内读取规划于 `S6B.3` |
| 尾部可选参数 | `tsgo` | `Tynel` | `已验证` | `supported` | 类型为 `T \| undefined`；省略或显式传 `undefined` 均可用，函数体按可空联合处理；泛型函数的可选参数仍拒绝 |
| 默认参数 | `tsgo` | `拒绝` | `拒绝` | `rejected` | `cap.unsupported-parameter`；规划于 `S6B.6` |
| 剩余参数 | `tsgo` | `未定义` | `未实现` | `planned` | `...args: T[]` 尾部剩余参数规划于 `S6B.6` |
| 箭头函数：无捕获、表达式体或块体、非 `void` | `tsgo` | `Tynel` | `已验证` | `supported` | 提升成合成具名函数，再作为函数值使用；块体按普通函数体降低。见[函数与闭包 RFC](semantics/functions.md) |
| 匿名函数表达式：无捕获、块体、非 `void` | `tsgo` | `Tynel` | `已验证` | `supported` | `function (x: number): number { ... }` 与块体箭头共用提升路径 |
| `void` 箭头、`void` 函数表达式 | `tsgo` | `拒绝` | `拒绝` | `rejected` | `cap.unsupported-syntax`；规划于 `S6B.7` |
| 函数类型与回调 | `tsgo` | `Tynel` | `已验证` | `supported` | 函数类型作为参数、返回值、局部值和三元式结果；间接调用按参数表核对实参 |
| 函数值 | `tsgo` | `Tynel` | `已验证` | `supported` | 顶层函数值、无捕获箭头和匿名函数表达式；函数值不能输出，也还没有身份比较 |
| 闭包、嵌套函数 | `tsgo` | `未定义` | `拒绝` | `rejected` | `cap.closure` / `cap.unsupported-syntax`；词法闭包捕获与装箱单元规划于 `S6B.7` |
| 函数重载 | `tsgo` | `Tynel` | `已验证` | `supported` | S7.6 已实现同文件函数与类方法重载签名 + 单一实现体与调用点返回拆箱 |
| 匿名函数声明与默认导出函数 | `tsgo` | `Tynel` | `已验证` | `supported` | S7.6 已实现 `export default` 匿名/具名函数、类与表达式默认导出 |
| `declare` / ambient 声明 | `tsgo` | `拒绝` | `拒绝` | `rejected` | `cap.unsupported-declaration` |
| 类声明 | `tsgo` | `Tynel` | `已验证` | `supported` | S7.3–S7.4 已实现（见第 3 节 `class` 行） |
| 命名空间与模块增强 | `tsgo` | `未定义` | `未实现` | `deferred` | 需要先确定模块与声明文件策略 |
| 装饰器 | `tsgo` | `未定义` | `未实现` | `deferred` | 仅在确定编译期或运行时语义后考虑 |

## 5. 表达式

| 能力 | 语法 | 类型 | 运行时 | 状态 | 说明与后续 |
| --- | --- | --- | --- | --- | --- |
| 数字、布尔字面量 | `tsgo` | `Tynel` | `已验证` | `supported` | 数字不做十进制重解析，NIR 保存位模式 |
| `+` `-` `*` `/` | `tsgo` | `Tynel` | `已验证` | `supported` | 两侧 `number`，保持求值顺序与 binary64 规则 |
| 一元 `-` / `+` | `tsgo` | `Tynel` | `已验证` | `supported` | 只接受数字字面量并折成位模式；变量取负见下表 |
| 变量取负 `-x` | `tsgo` | `拒绝` | `拒绝` | `rejected` | `cap.bad-unary`；一元变量取负与 `OpUnary` 规划于 `S6B.2` |
| 取余 `%`、位运算 | `tsgo` | `拒绝` | `拒绝` | `rejected` | `cap.bad-operator`；`%`、32 位位运算（`& \| ^ ~ << >> >>>`）及复合赋值规划于 `S6B.2` |
| `!` | `tsgo` | `Tynel` | `已验证` | `supported` | 操作数必须是 `boolean`；`!1` 拒绝 |
| `<` `<=` `>` `>=` | `tsgo` | `Tynel` | `已验证` | `supported` | 只接受两个 `number`；布尔没有原生顺序 |
| `===` `!==` | `tsgo` | `Tynel` | `已验证` | `supported` | 两侧同为 `number`、`boolean`、`string` 或同一对象形状；对象比较引用身份；可空联合可与 `null` / `undefined` 比较；数组和元组暂不支持 |
| `==` `!=` | `tsgo` | `拒绝` | `拒绝` | `rejected` | `cap.bad-operator`；有意不做隐式转换 |
| `&&` / `\|\|` | `tsgo` | `Tynel` | `已验证` | `supported` | 两侧 `boolean`，短路求值。见[短路求值](../reference/short-circuit.md) |
| `??`（空值合并） | `tsgo` | `Tynel` | `已验证` | `supported` | 左侧为 `T \| null` / `T \| undefined` 或非空具体类型，右侧可赋给 `T`；左侧只求值一次，右侧惰性。多成员联合左侧仍拒绝 |
| 可选链 `?.`：对象字段与 `length` | `tsgo` | `Tynel` | `已验证` | `supported` | 左侧必须是 `T \| null` / `T \| undefined`，结果 `T \| undefined`；左侧只求值一次，空值分支返回 `undefined` |
| 可选元素访问 `?.[]`：数组 | `tsgo` | `Tynel` | `已验证` | `supported` | `xs?.[i]`；左侧需可空联合，下标只在非空分支求值，结果 `T \| undefined` |
| 可选调用 `?.()`：可空函数值 | `tsgo` | `Tynel` | `已验证` | `supported` | `fn?.(args)`；被调用者需可空联合，实参只在非空分支求值，结果 `R \| undefined`；`void` 函数值仍拒绝 |
| 嵌套可选链、元组与字符串索引 | `tsgo` | `拒绝` | `拒绝` | `rejected` | `cap.unsupported-syntax` / `cap.bad-type`；多成员结果同样拒绝 |
| 三元式 `? :` | `tsgo` | `Tynel` | `已验证` | `supported` | 条件 `boolean`，两臂同为标量、同一对象形状、同一数组或同一元组；联合两臂仍未支持。见[三元式](../reference/ternary.md) |
| 字符串字面量与无插值模板 | `tsgo` | `Tynel` | `已验证` | `supported` | UTF-16 code unit 存储；模板字符串插值规划于 `S6B.6`；索引、切片和方法仍拒绝 |
| 对象字面量（静态形状） | `tsgo` | `Tynel` | `已验证` | `supported` | 必填属性、可选属性、字段读取与引用身份；显式 `undefined` 字段值与结构性放宽拒绝；字段写入规划于 `S6B.1` |
| 数组与元组字面量 | `tsgo` | `Tynel` | `已验证` | `supported` | 同质数组、定长元组；下标写入规划于 `S6B.1`；数组展开与空槽拒绝 |
| 属性访问与索引访问 | `tsgo` | `Tynel` | `已验证` | `supported` | 对象字段、`string.length`、数组 `length` 与数组/元组索引可用；字符串索引和其他属性仍拒绝 |
| 直接函数调用 | `tsgo` | `Tynel` | `已验证` | `supported` | 实参个数与类型必须匹配 |
| `new` 表达式 | `tsgo` | `Tynel` | `已验证` | `supported` | S7.1 支持 `new Error(...)` 及内置子类；S7.3–S7.4 支持用户 `class` 实例化 |
| JSX / TSX | `未验证` | `未定义` | `未实现` | `deferred` | 视未来应用方向决定，不作为语法兼容的默认优先项 |
| 赋值表达式 | `tsgo` | `拒绝` | `拒绝` | `rejected` | `cap.assignment-value`；赋值与复合赋值只作为独立语句或 `for` 更新 |
| 复合赋值与 `++` / `--`（独立语句 / `for` 更新） | `tsgo` | `Tynel` | `已验证` | `supported` | 支持局部 `let`、对象/类字段与数组元素目标，覆盖 `+=` `-=` `*=` `/=` `%=` 与位运算复合赋值 |
| 解构绑定与参数解构 | `tsgo` | `Tynel` | `已验证` | `supported` | S6B.6 已实现对象与定长元组解构绑定及参数解构；剩余解构属性 `...rest` 与动态数组解构继续拒绝 |
| rest / spread | `tsgo` | `Tynel` | `已验证` | `supported` | S6B.6 实现尾部剩余参数；S7.5 实现数组/元组展开 `[...xs]`、对象浅拷贝合并 `{...a, ...b}` 与调用点展开 `fn(...args)` |
| `typeof` / `in` / `instanceof` | `tsgo` | `Tynel` | `已验证` | `supported` | S6B.5 实现 `typeof` 缩窄；S7.4 实现 `instanceof` 运行时类型标签检查与缩窄；S7.5 实现静态字符串键 `"prop" in obj` 缩窄 |
| `eval` 与动态 `Function` | `tsgo` | `拒绝` | `拒绝` | `not-targeted` | `cap.forbidden-global`；不提供绕过检查的通道 |

## 6. 语句与控制流

| 能力 | 语法 | 类型 | 运行时 | 状态 | 说明与后续 |
| --- | --- | --- | --- | --- | --- |
| 语句块 | `tsgo` | `Tynel` | `已验证` | `supported` | 只在函数体或分支内出现 |
| 表达式语句 | `tsgo` | `Tynel` | `已验证` | `supported` | 调用保留副作用，裸值求值后丢弃 |
| `return` | `tsgo` | `Tynel` | `已验证` | `supported` | 有值函数的每条路径都要结束。见[返回路径](../reference/returns.md) |
| `if` / `else if` / `else` | `tsgo` | `Tynel` | `已验证` | `supported` | 条件 `boolean`，分支各自一个作用域 |
| `while` | `tsgo` | `Tynel` | `已验证` | `supported` | 条件每轮重新检查，可能零次执行 |
| `break` / `continue` | `tsgo` | `Tynel` | `已验证` | `supported` | 无标签作用于最近循环；带标签时由内向外查找同名循环标签 |
| 循环标签 | `tsgo` | `Tynel` | `已验证` | `supported` | `outer: while / do...while / for / for...of` 与带标签 `break` / `continue`；`continue` 执行目标循环的更新或条件；块标签与 `if` 标签报 `cap.unsupported-syntax` |
| 经典 `for` | `tsgo` | `Tynel` | `已验证` | `supported` | `for (let i = 0; cond; update)`；循环变量作用域、`break` / `continue` 和 `return` 可用；更新支持简单赋值、`+=` / `-=` / `*=` / `/=` 与 `++` / `--`；表达式初始化、`const` / `var` 和省略条件仍拒绝 |
| `for...of`：同质数组 | `tsgo` | `Tynel` | `已验证` | `supported` | `for (const x of xs)`；可迭代对象只求值一次，`const` / `let` 单变量、`break` / `continue` 和嵌套循环可用；字符串、元组、`var` 与解构仍拒绝 |
| `for...in` | `tsgo` | `未定义` | `未实现` | `deferred` | 依赖对象属性枚举语义 |
| `do...while` | `tsgo` | `Tynel` | `已验证` | `supported` | 循环体至少执行一次，条件每轮末尾重新求值；`continue` 先检查条件，`break` / `return` 跳过条件；模块级写法仍拒绝 |
| `switch` | `tsgo` | `Tynel` | `已验证` | `supported` | S6B.5 实现 `switch` 与判别联合穷尽检查；S7.6 扩展支持 `enum` 字面量穷尽；非空无终止穿透继续按 `cap.switch-fallthrough` 拒绝 |
| `try` / `catch` / `finally` / `throw` | `tsgo` | `Tynel` | `已验证` | `supported` | S7.1–S7.2 已实现 NIR schema `5` 受控栈展开、内置 `Error` 与自定义子类、`finally` 控制流穿透与未捕获异常退出码 `8`；见[错误模型 RFC](semantics/errors.md) |
| `async` / `await` | `tsgo` | `未定义` | `未实现` | `planned` | 规划于 Stage 8；依赖 `Promise<T>` 与结构化并发调度器 |
| 生成器与 `yield` | `tsgo` | `未定义` | `未实现` | `deferred` | 需要协程或状态机语义 |
| 顶层 `if`、顶层语句块 | `tsgo` | `拒绝` | `拒绝` | `rejected` | 模块体只接受声明、`const` 与表达式语句 |
| `debugger` | `tsgo` | `未定义` | `未实现` | `deferred` | 调试器阶段再决定 |
| `with` | `tsgo` | `拒绝` | `拒绝` | `not-targeted` | 不进入严格语义设计 |

## 7. 模块

| 能力 | 语法 | 类型 | 运行时 | 状态 | 说明与后续 |
| --- | --- | --- | --- | --- | --- |
| 命名导出 | `tsgo` | `Tynel` | `已验证` | `supported` | `export function` 与顶层 `export const` |
| 命名导入 | `tsgo` | `Tynel` | `已验证` | `supported` | 可重命名，绑定到导出声明的完整身份 |
| 副作用导入 | `tsgo` | `Tynel` | `已验证` | `supported` | 只建立依赖边，目标模块按初始化顺序执行 |
| `import type` | `tsgo` | `Tynel` | `已验证` | `supported` | 只进入类型边，不产生运行时值 |
| 显式相对 `.ts` 路径 | `tsgo` | `Tynel` | `已验证` | `supported` | 大小写精确，符号链接不越界。见[项目根与路径解析](../reference/project-paths.md) |
| 无环依赖图 | `tsgo` | `Tynel` | `已验证` | `supported` | 环按 `graph.cycle` 拒绝 |
| 模块初始化顺序 | `tsgo` | `Tynel` | `已验证` | `supported` | 按源码导入顺序深度优先，共享依赖只执行一次。见[初始化顺序](../reference/init-order.md) |
| 默认导入与默认导出 | `tsgo` | `Tynel` | `已验证` | `supported` | S7.6 已实现 `export default`（函数、类、表达式）、`import Foo from`、混合导入与 `export { default as Foo } from` |
| 命名空间导入 | `tsgo` | `Tynel` | `已验证` | `supported` | S6B.6 已实现 `import * as ns from`（含标准库命名空间）；S7.6 扩展支持 `ns.Enum.Member` |
| 再导出 `export ... from` / `export * from` | `tsgo` | `Tynel` | `已验证` | `supported` | S6B.6 实现具名再导出；S7.6 实现 `export * from` 传递展开、显式导出覆盖与冲突导出检测（`module.duplicate-export`） |
| 动态 `import()` | `tsgo` | `未定义` | `未实现` | `deferred` | 涉及代码分割与运行时模块加载，长期再评估 |
| 本地包与归档包（`tynel.json` / `tynel.lock`） | `tsgo` | `Tynel` | `已验证` | `supported` | Stage 6 `S6.1` 已实现本地 `path` / `archive` 依赖解析、semver 约束与 SHA-256 锁文件校验，见 [S6.1 验收](../validation/s6-01-manifest-pkg-lock.md) |
| 未声明裸模块说明符 | `tsgo` | `拒绝` | `拒绝` | `rejected` | 未在 `tynel.json` 声明或 `@tynel/*` 之外的裸说明符按 `project.bare-module` 拒绝 |
| npm 包解析 | `—` | `未定义` | `未实现` | `not-targeted` | 见[路线图](../../ROADMAP.md)第 10 节，不作为近期目标 |
| JSON 模块 | `tsgo` | `未定义` | `未实现` | `not-targeted` | 不在当前语言目标内 |
| `import.meta` | `tsgo` | `未定义` | `未实现` | `deferred` | 需要模块运行时元数据 |
| CommonJS `require` | `—` | `未定义` | `未实现` | `not-targeted` | 不承诺 Node 模块语义 |

## 8. 标准库与运行时

| 能力 | 语法 | 类型 | 运行时 | 状态 | 说明与后续 |
| --- | --- | --- | --- | --- | --- |
| `console.log`（一个 `number` 或 `boolean` 参数） | `tsgo` | `Tynel` | `已验证` | `supported` | 恰好一个参数，核对内置 `console` 来源。见[能力白名单](../reference/capability.md) |
| 全局 `isFinite`、`NaN`、`Infinity` 等 | `tsgo` | `拒绝` | `拒绝` | `rejected` | `cap.unknown-callee` / `cap.unknown-name` |
| 全局 `Math` 与内置对象 | `tsgo` | `拒绝` | `拒绝` | `rejected` | `cap.unknown-callee`；数学能力改由 `@tynel/math` 命名导入提供 |
| Node.js API | `—` | `未定义` | `未实现` | `not-targeted` | 不承诺 Node 兼容 |
| `@tynel/math` 标准库 | `tsgo` | `Tynel` | `已验证` | `supported` | S4.1 已实现 `8` 个 binary64 常量与 `22` 个数学函数（命名与重命名导入，ECMA-262 `round`/`pow` 边界）；原生函数暂不直接作函数值，见 [S4.1 验收](../validation/s4-01-math-module.md) |
| `@tynel/text` 标准库 | `tsgo` | `Tynel` | `已验证` | `supported` | S4.2 已实现 `21` 个定长 UTF-16 纯文本函数（`slice` / `substring` / `indexOf` / `lastIndexOf` / 前后缀 / `trim` / 码元 / `repeat`），保留孤立代理项、`NaN` 与空白边界；数字解析格式化、`split`/`join`/`replace`、`StringBuilder` 与 UTF-8/UTF-16 换算规划于 `S6B.9`；方法与 `s[i]` 保持拒绝，见 [S4.2 验收](../validation/s4-02-text-module.md) |
| `@tynel/process` 与 `@tynel/io` | `tsgo` | `Tynel` | `已验证` | `supported` | S4.3 已实现 `argCount` / `argAt` / `exit` 与 `writeStdout*` / `writeStderr*`（`process` / `io` 副作用、退出码 `6` 校验与 `tynel run -- <args...>` 透传）；stdin 读取、`args()`、环境变量与受控子进程 `exec` 规划于 `S6B.12`，见 [S4.3 验收](../validation/s4-03-process-io-modules.md) |
| `@tynel/collections` 基础切片 | `tsgo` | `Tynel` | `已验证` | `supported` | S4.4 已实现受控不变品牌 `List<T>`（`TypeOnly` 类型导入，支持 `===` / `!==` 引用身份）与 `17` 个多态集合/数组函数；`Map<K, V>`、`Set<T>`、回调排序 `listSort`/`arraySort` 与 `listReverse`/`listSlice` 规划于 `S6B.8`，方法语法与未确定泛型 `listNew()` 保持 `rejected`，见 [S4.4 验收](../validation/s4-04-collections-module.md) |
| `@tynel/path` 与 `@tynel/fs` | `tsgo` | `Tynel` | `已验证` | `supported` | S4.5 已实现 POSIX 纯词法 `@tynel/path`（`12` 个路径函数）和无异常同步 `@tynel/fs`（`13` 个文件/目录函数，失败返回扁平 `ok: false` 不触发退出 `6`），S6.7 完成四目标错误分类拆分；二进制 `readBytesFile`/`writeBytesFile`、`realpath`、`symlinkTarget` 与 `makeTempDir` 规划于 `S6B.10`，见 [S4.5 验收](../validation/s4-05-path-fs-modules.md) |
| `@tynel/time` 基础切片 | `tsgo` | `Tynel` | `已验证` | `supported` | S4.6 已实现毫秒单位常量（`MILLISECOND`..`DAY`）、`TypeOnly` 接口 `UtcDateTime` / `TimeResult<T>`、`5` 个 `clock` 原语与 `4` 个纯 UTC 历法/RFC 3339 解析格式化函数（越界与非法日期返回 `ok: false`）；本地时区与异步定时器仍 `planned`，全局 `Date.now()` 保持 `rejected`，见 [S4.6 验收](../validation/s4-06-time-stdlib-release.md) |
| `@tynel/test` 原生断言模块 | `tsgo` | `Tynel` | `已验证` | `supported` | S6.3 已实现第 `9` 个内置标准库模块（`assert`、`assertEqual`、`assertNotEqual`、`assertApprox`、`fail` 等 `10` 项绑定，`runtime/testrt` 失败退出码 `7`），见 [S6.3 验收](../validation/s6-03-test-runner.md) |
| `@tynel/bytes` 与 `@tynel/crypto` | `—` | `未定义` | `未实现` | `planned` | 规划于 `S6B.10`（不变品牌 `Bytes` 字节缓冲与 `sha256Hex` / `sha256Bytes`） |
| `@tynel/json` | `—` | `未定义` | `未实现` | `planned` | 规划于 `S6B.11`（基于判别联合 `JsonValue` 与 `Map`/`List` 的零反射严格 JSON 解析与确定性序列化） |
| 其余 `@tynel/*` 标准库 | `—` | `未定义` | `未实现` | `planned` | 后续切片（如 `@tynel/net`）；未知 `@tynel/*` 按源码错误拒绝 |
| 语言级异常 | `tsgo` | `Tynel` | `已验证` | `supported` | S7.1–S7.2 已实现受控 `Error` 与 `try`/`catch`/`finally`/`throw`（退出码 `8`），并与 `tynel-stdlib/1` 扁平 `*Result<T>` 零破坏共存 |
| Promise 与异步调度 | `tsgo` | `未定义` | `未定义` | `deferred` | 不在 Stage 6B 范围，需要事件循环或调度器契约 |
| 用户态并发 | `—` | `未定义` | `未定义` | `deferred` | 不在 Stage 6B 范围，公共语义待 RFC |
| GC 与内存管理 | `—` | `未定义` | `已验证` | `supported` | ABI v1 预览借用 Go GC；对象/字符串/数组指针保持 GC 可见，隐藏指针被禁止；S6.7 验证全部 `runtime/...` 四目标零 cgo 编译。长期独立 GC 仍是 `deferred`。见[Runtime ABI v1](../reference/runtime-abi.md) |
| Runtime ABI | `—` | `未定义` | `已验证` | `supported` | `tynel dump abi` 与构建记录 `runtimeABI` 固定 `tynel-runtime-abi/1`；`darwin/arm64` 为 Tier 1，其余三目标为 Tier 2 交叉编译验证 |
| Native ABI v1（基础）与 FFI | `—` | `Tynel` | `已验证` | `supported` | 固定 `tynel-native-abi/1`（S6.3 后累计 `111` 项绑定：Stage 4 `101` 项 + `test 10` 项，见 `tynel dump natives`）；Stage 6B 将向后兼容纯增补新绑定；通用 C FFI / 跨语言生命周期仍 `deferred` |
| 标准库版本与发行校验 | `—` | `Tynel` | `已验证` | `supported` | 固定 `tynel-stdlib/1`（`9` 个内置模块，`tynel dump stdlib` 输出黄金清单快照），`release.json` v3 与 `build.Identity` v4 强制校验 `stdlib` / `nativeABI` / `runtimeABI` 摘要 |

## 9. 工具与平台

| 能力 | 状态 | 说明 |
| --- | --- | --- |
| `version` / `check` / `build` / `run` | `supported` | 命令契约见[命令行参考](../reference/cli.md) |
| `init` / `pkg lock\|verify\|list\|cache` | `supported` | `tynel.json` 与 `tynel.lock` schema v1，内容寻址缓存 `.work/pkg/`，见 [S6.1 验收](../validation/s6-01-manifest-pkg-lock.md) |
| `fmt` | `supported` | 确定性 2 空格格式化、`--check` / `--diff` / `--stdin` 与原子替换，见 [S6.2 验收](../validation/s6-02-formatter.md) |
| `test` | `supported` | `*.test.ts` 发现、子进程隔离与 `@tynel/test` 断言，见 [S6.3 验收](../validation/s6-03-test-runner.md) |
| `doc` | `supported` | 从 `frontend.Facts` + JSDoc + 标准库契约生成确定性 Markdown/JSON 文档，见 [S6.4 验收](../validation/s6-04-docgen.md) |
| `lsp` | `supported` | 常驻前端会话与 LSP 3.17（Hover / 跳转 / 引用 / 补全 / 重命名 / 格式化），见 [S6.5 验收](../validation/s6-05-lsp.md) |
| `--debug` / `--profile`、`debug` / `profile` | `supported` | 零 `src/runtime` 补丁的 DWARF 符号还原（含 `dap`）与 `.pprof` 热点归因，见 [S6.6 验收](../validation/s6-06-debug-profile.md) |
| `dump targets` / `toolchain` / `abi` / `natives` / `stdlib` / `facts` / `nir` / `graph` / `modules` / `init` | `supported` | 开发调试与单一真相源检查接口，见[开发者工具链参考](../reference/tooling.md)与[分层目标参考](../reference/targets.md) |
| `build-ir` 与 NIR 回放 | `supported` | 见[NIR 到机器码](../reference/bridge.md) |
| 构建身份（v4）与构建事务 | `supported` | 见[构建身份](../reference/build-identity.md)、[构建事务](../reference/build-transactions.md) |
| `darwin/arm64` | `supported` | Tier 1（`compile-and-run-verified`）：编译与实机运行双验证 |
| `linux/arm64`、`linux/amd64`、`windows/amd64` | `planned` | S6.7 已达到 Tier 2（`cross-compile-verified`）：支持 `tynel build --target` 纯 Go `CGO_ENABLED=0` 交叉编译与 ELF / PE32+ / 零 cgo 校验；因未在目标机实机运行，按宪章规则仍标为 `planned`，`tynel run --target` 按 `target.not-host-runnable` 拒绝，见[分层目标参考](../reference/targets.md) |

## 10. 维护规则

1. 能力状态变化时，同时更新本表、[操作支持表](../reference/support.md)与相关验证记录。
2. 新增 `supported` 行必须有正向、负向、边界和组合用例，不能只凭 Parser 通过。
3. 新增 `rejected` 行必须给出稳定错误码；没有稳定诊断的写法标为 `deferred` 或 `planned`，不能写成 `rejected`。
4. 升级 TypeScript 或 Go 基线后，先运行语法与诊断回归，再修改本表。
5. 本表记录当前状态，不替代[长期路线图](../../ROADMAP.md)的阶段计划；路线图调整不自动改变本表状态。
