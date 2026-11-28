# 操作支持表

这张表描述当前已实现的支持范围，起点是 `mvp/06-compiler-mvp`（Tynel Language Preview 0），并包含 Stage 2 已经落地的字符串最小闭环、静态对象、数组/元组、可空联合、函数值、泛型函数第一个切片、Runtime ABI v1 布局快照，Stage 3 的空值合并 `??`、经典 `for` 循环、`for...of` 数组迭代、`do...while`、循环标签、复合赋值与自增自减、尾部可选参数、块体匿名函数、可选链 `?.`、可选元素访问 `?.[]`、可选调用 `?.()` 与可选属性，Stage 4 的 8 个标准库模块，Stage 5 的自主 Go Fork 工具链（`tynel-toolchain/1`）与真实源码行号映射，以及 Stage 6（`64d12a9`）交付的 `init` / `pkg` / `fmt` / `test`（`@tynel/test`，`9` 模块共 `111` 项原生绑定）/ `doc` / `lsp` / `debug` / `profile` 与四目标分层交叉构建。长期方向、三层兼容状态与 Stage 6B 规划见[语言宪章](../../LANGUAGE.md)、[TypeScript 兼容性矩阵](../language/compatibility.md)与 [Stage 6B 实施计划](../plans/stage-6b.md)。`支持` 表示有源码夹具和验证记录；`拒绝` 表示能力检查或 TypeScript 会明确报错；`计划` 表示尚未实现，不能靠推测当成可用。完整能力矩阵见[06.07 验收记录](../validation/06-07-mvp.md)，命令入口见[命令行参考](cli.md)。

## 值

| 操作 | 状态 | 说明 |
| --- | --- | --- |
| `number` | 支持 | 双精度浮点，字面量在 NIR 里是 64 位位模式 |
| `boolean` | 支持 | `true` / `false`，输出拼写与 TypeScript 一致 |
| `void` | 支持 | 只用于函数结果和 `return` |
| `string` | 部分支持 | 字面量、无插值模板、`+` 拼接、`===` / `!==`、`length` 和 `console.log` 可用；模板插值规划于 `S6B.6`；索引、属性方法和 `s[i]` 仍拒绝（函数式处理由 `@tynel/text` 提供）。语义见[字符串 RFC](../language/semantics/strings.md) |
| 静态对象 | 部分支持 | 必填属性、对象字面量、字段读取和引用身份可用；可选属性读取与省略字段的字面量可用；字段写入规划于 `S6B.1`，递归对象与接口规划于 `S6B.4`；显式 `undefined` 字段值、对象输出和结构性放宽仍拒绝。见[对象与数组 RFC](../language/semantics/objects-arrays.md) |
| 数组 | 部分支持 | 同质数组字面量、索引读取、`length`、参数/返回值/局部值可用，索引越界按数据错误退出 6；`@tynel/collections` 提供复制语义函数；原位下标写入 `xs[i] = v` 规划于 `S6B.1`，数组方法、展开与数组 `===` 仍拒绝 |
| `List<T>`（`@tynel/collections`） | 部分支持 | 通过 `@tynel/collections` 导出的可变引用列表 `List<T>`，支持 `listNew` / `listWithCapacity` / `listFromArray` / `listPush` / `listPop` / `listGet` / `listSet` / `listLen` / `listCap` / `listClear` / `listToArray` 与 `===` / `!==` 引用身份比较；强制 `import type`，伪造结构、`list.push()` 方法语法与未定类型空调用仍拒绝 |
| 元组 | 部分支持 | 定长字面量与编译期整数索引可用；空元组、变量索引和越界拒绝。见[对象与数组 RFC](../language/semantics/objects-arrays.md) |
| 可空联合 | 部分支持 | `T \| null` / `T \| undefined` 的赋值、参数、返回值、空值比较、`??` 以及单层 `?.` / `?.[]` / `?.()` 可用；多成员联合、判别联合与字面量类型规划于 `S6B.5`。见[联合与空值 RFC](../language/semantics/unions-null.md) |
| 函数值 | 部分支持 | 顶层函数值、无捕获箭头（表达式体或块体）、匿名函数表达式、函数类型参数/返回值和间接调用可用；`void` 匿名函数与词法闭包捕获规划于 `S6B.7`；命名嵌套函数仍拒绝。见[函数与闭包 RFC](../language/semantics/functions.md) |
| `any`、`unknown` | 拒绝 | `cap.any` |
| 多成员联合、判别联合与字面量类型 | 拒绝 | 可空联合之外；三元式两臂不同、`number \| string` 等声明目前报 `cap.bad-type`（字面量类型与判别联合规划于 `S6B.5`） |

