# Stage 6B 实施计划：自举前置——语言完备化与工程级标准库

> 状态：已完成（2026-11-30）—— `S6B.0`–`S6B.13` 全部实现并验证，详见 [Stage 6B 综合验收报告](../validation/stage-6b-bootstrap-readiness.md)，已满足进入 Stage 7 编译器核心自举门禁
> 前置：Stage 6 已收口（`64d12a9`，`S6.0`–`S6.7` 全部实现并验证，详见 [Stage 6 综合验收报告](../validation/stage-6-tooling.md)）
> 路线图：[ROADMAP.md](../../ROADMAP.md) 阶段 6B
> 关联：[语言宪章](../../LANGUAGE.md)、[ADR 0002](../decisions/0002-language-and-compatibility-policy.md)、[ADR 0003](../decisions/0003-stage-2-value-model.md)、[ADR 0004](../decisions/0004-go-toolchain-fork-boundary.md)、[ADR 0005](../decisions/0005-developer-tooling-and-package-boundary.md)、[ADR 0006：自举前置边界](../decisions/0006-bootstrap-readiness-language-and-stdlib.md)、[TypeScript 兼容性矩阵](../language/compatibility.md)、[操作支持表](../reference/support.md)、[语言语义索引](../language/semantics/README.md)

## 1. 阶段目标与底线

Stage 6B 是连接「Stage 6 工程工具链」与「Stage 7 编译器核心自举」之间的必须桥梁。目标不是盲目堆砌 TypeScript 全部语法清单，而是把 Tynel 的**核心语言表达能力**与**内置标准库**推进到能够顺畅编写中大型系统程序、特别是 Tynel 编译器自身核心模块的水平，同时守住五条不可退让的底线：

- **数据建模自足**：能够用纯 Tynel 类型建模树、图、AST、IR 节点与状态机（字段写入、数组元素写入、递归对象/接口、泛型接口与类型别名、字面量类型、多成员与判别联合）；
- **控制流与模块化表达自足**：支持真实编译器核心必需的运算与抽象机制（变量取负、取余、32 位位运算、模块级只读 `const` 读取、`switch`、模板插值、默认/剩余参数、基础解构、`export ... from`、`import * as`、`void` 匿名函数与词法闭包）；
- **工程级零反射标准库**：在不破坏已有 `9` 个模块、`111` 项原生绑定的前提下，补齐 `Map`/`Set`/排序、`StringBuilder`、数字文本互转与 UTF-8 换算、字节缓冲、二进制文件/临时目录、`sha256`、`@tynel/json`、stdin 与受控子进程 `exec`；
- **继续守住全部架构红线**：绝不生成用户业务 `.go` 源码，绝不嵌入 JS 引擎，绝不让 `typescript-go` 泄漏出 `bridge/tsgo`，绝不在上游 Go `src/runtime`、`cmd/link` 或 `cmd/asm` 增加补丁；全部新运行时保持 Go GC 指针可见并通过四目标 `CGO_ENABLED=0` 编译；
- **以实证自举试金石收口**：阶段末期必须由纯 Tynel 编写并原生编译运行真实编译器核心子系统（`S6B.13`），与 Go 参考实现对仓库真实夹具逐条差分一致，拒绝只靠微型样例宣告就绪。

## 2. 代码库现状与自举缺口实测审计

### 已经具备（Stages 0–6，截至 `64d12a9`）

- **稳定工程底座**：纯 Go 编译器核心 `compiler/` 共约 `18,727` 行（18 个包：`lower` `3,866`、`nir` `2,864`、`capability` `2,409`、`docgen` `2,108`、`manifest` `1,844`、`frontend` `1,442` 等）；全量 `44` 个 Go 测试包、`9` 项 Fork 单测、`26` 项 `bridge/go/check` 与 `bridge/tsgo/check` 全绿；
- **完整开发者工具链与四目标能力**：具备 `init` / `pkg` / `fmt` / `test` / `doc` / `lsp` / `debug` / `profile` / `dump targets`；`11` 个分层 `runtime/...` 包已通过 `darwin/arm64`（Tier 1）与 `linux/arm64`、`linux/amd64`、`windows/amd64`（Tier 2）的 `CGO_ENABLED=0` 编译验证；
- **标准库与 ABI 基础**：已落地 `tynel-stdlib/1`（9 模块，含 `@tynel/test`）与 `tynel-native-abi/1`（111 项绑定）及 `tynel-runtime-abi/1`（GC 可见布局）。

### 当前真实自举缺口（来自 `64d12a9` 源码逐行审计）