## 声明与调用

| 操作 | 状态 | 说明 |
| --- | --- | --- |
| 顶层函数声明 | 支持 | 直接调用，按函数名绑定；不能占用固定入口名 `main` |
| 参数 | 部分支持 | `number`、`boolean`、`string`、静态对象、同质数组、定长元组、可空联合或函数类型；尾部可选参数类型为 `T \| undefined`，省略或显式传 `undefined` 可用；默认参数、尾部剩余参数与基础参数解构规划于 `S6B.6` |
| 顶层 `const` | 支持 | 初始化表达式按源码顺序求值 |
| 块内 `const` | 支持 | 只在当前块可见，同名遮蔽外层 |
| 块内 `let` | 支持 | 必须带初始值；可读、可遮蔽，可变 `let` 可赋值 |
| `type X = number` / `boolean` | 支持 | 非递归别名，只活在类型空间 |
| `import type` | 支持 | 只带类型名字，不产生运行时值 |
| 命名导出 | 支持 | `export function` 和顶层 `export const` |
| 值导入 `import { x }` | 支持 | 可重命名；跨模块绑定到导出声明的完整身份 |
| 默认导入、命名空间导入、再导出 | 拒绝 | 能力检查或 TypeScript 诊断；命名空间导入 `import * as` 与 `export ... from` 规划于 `S6B.6` |
| 函数读取模块级 `const` | 拒绝 | `cap.module-const-in-function`（跨模块边界 `module.captured-variable`）；模块 `Globals` 表与函数内读取规划于 `S6B.3` |
| 对象形状的 `interface` | 支持 | 展开成静态对象属性；非对象接口仍按 `cap.interface` 拒绝；递归接口规划于 `S6B.4` |
| 数组与元组别名 | 支持 | `type Nums = number[]`、`type Pair = [number, string]` |
| 可空联合别名 | 部分支持 | `type Maybe = number \| null`；多成员与判别联合别名规划于 `S6B.5` |
| 函数类型别名 | 部分支持 | `type Unary = (x: number) => number`；函数类型里的可选参数和不可执行成员仍拒绝 |
| 泛型函数 | 部分支持 | `function identity<T>(value: T): T`；调用点推断类型实参并单态化成 `identity$t1` 这样的实例；泛型接口与泛型别名规划于 `S6B.4`，默认类型参数与约束驱动操作暂留后续 |
| 泛型接口与泛型类型别名 | 拒绝 | `cap.unsupported-syntax`；规划于 `S6B.4` |
| Runtime ABI v1 | 部分支持 | `tynel dump abi` 输出布局快照；构建记录写 `runtimeABI`；GC 可见指针、退出状态和跨模块布局有回归。见[Runtime ABI v1](runtime-abi.md) |
| Native ABI v1 与 `@tynel/math` | 部分支持 | `tynel dump natives` 输出 `tynel-native-abi/1`；`@tynel/math` 导出 8 个 binary64 常量与 22 个一元/二元数学函数（命名与重命名导入），可在顶层、函数与泛型函数中使用；未知 `@tynel/*` 报源码错误，原生函数直接作函数值、命名空间/默认导入及全局 `Math.*` 仍拒绝 |
| `@tynel/text` | 部分支持 | 导出 21 个定长纯 UTF-16 文本函数（`slice`、`sliceFrom`、`substring`、`substringFrom`、`indexOf`、`indexOfFrom`、`lastIndexOf`、`lastIndexOfFrom`、`includes`、`includesFrom`、`startsWith`、`startsWithAt`、`endsWith`、`endsWithAt`、`trim`、`trimStart`、`trimEnd`、`charAt`、`charCodeAt`、`fromCharCode`、`repeat`），保留孤立代理项与 ECMA-262 边界；`repeat` 负次数或 `+Inf` 按数据错误退出 `6`；数字解析格式化、`split`/`join`/`replace`、`StringBuilder` 与 UTF-8/UTF-16 换算规划于 `S6B.9`；属性方法与 `s[i]` 仍拒绝 |
| `@tynel/process` 与 `@tynel/io` | 部分支持 | `@tynel/process` 导出 `argCount()`、`argAt(index)`、`exit(code): void`；`@tynel/io` 导出 `writeStdout` / `writeStdoutLine` / `writeStderr` / `writeStderrLine`；`tynel run` 支持 `-- <args...>` 透传；`readStdinAll`/`readStdinLine`、`args()`、环境变量与受控 `exec` 规划于 `S6B.12` |
| `@tynel/collections` | 部分支持 | 导出 `TypeOnly` 不变品牌类型 `List<T>` 与 17 个多态集合/数组函数，支持标量/字符串/对象/可选对象/元组/可空联合/函数值/嵌套 `List` 与在用户泛型函数中实例化；`Map<K, V>`、`Set<T>`、回调排序 `listSort`/`arraySort` 与 `listReverse`/`listSlice` 规划于 `S6B.8` |
| `@tynel/path` 与 `@tynel/fs` | 部分支持 | `@tynel/path` 导出 POSIX 常量与 `12` 个纯词法路径函数；`@tynel/fs` 导出 `FsStatus` / `FsStat` / `FsResult<T>` 与 `13` 个无异常同步文件/目录函数；二进制 `readBytesFile`/`writeBytesFile`、`realpath`、`symlinkTarget` 与 `makeTempDir` 规划于 `S6B.10` |
| `@tynel/time`、`@tynel/test` 与 `tynel-stdlib/1` | 部分支持 | `@tynel/time` 提供毫秒常量、`5` 个 `clock` 函数与 `4` 个纯 UTC 历法/ISO-8601 函数；Stage 6 `S6.3` 新增第 9 个模块 `@tynel/test`（`10` 项断言绑定，`tynel-native-abi/1` 累计 `111` 项绑定）；`tynel dump stdlib` 输出标准库清单并纳入 `release.json` v3 校验；本地时区、异步定时器与全局 `Date.now()` 仍未开放/拒绝 |
| `@tynel/bytes` 与 `@tynel/crypto` | 计划 | 不变品牌 `Bytes` 字节缓冲与 `sha256Hex` / `sha256Bytes` 规划于 `S6B.10` |
| `@tynel/json` | 计划 | 基于判别联合 `JsonValue` 与 `Map`/`List` 的零反射严格 JSON 解析与确定性序列化规划于 `S6B.11` |
| 多成员联合、`any` 别名 | 拒绝 | `cap.bad-type` / `cap.any`（多成员联合规划于 `S6B.5`） |
| 模块级 `let` | 拒绝 | `cap.module-let`，模块体只接受 `const` |
| 局部 `var` | 拒绝 | `cap.unsupported-syntax` |
| 直接与间接函数调用 | 支持 | 直接调用按函数名绑定；函数值调用按函数类型核对实参；实参个数与类型必须匹配 |
| 递归 | 支持 | 直接递归与相互递归，调用层各自持有参数和局部值 |
| 闭包捕获、嵌套函数 | 拒绝 | `cap.closure` / `cap.unsupported-syntax`；词法闭包捕获与 `void` 匿名函数规划于 `S6B.7` |