| 层次 | 实测阻塞项 | 当前代码位置与阻断原因 | 归属工作包 |
| --- | --- | --- | --- |
| 语言 | 对象字段与数组元素写入 | `compiler/capability/capability.go:888` `cap.assign-target` 只允许直接局部 `let` | `S6B.1` |
| 语言 | 变量 `-x`、`%`、32 位位运算 | `capability.go:525, 541, 550` 分别报 `cap.bad-operator` / `cap.bad-unary` | `S6B.2` |
| 语言 | 函数内读模块级 `const` | `capability.go:1167` 报 `cap.module-const-in-function`；NIR 缺乏模块可读 `Globals` | `S6B.3` |
| 语言 | 递归对象与泛型接口/别名 | `capability.go:59, 1857, 1899` 拒绝；`frontend/facts.go` 内联树序列化；Fork `types.go:227` 拒绝环 | `S6B.4` |
| 语言 | 字面量类型、判别联合与 `switch` | `capability.go:601, 1976-1989` 限二元空值联合与拒绝 `SwitchStatement` | `S6B.5` |
| 语言 | 模板插值、默认/剩余参数、解构、再导出与命名空间导入 | `capability.go:197, 287, 593` 与前端参数/模块绑定未支持 | `S6B.6` |
| 语言 | `void` 匿名函数与词法闭包 | `capability.go:2033-2055` 报 `cap.closure` 与拒绝 `void` 匿名体 | `S6B.7` |
| 标准库 | `Map<K, V>`、`Set<T>`、回调排序与列表工具 | `compiler/stdlib/declarations/collections.d.ts` 仅含 `List<T>` 与 6 个数组复制函数 | `S6B.8` |
| 标准库 | 数字格式化/解析、`split`/`replace`、`StringBuilder`、UTF-8 换算 | `declarations/text.d.ts` 仅含 21 个定长切片/查找函数 | `S6B.9` |
| 标准库 | `Bytes`、文件二进制/临时目录/`realpath`、SHA-256 | 缺少 `@tynel/bytes`、`@tynel/crypto`，`declarations/fs.d.ts` 缺二进制读写 | `S6B.10` |
| 标准库 | 严格零反射 JSON 解析与确定性序列化 | 仓库无 `@tynel/json` | `S6B.11` |
| 标准库 | Stdin 读取、`args()`、环境变量与受控子进程 `exec` | `declarations/io.d.ts` 与 `declarations/process.d.ts` 尚无输入、环境与子进程能力 | `S6B.12` |

## 3. 目标架构与版本协议演进

```text
TypeScript 源码（递归 AST / 判别联合 / switch / 闭包 / 工程标准库）
        │
        ▼
bridge/tsgo/_adapter + compiler/frontend（TypeTable ID 化 Facts，无循环 JSON 展开）
        │
        ▼
compiler/capability + compiler/modules + compiler/merge + compiler/lower
        ├── Wave A 语言层：写入目标 / %-位运算 / 全局常量表 / 递归单态化 / 判别缩窄 / switch / OpClosure
        ▼
NIR Schema 4（新增 OpSetField / OpSetIndex / OpUnary / % 位运算 / Globals / OpClosure）
        │
        ▼
toolchain/go/overlay/cmd/compile/internal/tynel/goir_adapter.go
        ├── 两阶段具名自引用指针结构体 + unionInfo 多成员标签布局 + Go func 闭包构造
        ├── Wave B 运行时：runtime/{collections,text,bytes,fs,crypto,json,io,process}（零 src/runtime 补丁）
        ▼
纯 Tynel 自举试金石（Wave C：S6B.13 原生编译器核心子系统 vs Go 参考实现差分）──▶ 开启 Stage 7
```

各版本与协议维度继续按 [LANGUAGE.md](../../LANGUAGE.md) 第 6 节解耦维护：

| 维度 | Stage 6 收口基线（`64d12a9`） | Stage 6B 变更（计划中） |
| --- | --- | --- |
| NIR Schema Version | schema `3` | 演进至 schema **`4`**（提供 `compiler/nir/legacy.go` 从 v1/v2/v3 自动迁移） |
| Runtime ABI Version | `tynel-runtime-abi/1` | 保持主版本 `1`，增补递归对象、多成员联合、闭包单元与新品牌类型布局记录 |
| Standard Library Version | `tynel-stdlib/1`（9 模块） | 保持主版本 `1` 与既有 9 模块签名零破坏，纯增补扩充至 `12` 模块（新增 `@tynel/bytes`、`@tynel/crypto`、`@tynel/json`） |
| Native ABI Version | `tynel-native-abi/1`（111 项绑定） | 保持既有 `111` 项绑定零破坏兼容，按包增补新绑定并刷新黄金快照 |
| Toolchain Version | `tynel-toolchain/1` | 保持 `1`，扩展 Go Fork 受控类型/闭包/运算适配器，继续保持 `0` 条 `src/runtime` 补丁 |
| Build Identity / Release | `build.Identity` v4 / `release.json` v3 | 保持 schema 不破坏，纳入刷新后的 `stdlib` / `nativeABI` / `runtimeABI` 摘要 |

## 4. 完整工作包分解（`S6B.0`–`S6B.13`）

工作包分 **准备 + 三波（Wave A / B / C）** 严格按依赖推进；每个实施包动工前均须先落盘 `docs/specs/s6b-NN-*/spec.md` 与 `tasks.md`，收工后留存实际验证报告于 `docs/validation/`。

### 依赖总览表

| ID | 波次 | 工作包名称 | 直接依赖 | 核心交付物（计划中） |
| --- | --- | --- | --- | --- |
| `S6B.0` | 准备 | 边界决策与计划落地 | Stage 6（`64d12a9`） | [ADR 0006](../decisions/0006-bootstrap-readiness-language-and-stdlib.md)、本实施计划、更新路线图/兼容矩阵/支持表/语义索引 |
| `S6B.1` | Wave A | NIR Schema 4 基础与对象/数组写入 | `S6B.0` | NIR v4 + `legacy.go`、`OpSetField` / `OpSetIndex`、对象可选/必填字段写入与数组下标写入（含越界退出 `6`） |
| `S6B.2` | Wave A | 变量取负、取余与 32 位位运算 | `S6B.1` | 一元 `-x`、`%`、`&` `\|` `^` `~` `<<` `>>` `>>>` 与 `%=` / 位运算复合赋值（ECMA-262 数值与位宽规则） |
| `S6B.3` | Wave A | 模块级 `const` 读取与模块 `Globals` | `S6B.1` | 模块可读 `Globals` 表、`OpGlobal` / `OpSetGlobal`（`__init$N` 写入），开放函数体读本模块与导入 `const` |
| `S6B.4` | Wave A | 递归对象/接口与泛型接口/泛型别名 | `S6B.1`, `S6B.3` | `frontend.Facts` `TypeTable`、图环检测、泛型接口/别名展开、`goir_adapter.go` 两阶段具名指针结构体 |
| `S6B.5` | Wave A | 字面量类型、判别联合与 `switch` | `S6B.2`, `S6B.4` | 字符串/数字/布尔字面量类型、多成员 `unionInfo`、tag / `typeof` 缩窄、`switch`（`break` / `default` / 标签跳出） |
| `S6B.6` | Wave A | 模板插值、默认/剩余参数、解构与模块转发 | `S6B.3`, `S6B.5` | `` `...${x}...` ``、默认参数、`...args: T[]`、基础对象/元组解构、`export ... from`、`import * as` |
| `S6B.7` | Wave A | `void` 匿名函数与词法闭包捕获 | `S6B.1`, `S6B.6` | `void` 箭头/函数表达式、`OpClosure`、可变捕获 `let` 堆单元装箱、Go `func` 构造与 GC 压力测试 |
| `S6B.8` | Wave B | `@tynel/collections` 完整化 | `S6B.5`, `S6B.7` | `Map<K, V>`、`Set<T>`、`SameValueZero` 与插入序、`listSort` / `arraySort` 回调排序、`listReverse` / `listSlice` |
| `S6B.9` | Wave B | `@tynel/text` 工程化与 UTF-8 桥接 | `S6B.5`, `S6B.8` | `format*` / `parse*`、`split` / `join` / `replace*` / 大小写 / `pad*`、`StringBuilder`、`utf8*` 偏移互转 |
| `S6B.10` | Wave B | `@tynel/bytes`、`@tynel/fs` 扩展与 `@tynel/crypto` | `S6B.2`, `S6B.5`, `S6B.9` | 不变品牌 `Bytes`、二进制文件读写/`realpath`/`symlinkTarget`/`makeTempDir`、`sha256Hex` / `sha256Bytes` |
| `S6B.11` | Wave B | `@tynel/json` 严格解析与序列化 | `S6B.5`, `S6B.8`, `S6B.9` | 判别联合 `JsonValue`、`parseJson`（精确偏移报错）、`stringifyJson` / `stringifyJsonPretty`（确定性键序） |
| `S6B.12` | Wave B | `@tynel/io` 输入与 `@tynel/process` 完整化 | `S6B.5`, `S6B.8`, `S6B.10` | `readStdinAll` / `readStdinLine`、`args(): string[]`、`getEnv` / `envKeys`、受控 `exec`（超时与环境隔离） |
| `S6B.13` | Wave C | 纯 Tynel 自举试金石与综合验收 | `S6B.1`–`S6B.12` | 纯 Tynel 编译器核心子系统原生编译运行并与 Go 参考实现差分；全量四目标/干净构建/独立运行验收报告 |

---

### 各工作包详细设计及正向/负向验收

#### `S6B.0`：边界决策与计划落地
- **依赖**：Stage 6 收口（`64d12a9`）。
- **涉及文档**：`docs/decisions/0006-bootstrap-readiness-language-and-stdlib.md`、`docs/plans/stage-6b.md`、`ROADMAP.md`、`docs/language/compatibility.md`、`docs/reference/support.md`、`docs/language/semantics/README.md`。
- **交付**：明确 Stage 6B 架构边界与 14 个工作包范围、同步兼容矩阵与操作支持表基线。
- **验收**：全部相对链接有效、无违规状态词、零 `.go` / `.ts` 代码改动。

#### `S6B.1`：NIR Schema 4 基础与对象/数组写入
- **依赖**：`S6B.0`。
- **涉及包/文件**：`compiler/nir/{nir.go,verify.go,legacy.go,encode.go}`、`compiler/capability/capability.go`、`compiler/lower/`、`toolchain/go/overlay/cmd/compile/internal/tynel/`、`internal/build/` 与既有 `build-ir` 夹具。
- **核心交付**：将 NIR 升至 `SchemaVersion = 4` 并提供 v1/v2/v3 → v4 自动升级解码器；新增 `OpSetField` 与 `OpSetIndex`；支持局部或表达式所得对象/数组的字段写入（`obj.x = v`、`obj.x += v`、`obj.x++`、可选字段 `o.opt = v`）和数组元素写入（`xs[i] = v`、`xs[i] += v`、`xs[i]++`），保持「先求值基址表达式 → 再求值下标（如有）→ 再求值右值 → 最后检查边界并写入」的严格从左到右求值顺序；保持直接数组元素写后可通过引用观察到就地变更。
- **正向验收**：历史 `nir` v1/v2/v3 回放夹具无损升级执行；嵌套对象字段更新、可选字段赋 `undefined` 或实体值、数组原地交换/冒泡排序（含共享引用观测）与带副作用下标只求值一次，输出与 Node 差分一致。
- **负向验收**：赋值仍不可作表达式值（`cap.assignment-value`）；对 `string`（`s[0] = "a"`）或定长只读元组非法类型写入、`const` 局部重赋值、右值类型不匹配均在编译期拒绝；数组写入非整数/负数/越界下标按数据错误退出状态 `6`（且越界时不发生部分写入）。