## 表达式

| 操作 | 状态 | 说明 |
| --- | --- | --- |
| 数字、布尔字面量 | 支持 | 数字不做十进制重解析 |
| 标识符 | 支持 | 必须指向本文件里的声明 |
| `+` `-` `*` `/` | 支持 | `+` 接受两个 `number` 或两个 `string`；其余只接受两个 `number` |
| 一元 `-` `+` | 部分支持 | 只接受数字字面量并折成位模式；变量取负 `-x` 与按位取反 `~x` 目前报 `cap.bad-unary` / `cap.bad-operator`（规划于 `S6B.2`） |
| 取余 `%`、32 位位运算 | 拒绝 | `cap.bad-operator`；`%`、`&` `\|` `^` `~` `<<` `>>` `>>>` 规划于 `S6B.2` |
| `!` | 支持 | 操作数必须是 `boolean` |
| `<` `<=` `>` `>=` | 支持 | 两个 `number` |
| `===` `!==` | 支持 | 两侧同为 `number`、`boolean`、`string`、同一对象形状或同元素 `List<T>`；对象与 `List<T>` 按引用身份；可空联合可与 `null` / `undefined` 比较；数组和元组暂不支持 |
| `==` `!=` | 拒绝 | `cap.bad-operator`，不做隐式转换 |
| `&&` `\|\|` | 支持 | 两侧 `boolean`，短路求值，结果绑定到临时值 |
| `? :` | 支持 | 条件 `boolean`，两臂同为标量、同一对象形状、同一数组或同一元组；联合两臂仍未支持 |
| 字符串拼接 | 支持 | 两个 `string` 的 `+`；`"a" + 1` 按 `cap.bad-type` 拒绝 |
| `s.length` | 支持 | 结果按 UTF-16 code unit 计数 |
| 对象字面量与字段读取 | 支持 | 静态形状、必填属性；嵌套对象可以读取 |
| 数组字面量、索引与 `length` | 支持 | 同质数组；索引运行时检查整数性和边界，越界退出 6 |
| 元组字面量与常量索引 | 支持 | 位置类型固定；变量索引、空元组和越界拒绝 |
| 数组方法、展开、赋值 | 拒绝 | `cap.unknown-callee` / `cap.unsupported-syntax` / `cap.assign-target`；原位下标写入 `xs[i] = v` 规划于 `S6B.1` |
| 空值比较与缩窄 | 支持 | `x !== null` / `x === undefined`；分支内成员读取按前端缩窄类型拆箱 |
| 箭头函数 | 部分支持 | 无捕获、表达式体或块体、非 `void`；捕获按 `cap.closure` 拒绝，`void` 按 `cap.unsupported-syntax` 拒绝（规划于 `S6B.7`） |
| 匿名函数表达式 | 部分支持 | `function (x: number): number { ... }`，无捕获、块体、非 `void`；捕获按 `cap.closure` 拒绝，`void` 与闭包规划于 `S6B.7` |
| 函数类型与间接调用 | 支持 | `(x: number) => number` 作为参数、返回值和局部值；调用按函数类型核对实参 |
| `??` | 支持 | 左侧是可空联合或非空具体类型，右侧可赋给可执行成员；左侧只求值一次，右侧惰性。多成员联合左侧仍拒绝 |
| 可选链 `?.` | 部分支持 | `obj?.field`、`s?.length`、`arr?.length` 可用；左侧需可空联合，结果 `T \| undefined`。嵌套链和多成员结果仍拒绝 |
| 可选元素访问 `?.[]` | 部分支持 | 数组 `xs?.[i]` 可用；左侧需可空联合，下标惰性求值，结果 `T \| undefined`。元组和字符串索引仍拒绝 |
| 可选调用 `?.()` | 部分支持 | 可空函数值 `fn?.(args)` 可用；实参只在非空分支求值，结果 `R \| undefined`。`void` 函数值、非联合左侧和多成员结果仍拒绝 |
| 可选属性 | 部分支持 | `y?: T` 存储为 `T \| undefined`；`o.y` / `o?.y` 得到 `T \| undefined`，对象字面量可以省略字段。显式 `undefined` 字段值、字段写入和多成员可选类型仍拒绝 |
| 字段写入 | 拒绝 | `cap.assign-target`；规划于 `S6B.1` |
| 模板字符串插值、字符串方法 | 拒绝 | `cap.unsupported-syntax` / `cap.unknown-callee`；模板字符串插值规划于 `S6B.6` |
| 赋值表达式 | 拒绝 | `cap.assignment-value`，赋值只能作为独立语句 |