#### `S6B.2`：变量取负、取余与 32 位位运算
- **依赖**：`S6B.1`。
- **涉及包/文件**：`compiler/capability/`、`compiler/lower/`、`compiler/nir/`、`toolchain/go/overlay/cmd/compile/internal/tynel/`。
- **核心交付**：开放变量一元取负 `-x` 与一元 `+x`；支持 `%`（ECMA-262 IEEE 754 `math.Mod`，保留 `-0 % 1 === -0` 与 `NaN`/`Infinity` 语义）以及 32 位位运算 `&`、`|`、`^`、`~`、`<<`、`>>`（有符号算术右移）、`>>>`（无符号逻辑右移），遵循 ECMA-262 `ToInt32` / `ToUint32`（包括 `NaN`/`Infinity`/`-0` 转 `0`、`2^32` 模回绕、移位量屏蔽 `& 0x1f`）；补齐独立语句与 `for` 更新中的 `%=`、`&=`、`|=`、`^=`、`<<=`、`>>=`、`>>>=`（含对象字段与数组元素目标）。
- **正向验收**：覆 `-0`、`NaN`、`±Infinity`、超 `2^31-1` 大整数、负移位与 `0x80000000 >>> 1` 的 Node.js 实机差分全数逐位一致（含 `-0` 与 `NaN` 拼写）。
- **负向验收**：对 `boolean` / `string` / 对象做 `-x`、`~x`、`%` 或位运算报 `cap.bad-type`；对非局部 `let` / 非字段 / 非数组元素或值位置做复合位赋值分别按既有 `cap.assign-target` / `cap.assignment-value` 拒绝。

#### `S6B.3`：模块级 `const` 读取与模块 `Globals`
- **依赖**：`S6B.1`。
- **涉及包/文件**：`compiler/frontend/`、`compiler/capability/`、`compiler/modules/`、`compiler/merge/`、`compiler/lower/`、`compiler/nir/`、`toolchain/go/overlay/cmd/compile/internal/tynel/`。
- **核心交付**：取消 `cap.module-const-in-function` 对纯模块级 `const` 的一刀切封禁；在 NIR schema 4 引入模块 `Globals` 槽位声明与 `OpGlobal` / `OpSetGlobal`，使 `__init$N` 按跨模块拓扑初始化序写入模块常量值（含标量、字符串、静态对象、数组、`List<T>` 等），函数体与跨模块导入函数可直接读取该模块只读 `const` 绑定（同时保留模块级 `let` 为拒绝状态）。
- **正向验收**：本模块与跨模块 `export const`（包括依赖函数调用初始化的对象/数组常量与查表数组）在函数体、闭包前导计算与多文件模块图下稳定运行并保持初始化顺序与对象唯一身份。
- **负向验收**：模块级 `let` 继续报 `cap.module-let`；尝试在函数内对导入或本地模块 `const` 重新赋值在 TS/能力层拒绝；在函数初始化前间接形成自引用 TDZ 循环或未初始化读取在编译期拦截并报明晰诊断。

#### `S6B.4`：递归对象/接口与泛型接口/泛型别名
- **依赖**：`S6B.1`, `S6B.3`。
- **涉及包/文件**：`bridge/tsgo/_adapter/`、`compiler/frontend/`、`compiler/capability/`、`compiler/lower/`、`compiler/nir/`、`compiler/docgen/`、`toolchain/go/overlay/cmd/compile/internal/tynel/goir_adapter.go`。
- **核心交付**：重构 `frontend.Facts` 为「顶层 `TypeTable` + `TypeRef` ID」表示，根除内联 JSON 类型树无限膨胀；在 `capability` 用访问栈环检测替换粗暴的 `depth > 16` 预算限制（合法带可选/可空指针断点的自引用/互递归结构放行，直接值无限自我包含仍由 TS/能力拒绝）；支持**泛型接口**（`interface Box<T>`、`interface Result<T, E>`、`interface TreeNode<T>`）与**泛型类型别名**（`type Maybe<T> = T | undefined`、`type Mapper<A, B> = (a: A) => B`）及递归泛型结构体在调用点与注解点单态化展开；在 Go Fork `goir_adapter.go` 实现两阶段具名定义类型（`types.NewNamed` + 延迟回填字段）构造自引用 `*struct`。
- **正向验收**：构建并遍历深度 `> 50` 层的链表、`BinaryTree<T>`、互递归 `Expr`/`Stmt` AST 节点与 `Result<T, E>`，并与 Node 差分输出一致；在 Go GC 压力循环下无悬垂或漏扫描指针；已有 `internal/lsp` / `compiler/docgen` / `facts` 黄金测试回归全绿。
- **负向验收**：直接非可空无边界价值环或未知未定义泛型参数（如未给默认类型参且无法推断）明确报错拒绝；`tsgo` 内部句柄严守不流出 `bridge/tsgo`。

#### `S6B.5`：字面量类型、判别联合与 `switch` 语句
- **依赖**：`S6B.2`, `S6B.4`。
- **涉及包/文件**：`bridge/tsgo/_adapter/`、`compiler/frontend/`、`compiler/capability/`、`compiler/lower/`、`compiler/nir/`、`toolchain/go/overlay/cmd/compile/internal/tynel/`。
- **核心交付**：开放字符串/数字/布尔**字面量类型**（在 NIR 与 Go 布局沿用底层 `string`/`number`/`boolean`，在 TS/前端与常量约束保留精确字面量身份）；开放多成员联合（如 `string | number | boolean`、递归 AST 判别联合 `LiteralNode | BinaryNode | CallNode`）与基于字段字面量标签（如 `node.kind === "binary"`）及 `typeof x === "string" | "number" | "boolean"` 的前后端缩窄与显式拆箱；开放 **`switch` 语句**（支持 `number` / `string` / `boolean` 判别值、`case` 合并、`default`、`break`、外层带标签循环 `break label` / `continue label`、与 `return` 穷尽路径分析）。
- **正向验收**：30+ 种判别标签（如编译器 AST/NIR evaluator）配合 `switch (node.tag)` 递归求值，分支缩窄正确读写各分支独有字段；合并空 `case`、带标签跳出外层循环与 `typeof` 缩窄经 Node 差分一致。
- **负向验收**：非空分支隐式贯穿（fallthrough）按明确能力规则拒绝（或必须显式 `break`/`return`），避免静默掉入下一分支；不支持的 `typeof fn === "object"` 等混合模糊判断或 `in`/`instanceof` 按明确 `cap.*` 错误码拒绝；标签冲突或联合运行时 tag 越界退出状态 `6`。

#### `S6B.6`：模板字符串插值、默认/剩余参数、解构与模块转发
- **依赖**：`S6B.3`, `S6B.5`。
- **涉及包/文件**：`compiler/frontend/`、`compiler/capability/`、`compiler/modules/`、`compiler/lower/`、`compiler/nir/`。
- **核心交付**：
  1. 模板字符串插值（`` `...${expr}...` ``）：插值表达式严格按左到右源码顺序求值，支持 `string`、`number`（复用 `console.log` 同源最短可回读格式化，含 `-0` → `"0"`? **注意：JS 中 `String(-0)` 是 `"0"` 而 `console.log(-0)` 是 `-0`，本包规格将显式写明与 Node `TemplateExpression` 对齐并在文档定稿**）、`boolean`；
  2. 函数与箭头函数的**默认参数**（右值在省略或传入 `undefined` 时于调用入口惰性求值，前参数可引用）与**尾部剩余参数**（`...args: T[]`，按实参打包为同质 `T[]`）；
  3. **基础解构声明与参数解构**：支持单层与安全嵌套的对象解构（`const { kind, line: l = 0 } = tok`）和定长元组解构（`const [head, tail] = pair`）；
  4. **模块再导出与命名空间导入**：支持 `export { a, b as c } from "./sub.ts"`、`export type { T } from "./types.ts"` 与 `import * as mod from "./mod.ts"`（静态解析成员访问 `mod.fn(...)` / `mod.CONST`）。
- **正向验收**：复杂模板字符串插值、带副作用默认参数、剩余参数变长求和/拼接、解构默认值与跨模块再导出链（含 `tynel doc` / `tynel lsp`）运行通过，与 Node 差分一致。
- **负向验收**：在模板插值传入对象/数组/函数值报 `cap.bad-type`；对非法动态下标、数组扩展运算符 `[...xs]`（`spread` 参数传入非定长调用如 `fn(...xs)` 如未列入则明确拒绝）、循环再导出（`graph.cycle`）均给出清晰错误；不支持 `export * from` 时给出明确边界或一并写清。

#### `S6B.7`：`void` 匿名函数与词法闭包捕获
- **依赖**：`S6B.1`, `S6B.6`。
- **涉及包/文件**：`compiler/frontend/`、`compiler/capability/`、`compiler/lower/`、`compiler/nir/`、`toolchain/go/overlay/cmd/compile/internal/tynel/`。
- **核心交付**：取消对 `void` 箭头函数/匿名函数表达式与外层变量捕获的限制；前端提供词法捕获变量集合与是否被闭包内写入/外层后续写入标记；降低器为可变捕获 `let` 分配单槽堆单元（或由 `OpClosure` 捕获可变单元指针）并把无捕获函数提升与有捕获 `OpClosure` 统一表示为 Go `func` 值；严格保证经典 `for (let i = 0; ...)` / `for...of` 循环头变量的每轮独立闭包语义。
- **正向验收**：闭包捕获只读 `const`、可变 `let` 计数器、互嵌套多层闭包、循环体创建回调数组、`void` 回调访问外层累加器、高阶函数返回闭包，以及千万级小闭包的 Go GC 压力测试与 Node 差分一致。
- **负向验收**：未声明前访问或非法跨模块捕获 `let` 被拒绝；闭合函数值仍不支持 `===` 身份比较（按既有规则给出清晰 `cap.bad-type` 诊断）；禁止逃逸出 Go GC 可见范围的隐式指针。