## 语句

| 操作 | 状态 | 说明 |
| --- | --- | --- |
| `return` | 支持 | 有值函数的每条路径都要结束 |
| `if` / `else if` / `else` | 支持 | 条件 `boolean`，分支各自一个作用域 |
| 语句块 | 支持 | 只在 `if` 或函数体里出现 |
| `const` 声明 | 支持 | 一次声明一个值 |
| `let` 声明 | 支持 | 必须带初始值；块内可遮蔽 |
| 简单赋值 `x = value;` | 支持 | 目标必须是可变的 `let`，右值先求值再写入 |
| 复合赋值、自增自减 | 部分支持 | 独立语句与经典 `for` 更新支持 `+=`、`-=`、`*=`、`/=`（`+=` 支持两 `number` 或两 `string`）与 `++` / `--`（`number` 可变 `let`）；值位置、字段/元素目标及 `%=` 等其他复合赋值仍按 `cap.assignment-value` / `cap.inc-dec` / `cap.assign-target` / `cap.compound-assignment` 拒绝 |
| 表达式语句 | 支持 | 调用保留副作用；裸值求值后丢弃 |
| `console.log(x)` | 支持 | 一个参数，`number`、`boolean` 或 `string` |
| `while` | 支持 | 条件每轮重新检查，循环可能零次执行 |
| `do...while` | 支持 | 循环体至少执行一次，条件每轮末尾重新检查；`continue` 先检查条件再决定是否进入下一轮 |
| 循环标签 | 部分支持 | `outer: while`、`do...while`、`for`、`for...of` 与带标签 `break` / `continue` 可用；块标签和 `if` 标签拒绝 |
| `break`、`continue` | 支持 | 无标签作用于最近循环；带标签时由内向外查找同名循环标签 |
| 经典 `for` | 部分支持 | `for (let i = 0; cond; update)` 可用；初始化必须是单个 `let`，条件必填，更新支持简单赋值、`+=` / `-=` / `*=` / `/=` 与 `++` / `--`；`break` / `continue` 和循环变量作用域可用。表达式初始化、`const` / `var`、一次多个声明和省略条件仍拒绝 |
| `for...of` | 部分支持 | 同质数组 `for (const x of xs)` 可用；`const` / `let` 单变量、元素类型匹配、`break` / `continue` 和嵌套循环可用。字符串、元组、`var`、解构和 `for...in` 仍拒绝 |
| `switch` | 拒绝 | `cap.unsupported-syntax`；与判别联合及类型收窄一起规划于 `S6B.5` |
| `try`、`throw` | 拒绝 | `cap.unsupported-syntax`；Stage 6B 继续采用无异常 `*Result<T>` |
| 顶层 `if` / 顶层语句块 | 拒绝 | 模块体只接受声明、`const` 和表达式语句 |

## 运行与构建

| 操作 | 状态 | 说明 |
| --- | --- | --- |
| `tynel version` | 支持 | 程序、目标平台、Go 与 TypeScript 前端身份 |
| `tynel init` / `tynel pkg` | 支持 | `tynel.json` / `tynel.lock` v1 初始化、锁文件生成、完整性校验与 `.work/pkg/` 缓存 |
| `tynel fmt` | 支持 | 确定性 2 空格格式化、`--check` / `--diff` / `--stdin` 与原子替换 |
| `tynel check` | 支持 | 类型检查 + 能力检查；入口按项目根或 `tynel.json` 解析 |
| `tynel test` | 支持 | 发现并原生编译隔离运行 `*.test.ts` 用例，配合 `@tynel/test` |
| `tynel doc` | 支持 | 从 `frontend.Facts` + JSDoc + 标准库契约输出 Markdown/JSON API 文档 |
| `tynel lsp` | 支持 | 常驻 stdio LSP 3.17 服务，提供实时诊断、Hover、跳转、引用、补全与重命名 |
| `tynel build` / `--debug` / `--profile` | 支持 | 生成原生程序与构建记录；支持 `-N -l` DWARF 调试模式与按需 `cpu`/`mem` 采样 |
| `tynel run` | 支持 | 构建后仅在本机 Tier 1 目标运行；非本机目标按 `target.not-host-runnable` 拒绝 |
| `tynel debug` / `tynel profile` | 支持 | DWARF 源码行/调用栈还原（含 `dap`）与 `.pprof` 热点反解 |
| `tynel dump abi` / `natives` / `stdlib` / `targets` / `toolchain` | 支持 | 输出 Runtime ABI v1、Native ABI v1、标准库 v1、两级目标矩阵或工具链锁清单 |
| `tynel dump facts` / `nir` / `graph` / `modules` / `init` | 支持 | 查看前端事实、NIR、模块依赖图、导入导出与初始化顺序 |
| `tynel build-ir` | 支持 | 从固定 NIR 回放（支持 `--target` 交叉编译） |
| 项目根与路径解析 | 支持 | `--root` 或 `tynel.json` 指定根；显式 `.ts`、大小写精确、符号链接不越界 |
| 依赖图与快照 | 支持 | 显式相对 `.ts` 与 `tynel.json` 声明包、类型边/值边、缺失目标与环拒绝 |
| 多文件、`import` | 支持 | 命名导出、导入重命名、类型导入和顶层 const 引用；命名空间导入与再导出规划于 `S6B.6` |
| 模块初始化 | 支持 | 按源码导入顺序深度优先，共享依赖只执行一次，类型模块不执行 |
| 合并生成原生程序 | 支持 | 模块函数加前缀，模块体变成 `__init$N`，一个 NIR 产物 |
| 构建身份（v4） | 支持 | 入口、全部依赖、锁摘要、配置、调试/采样开关、目标平台与工具链内容进入记录 |
| 构建事务与并发 | 支持 | 同输出 `flock` 拒绝并发；临时产物/记录、待定标记、回滚和恢复 |
| `--target` | 支持 | `build` / `build-ir` 支持 `darwin/arm64`（Tier 1）与 `linux/arm64`、`linux/amd64`、`windows/amd64`（Tier 2 纯 Go `CGO_ENABLED=0` 交叉编译）；未登记目标按 `target.unsupported` 退出 `3` |
| 诊断协议 | 支持 | 人类输出与 `--diagnostics=json` 信封共用类别、阶段、位置和原因 |
| `linux/arm64`、`linux/amd64`、`windows/amd64` | 部分支持 | S6.7 已验证纯 Go `CGO_ENABLED=0` 交叉编译与 ELF / PE32+ 格式及零 cgo 依赖；未在目标机实机运行，详见[分层目标参考](targets.md) |

## 相关材料

- 能力检查的错误码见[原生能力白名单](capability.md)。
- 短路与三元式的语义见[短路求值](short-circuit.md)与[三元式](ternary.md)。
- 多文件的查找、绑定、初始化和命令见[多文件程序参考](modules.md)。
- Stage 6 工程工具链与分层跨平台契约见[开发者工具链参考](tooling.md)与[分层跨平台目标支持参考](targets.md)。
- 失败字段、输出分流和恢复动作见[诊断协议](diagnostics.md)。
- 发布顺序、锁、临时文件和清理规则见[构建事务、并发与清理](build-transactions.md)。
- 完整验收结果见[06.01 验收记录](../validation/06-01-cli.md)、[06.02 验收记录](../validation/06-02-diagnostics.md)、[06.03 验收记录](../validation/06-03-transactions.md)、[06.07 完整能力矩阵](../validation/06-07-mvp.md)与 [Stage 6 综合验收报告](../validation/stage-6-tooling.md)。
- 自举前置语言完备化与工程级标准库规划见 [ADR 0006](../decisions/0006-bootstrap-readiness-language-and-stdlib.md) 与 [Stage 6B 实施计划](../plans/stage-6b.md)。