#### `S6B.8`：`@tynel/collections` 完整化
- **依赖**：`S6B.5`, `S6B.7`。
- **涉及包/文件**：`runtime/collections/`、`compiler/stdlib/declarations/collections.d.ts`、`compiler/stdlib/`、`compiler/natives/`、`compiler/capability/`。
- **核心交付**：在保持已有 `List<T>` 与 6 个 `array*` 函数零破坏前提下，增补 `TypeOnly` 不变品牌泛型接口 **`Map<K, V>`**（键约束为 `string | number | boolean`，遵循 ECMA-262 `SameValueZero`——即 `-0` 与 `+0` 同键、`NaN` 与自身同键，保留确定的插入顺序，提供 `mapNew`/`mapSet`/`mapGet`/`mapHas`/`mapDelete`/`mapSize`/`mapClear`/`mapKeys`/`mapValues`）与 **`Set<T>`**（元素约束同上，`setNew`/`setAdd`/`setHas`/`setDelete`/`setSize`/`setClear`/`setValues`）；新增稳定排序函数 `listSort<T>(xs, cmp)` 与 `arraySort<T>(xs, cmp)`、`listReverse<T>`、`listSlice<T>`、`listExtend<T>`。
- **正向验收**：符号表去重、拓扑排序依赖表、`-0`/`NaN`/中文+emoji 字符串键 `Map`/`Set`、回调自定义排序稳定性与 `===`/`!==` 引用身份验证通过，且不破坏既有的 111 项 Native ABI 黄金快照校验逻辑（按规则增补校验）。
- **负向验收**：以对象/联合/`List` 作 `Map`/`Set` 键、伪造结构对象、未定泛型空调用 `mapNew()` 报编译期错误；`listSlice` 非法边界或回调排序期间越界按规定处理；四目标 `CGO_ENABLED=0` 编译通过。

#### `S6B.9`：`@tynel/text` 工程化与 UTF-8 桥接
- **依赖**：`S6B.5`, `S6B.8`。
- **涉及包/文件**：`runtime/text/`、`compiler/stdlib/declarations/text.d.ts`、`compiler/stdlib/`、`compiler/natives/`。
- **核心交付**：在已有 21 个定长函数基础上增补：
  1. 数值/布尔文本互转：`formatNumber(n)`、`formatBool(b)`、`parseNumber(s): TextResult<number>`、`parseIntRadix(s, radix): TextResult<number>`（不引入语言异常，非法输入返回 `{ ok: false, errorCode, ... }`，有效数字校验含科学计数法、`Infinity`/`NaN`、16 进制前缀边界，按规格与 ECMA-262 对齐）；
  2. 工程级字符串算法：`split(s, sep): string[]`、`splitN(s, sep, limit)`、`join(parts: string[], sep)`、`replace(s, pat, rep)`、`replaceAll(s, pat, rep)`、`toLowerCase(s)`、`toUpperCase(s)`、`padStart`、`padEnd`；
  3. 不变品牌可变字符串构造器 **`StringBuilder`**：`sbNew()`、`sbWithCapacity(cap)`、`sbAppend(sb, s)`、`sbAppendChar(sb, code)`、`sbLen(sb)`、`sbClear(sb)`、`sbToString(sb)`；
  4. UTF-8 / UTF-16 码元桥接：`utf8ByteLen(s)`、`utf8OffsetToUtf16(s, byteOffset)`、`utf16OffsetToUtf8(s, utf16Offset)`。
- **正向验收**：10 万次循环拼接性能对比、多字节中文及 emoji 代理对在 `split`/`utf8OffsetToUtf16`/`utf16OffsetToUtf8` 往返无损、`parseIntRadix` 与 `formatNumber`（含 `-0`/高精度往返）校验通过。
- **负向验收**：非法 UTF-8/UTF-16 偏移或越界 `radix` 按规格返回 `ok: false`（`TextResult`）或数据错误退出 `6`（如负容量 `sbWithCapacity(-1)`）；不开放 `s.split()` 原型方法语法。

#### `S6B.10`：`@tynel/bytes`、`@tynel/fs` 扩展与 `@tynel/crypto`
- **依赖**：`S6B.2`, `S6B.5`, `S6B.9`。
- **涉及包/文件**：新增 `runtime/bytes/`、`runtime/crypto/`、扩展 `runtime/fs/`、新增/更新 `compiler/stdlib/declarations/{bytes,fs,crypto}.d.ts`、`compiler/stdlib/`、`compiler/natives/`。
- **核心交付**：
  1. **`@tynel/bytes`**（第 10 个标准库模块）：`TypeOnly` 不变品牌 `Bytes`，支持 `bytesNew`/`bytesFromUtf8`/`bytesToUtf8`/`bytesFromHex`/`bytesToHex`/`bytesLen`/`bytesGet`/`bytesSet`/`bytesSlice`/`bytesAppend`/`bytesConcat`/`bytesEqual`、`bytesReadU32LE`/`bytesWriteU32LE`（及 U64/BE 按需）；
  2. **`@tynel/fs` 扩展**：增补 `readBytesFile(path): FsResult<Bytes>`、`writeBytesFile(path, data)`、`realpath(path)`、`symlinkTarget(path)`、`makeTempDir(dir, prefix)`、`copyFile(src, dst)`，全部遵循无异常 `FsResult<T>` 扁平返回并完成 `errno_{unix,windows,other}` 四目标适配；
  3. **`@tynel/crypto`**（第 11 个标准库模块）：纯 Go `crypto/sha256` 实现 `sha256Hex(bytes)`、`sha256StringHex(s)`、`sha256Bytes(bytes)`。
- **正向验收**：对二进制 ELF/Mach-O 切片做读写、比较 `sha256StringHex` 与系统标准摘要逐字节一致、临时目录创建与软链接解析在真实目录和含空格中文路径通过、全部 `runtime/...` 四目标交叉编译零错误。
- **负向验收**：非法字节值（`< 0` 或 `> 255` 或非整数）、非法 hex、越界 `bytesGet`/`bytesSet` 按规格退出 `6` 或返回 `ok: false`；`fs` 权限/不存在路径/大小超限返回 `FsResult` 错误而非崩溃或退出 `6`。

#### `S6B.11`：`@tynel/json` 严格解析与序列化
- **依赖**：`S6B.5`, `S6B.8`, `S6B.9`。
- **涉及包/文件**：新增 `runtime/json/`、`compiler/stdlib/declarations/json.d.ts`、`compiler/stdlib/`、`compiler/natives/`。
- **核心交付**：建立第 12 个标准库模块 **`@tynel/json`**（零 `any`、零反射）。基于 `S6B.5` 判别联合与 `S6B.8` `List`/`Map` 暴露严格类型化 AST/值模型：
  - `export type JsonValue = JsonNull | JsonBool | JsonNumber | JsonString | JsonArray | JsonObject;`（及对应工厂与判别标签 `kind: "null" | "boolean" | "number" | "string" | "array" | "object"`）；
  - `parseJson(input: string): JsonResult<JsonValue>`（失败返回 `{ ok: false, errorMessage, offset, line, column }`）；
  - `stringifyJson(val: JsonValue): string` 与 `stringifyJsonPretty(val: JsonValue, indent: number): string`（**确定性对象键字典序**，禁止 Go `encoding/json` 默认把 `<`、`>`、`&` 转义成 `\u003c`，保留 `-0`/非有限数明确报错）。
- **正向验收**：能无损解析并确定性重序列化仓库中真实的 `tynel.json`、`tynel.lock`、`dump facts` 与 `dump nir`（schema 4）样本，多语言转义、孤立代理项与深层嵌套限制均有明确行为。
- **负向验收**：畸形 JSON、尾部垃圾字符、`NaN`/`Infinity` 写入 JSON、深度超限（防栈溢出，默认上限 1024）均返回 `JsonResult` 明确诊断，绝不触发未捕获 panic 或静默丢字段。

#### `S6B.12`：`@tynel/io` 输入与 `@tynel/process` 完整化
- **依赖**：`S6B.5`, `S6B.8`, `S6B.10`。
- **涉及包/文件**：`runtime/io/`、`runtime/process/`、`compiler/stdlib/declarations/{io,process}.d.ts`、`compiler/stdlib/`、`compiler/natives/`。
- **核心交付**：
  1. **`@tynel/io`**：新增 `readStdinAll(): IoResult<string>`、`readStdinLine(): IoResult<string>`（EOF 时精确区分正常结束 `eof: true` 与读取错误）及二进制 `readStdinBytes()`；
  2. **`@tynel/process`**：新增 `args(): string[]`（返回完整切片复制，隔离内部状态）、`getEnv(name): string | undefined`、`envKeys(): string[]`（确定性排序）、`cwd(): ProcessResult<string>`，以及受控同步子进程 **`exec(opts: ExecOptions): ExecResult`**（含 `program`、`args`、`cwd?`、`env?`、`clearEnv?`、`stdin?`、`timeoutMs?`，返回 `ok`/`exitCode`/`stdout`/`stderr`/`timedOut`/`errorMessage`），由纯 Go `os/exec` 实现并支持跨平台编译。
- **正向验收**：通过管道给原生编译程序喂 UTF-8/多行 stdin 并完整读回；环境变量与 `args()` 隔离防篡改；`exec` 调用 `/usr/bin/env`、自编译子命令及故意超时命令均可准确捕获退出码、stdout/stderr 并干净终止超时进程，四目标编译通过。
- **负向验收**：空命令名、不存在可执行文件、`cwd` 不存在均返回扁平 `ExecResult`（`ok: false`）；`timeoutMs < 0` 或非整数按数据错误退出 `6`；不暴露非隔离 `unsafe` 句柄或未定义异步回调。

#### `S6B.13`：纯 Tynel 自举试金石与 Stage 6B 综合收口
- **依赖**：`S6B.1`–`S6B.12` 全部完成并各自通过验收。
- **核心交付**：
  1. 在仓库真实工程场景中编写一组**纯 Tynel 编译器核心子系统试金石程序**（至少涵盖：使用 `Map`、`List`、判别联合、`switch`、递归 AST、闭包、`StringBuilder`、`@tynel/json`、`@tynel/fs`、`@tynel/crypto`、`@tynel/process` 实现的 **NIR Schema 4 校验与符号分析器** + **迷你 TS 词法/递归下降分析与美化打印器**），通过 `./bin/tynel build` 原生编译；
  2. **Go vs Tynel 参考差分测试**：把同一批仓库真实 `.ts` 与 NIR JSON 夹具同时喂给 Go 版校验器与纯 Tynel 原生编译试金石程序，逐字节/结构对比校验结论、诊断码、哈希与统计输出；
  3. **全仓综合收口验证**：全量 `--test-fork`、`./tools/test`（含所有新增 Go/Bridge/Runtime/Compiler 测试）、`./bridge/go/check`、`./bridge/tsgo/check`、全量 `14+` `runtime/...` 包四目标交叉编译、开发者工具链端到端检查（确保 `tynel fmt` / `tynel doc` / `tynel test` / `tynel lsp` / `tynel debug` / `tynel profile` 全面兼容 Stage 6B 新语法，如递归类型/判别联合/闭包/`@tynel/json`）、`./tools/clean-build` 与 `./tools/independent-run`；
  4. 同步刷新 [TypeScript 兼容性矩阵](../language/compatibility.md)、[操作支持表](../reference/support.md)、[语言语义索引](../language/semantics/README.md) 与黄金快照，并产出完整实测证据报告 `docs/validation/stage-6b-bootstrap-readiness.md`。
- **正向验收**：纯 Tynel 试金石原生编译成功，对全部仓库测试夹具给出与 Go 版一致的结果，且所有现有测试套件、`clean-build` 与 `independent-run` 全绿。
- **负向验收**：若试金石在真实夹具上出现字段缺失、内存崩溃、错误语义分歧或无法用既定语言子集自然表达的情况，必须补齐并重新验证，禁止降低测试难度或虚标通过进入 Stage 7。

## 5. 明确不在本阶段

- 不实现 `class`、继承、`abstract`、装饰器或面向对象动态派发；
- 不实现语言级异常 `try` / `catch` / `finally` / `throw`（外部错误继续通过扁平 `*Result<T>` 显式表达）；
- 不实现 `async` / `await`、Promise、事件循环或用户态并发原语；
- 不放开 `any`、`unknown`、类型断言 `as` / `!`、条件类型、映射类型、`infer`、JSX / TSX、`eval` 或 `bigint`；
- 不实现 `npm`、`package.json`、`node_modules` 解析或 `@tynel/net` 网络协议栈；
- 不修改上游 Go `src/runtime`、`cmd/link` 或 `cmd/asm`（严守 [ADR 0004](../decisions/0004-go-toolchain-fork-boundary.md)）；
- 不将 Tier 2 目标（`linux/*`、`windows/amd64`）在无真机运行证据时标为 `supported`；
- 本阶段**不启动正式的 Stage 7 三阶段自举**（Stage 7 在 `S6B.13` 门禁通过后另行规划与推进）。

## 6. 主要风险与缓解

- **`frontend.Type` 改为 `TypeTable` 牵连广泛**：`internal/lsp`、`compiler/docgen`、`compiler/capability`、`compiler/lower` 与所有 `facts` 黄金测试都读取类型树；缓解方式是在 `S6B.4` 首步提供只读等价辅助器与兼容性转换层，并保证所有既有用例无需手改语义即可继续通过。
- **判别联合与多态容器的内存膨胀及 GC 可见性**：判别联合把多个分支字段平铺在结构体中、闭包把捕获变量装箱进堆单元；缓解方式是在 Go Fork `types.go` 增加结构体字段与指针偏移审计单测，并用 `runtime.GC()` 循环加 `runtime/debug` 分配压测确保零泄漏、零漏扫。
- **循环内闭包变量绑定与 JS 语义分歧**：经典 `for (let i = 0; ...)` 内创建闭包若错误共享单个变量槽会导致全员拿到终值；缓解方式是在 `S6B.7` 降低阶段显式按块/循环迭代创建新捕获单元，并通过与 Node.js 的多组循环闭包差分测试锁定行为。
- **模板插值 `-0` 与 `JSON` 字符串边界差异**：JS 中 `String(-0)` 与 `JSON.stringify(-0)` 均为 `"0"`，而 `console.log(-0)` 按本仓库既有规则输出 `-0`；缓解方式是在 `S6B.6` 与 `S6B.11` 规格文档中逐项定死拼写并用 Node 差分锁死预期，防止隐含分歧。
- **交叉编译下 `os/exec` 与文件系统扩展兼容性**：`makeTempDir`、`realpath`、`symlinkTarget` 与 `exec` 在 Windows 下行为不同；缓解方式是延续 `S6.7` 分平台构建文件隔离模式，并在每个 Wave B 包收工后直接跑全目标 `CGO_ENABLED=0` 构建测试。

## 7. S6B.0 决策待确认事项

在开始 `S6B.1` 编码前，请确认 [ADR 0006](../decisions/0006-bootstrap-readiness-language-and-stdlib.md) 确立的以下六项边界决策：

1. **阶段命名**：在阶段 6 与阶段 7 之间设立 **Stage 6B（`S6B.0`–`S6B.13`）**，不重排原有 Stage 0–7 编号；
2. **IR 升级**：NIR 从 schema `3` 演进到 **schema `4`**（支持写入、`%`/位运算、模块可读 `Globals` 与 `OpClosure`），保留向后兼容迁移；
3. **无反射实现路线**：递归对象采用 `TypeTable` + Go Fork 两阶段具名自引用指针结构体，判别联合复用 `unionInfo`，闭包捕获通过堆单元装箱实现，继续保持零 `any`、零反射、零 `src/runtime` 补丁；
4. **标准库向后兼容**：维持 `tynel-stdlib/1` 主版本，已有 9 模块 `111` 项绑定签名不动，新容器继续采用 `TypeOnly` 不变品牌与扁平 `*Result<T>` 错误返回（无语言异常）；
5. **范围边界**：Stage 6B 明确**不含** `class`、`try`/`catch`/`throw`、`async`/`await`、`any`/`unknown`、条件/映射类型、`eval` 与 npm 兼容；
6. **自举门禁**：必须通过 `S6B.13` 纯 Tynel 编译器子系统试金石与 Go 参考实现差分验收后，再开启 Stage 7。
