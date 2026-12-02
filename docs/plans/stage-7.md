# Stage 7 实施计划：错误模型与核心 TypeScript 语法补齐

> 状态：已完成（2026-12-02）—— `S7.0`–`S7.7` 全部实现并通过综合验收，详见 [Stage 7 综合验收报告](../validation/stage-7-errors-and-syntax.md)
> 前置：Stage 6B 已收口（`b540983`，`S6B.0`–`S6B.13` 全部实现并验证，详见 [Stage 6B 综合验收报告](../validation/stage-6b-bootstrap-readiness.md)）
> 路线图：[ROADMAP.md](../../ROADMAP.md) 阶段 7（暂缓自举决策见 [ADR 0007](../decisions/0007-defer-bootstrap-and-language-completeness-roadmap.md)）
> 关联：[语言宪章](../../LANGUAGE.md)、[ADR 0002](../decisions/0002-language-and-compatibility-policy.md)、[ADR 0003](../decisions/0003-stage-2-value-model.md)、[ADR 0004](../decisions/0004-go-toolchain-fork-boundary.md)、[ADR 0006](../decisions/0006-bootstrap-readiness-language-and-stdlib.md)、[ADR 0007](../decisions/0007-defer-bootstrap-and-language-completeness-roadmap.md)、[错误模型与栈展开 RFC](../language/semantics/errors.md)

## 1. 阶段目标与底线

Stage 7 是「暂缓自举、先补齐独立语言能力」新路线的第一阶段。目标是补齐编写现代 TypeScript 通用程序最紧迫的两大缺口——**语言级错误模型（异常与栈展开）**与**核心面向对象及高频 TS 语法**，为 Stage 8（`async`/`await`、`Promise` 与 `@tynel/net`）扫清前置阻断，同时守住五条底线：

- **语言级错误与栈展开可控**：实现 `try` / `catch` / `finally` / `throw` 与内置 `Error`（含源码映射调用栈），在 NIR schema `5` 中显式建模异常控制流，不将 Go `panic`/`recover` 语义泄漏为 Tynel 语言行为；
- **零破坏兼容既有标准库**：`tynel-stdlib/1` 已有的 12 个内置模块与 `196` 项 Native ABI 绑定保持零破坏兼容，现有同步 `*Result<T>` 接口继续可用；
- **静态强类型 `class` 模型**：实现 `class`、构造函数、字段/方法、`private`/`protected`/`readonly`、单继承、`implements` 与 `instanceof`，继续严守零 `any`、零运行时反射与 Go GC 指针可见；
- **高频日常语法闭环**：补齐数组/对象展开（`[...xs]`、`{...obj}`）、`enum`、函数重载声明、默认导出/导入（`export default`）、`export * from` 与 `in` 属性收窄；
- **架构红线不退让**：绝不生成用户业务 `.go` 源码，绝不嵌入 JS 引擎，绝不让 `typescript-go` 句柄泄漏出 `bridge/tsgo`，继续保持零上游 Go `src/runtime`、`cmd/link`、`cmd/asm` 补丁，全部运行时保持四目标 `CGO_ENABLED=0` 交叉编译通过。

## 2. 当前基线（Stage 6B `b540983`）

- **IR 与编译器**：NIR schema `4`（支持 `OpSetField`/`OpSetIndex`/`OpUnary`/`Globals`/`OpClosure`、`TypeTable` 递归类型与判别联合），`48` 个全绿 Go 测试包、`9` 项 Fork 单测全绿；
- **标准库与运行时**：`tynel-stdlib/1`（`12` 个模块，`196` 项 `tynel-native-abi/1` 绑定），`14` 个 `runtime/...` 包通过四目标 `CGO_ENABLED=0` 编译验证；
- **待解决的 Stage 7 缺口**：
  - `try`/`catch`/`finally`/`throw` 与 `Error` 在能力层拒绝，尚无语言级异常与栈展开；
  - `class`、`new`、`this`、`extends`、`super`、`implements`、`instanceof` 均按 `cap.unsupported-syntax` 拒绝；
  - 数组/对象展开（`[...xs]`、`{...obj}`）、`enum`、函数重载、`export default`、`export * from` 与 `in` 收窄均未开放。

## 3. 目标架构与版本协议演进

```text
TypeScript 源码（try/catch/finally/throw、Error、class、spread、enum、重载、默认导出）
        │
        ▼
bridge/tsgo/_adapter + compiler/frontend（Facts 扩展异常绑定、ClassTable、Enum/Overload 事实）
        │
        ▼
compiler/capability + compiler/modules + compiler/merge + compiler/lower
        ├── Wave A（错误模型）：NIR Schema 5 显式异常流（OpThrow / OpTry）+ Error 栈帧采集
        ├── Wave B（面向对象）：静态 Class 布局 + 受控虚表派发 + instanceof 类型标签
        └── Wave C（高频语法）：spread 展开 + enum + 函数重载 + export default / export * from + in 收窄
        ▼
NIR Schema 5（保留 v1/v2/v3/v4 → v5 自动迁移 + 严格 Verify 不变量）
        │
        ▼
toolchain/go/overlay/cmd/compile/internal/tynel（受控异常展开槽 + Class 结构体/虚表 + 零 src/runtime 补丁）
```

| 维度 | Stage 6B 基线（`b540983`） | Stage 7 变更（计划中） |
| --- | --- | --- |
| NIR Schema Version | schema `4` | 演进至 schema **`5`**（提供 `compiler/nir/legacy.go` 从 v1–v4 自动迁移） |
| Runtime ABI Version | `tynel-runtime-abi/1` | 保持主版本 `1`，增补 `Error` 结构体、异常展开载荷与 `class` 虚表头布局记录 |
| Standard Library Version | `tynel-stdlib/1`（12 模块） | 保持主版本 `1` 零破坏兼容，提供内置 `Error`（含 `message` / `name` / `stack`） |
| Native ABI Version | `tynel-native-abi/1`（196 项） | 保持既有 `196` 项零破坏，仅按需增补异常栈帧采集与 `Error` 辅助绑定 |
| Toolchain Version | `tynel-toolchain/1` | 保持 `1`，扩展 Go Fork 受控异常展开与 Class 降低器，继续保持 `0` 条 `src/runtime` 补丁 |

## 4. 完整工作包分解（`S7.0`–`S7.7`）

工作包分 **准备 + 三波（Wave A / B / C）** 按依赖顺序推进；每个实施包动工前均须落盘 `docs/specs/s7-NN-*/spec.md` 与 `tasks.md`，验收后留存实测报告于 `docs/validation/`。

### 依赖总览表

| ID | 波次 | 工作包名称 | 直接依赖 | 核心交付物（计划中） |
| --- | --- | --- | --- | --- |
| `S7.0` | 准备 | 路线重规划与 Stage 7 计划落地 | Stage 6B（`b540983`） | [ADR 0007](../decisions/0007-defer-bootstrap-and-language-completeness-roadmap.md)、更新 [ROADMAP.md](../../ROADMAP.md)、本实施计划、[错误模型 RFC](../language/semantics/errors.md) |
| `S7.1` | Wave A | NIR Schema 5、内置 `Error` 与 `try`/`catch`/`finally`/`throw` | `S7.0` | NIR v5（`OpThrow`/`OpTry`）、受控栈展开、内置 `Error`（`message`/`name`/`stack`）、未捕获异常诊断与退出码契约 |
| `S7.2` | Wave A | 自定义错误子类型与跨闭包/跨模块异常传播 | `S7.1` | `Error` 判别/子类型捕获、跨模块/跨回调/跨循环 `break`/`continue`/`return` 与 `finally` 交互、DWARF 源码行号栈回溯 |
| `S7.3` | Wave B | `class` 基础：构造函数、字段、方法与访问控制 | `S7.1` | `class` 声明、`new`、`this`、实例/静态字段与方法、`private`/`protected`/`readonly`、`implements` 接口契约 |
| `S7.4` | Wave B | `class` 单继承、方法重写、`super` 与 `instanceof` | `S7.3` | `extends` 单继承、静态类型槽与受控虚表派发、`super(...)`/`super.m()`、`instanceof` 缩窄与 `Error` 子类化 |
| `S7.5` | Wave C | 数组与对象展开（`spread`）与 `in` 缩窄 | `S7.1` | 数组字面量 `[...xs]`、对象浅拷贝合并 `{...a, ...b}`、调用点展开 `fn(...args)`、判别对象 `in` 缩窄 |
| `S7.6` | Wave C | `enum`、函数重载与模块默认导出/`export *` | `S7.1` | 数字/字符串 `enum`（静态确定性语义）、函数重载声明与实现检查、`export default` / 默认导入、`export * from` |
| `S7.7` | 综合收口 | 工具链适配与 Stage 7 综合验收 | `S7.1`–`S7.6` | `fmt`/`doc`/`lsp`/`debug`/`profile`/`test` 全量兼容新语法；Node 差分、GC 压测、四目标交叉编译与验收报告 |

---

### 各工作包关键范围与验收要点

#### `S7.0`：路线重规划与 Stage 7 计划落地
- **交付**：[ADR 0007](../decisions/0007-defer-bootstrap-and-language-completeness-roadmap.md)、[ROADMAP.md](../../ROADMAP.md) 更新、本实施计划、同步 [兼容性矩阵](../language/compatibility.md) 与 [语言语义索引](../language/semantics/README.md)，并起草首项设计文档 [错误模型与栈展开 RFC](../language/semantics/errors.md) 与 `S7.1` 规格。
- **验收**：全部文档相对路径有效、零代码破坏、计划状态与已实现状态清晰分离。

#### `S7.1`：NIR Schema 5、内置 `Error` 与 `try`/`catch`/`finally`/`throw`
- **核心交付**：详见 [S7.1 实施规格](../specs/s7-01-errors-and-unwinding/spec.md) 与 [错误模型 RFC](../language/semantics/errors.md)。演进至 NIR schema `5`，实现受控异常值 `Error`（支持 `new Error(msg)` / `throw err`）、`try`/`catch`/`finally`（含嵌套与控制流穿透）、`finally` 必执行保证与未捕获异常格式化输出（固定退出码，区别于数据错误 `6` 与断言失败 `7`）。
- **正向验收**：基本 `throw`/`catch`、深层递归跨帧展开、嵌套 `try/finally` 与 `return`/`break`/`continue` 交互、未捕获异常输出带源码行号调用栈，与 Node.js 差分一致。
- **负向验收**：禁止抛未受控非 `Error` 任意动态对象（或严格按 RFC 限定受控类型）；`catch` 绑定不泄漏到外部作用域；数据错误退出 `6`（如数组越界）保持与语言异常清晰分界，不被 `catch` 吞掉。

#### `S7.2`：自定义错误分类与跨模块/跨闭包栈展开
- **核心交付**：支持基于判别字段或内置错误子类的 `catch` 分支处理，验证异常穿过词法闭包回调、高阶函数（如 `listSort` 比较器）与跨模块调用边界时的栈展开与 Go GC 可见性；打通 `S5.3` 源码行号映射，让 `err.stack` 显示 `.ts` 文件路径与行列号而非 Go 内部符号。
- **正向验收**：跨 3 层模块 + 闭包回调抛出并被外层捕获、`err.stack` 指向真实 `.ts` 源码位置、激进 GC（`GOGC=1`）下百万次抛接零泄漏。
- **负向验收**：验证在 `finally` 中再次 `throw` 时覆盖原异常或原 `return` 的严格 ECMA-262 顺序；未捕获跨模块异常不暴露内部 Go 包路径。

#### `S7.3`：`class` 基础（构造函数、字段、方法与访问控制）
- **核心交付**：开放 `class` 声明、`constructor`、实例字段（含初值顺序）、实例方法、`static` 字段/方法、`private`/`protected`/`readonly`、`this` 绑定检查以及 `implements Interface` 静态校验；禁止隐式未绑定 `this` 逃逸。
- **正向验收**：用 `class` 编写有状态数据结构（如词法分析器、缓冲区），字段初始化顺序、构造失败 `throw`、`implements` 结构兼容与 Node 差分一致。
- **负向验收**：构造函数之外调用 `class`（漏写 `new`）、访问 `private` 成员、修改 `readonly` 字段、将未绑定实例方法直接作为裸函数值传出（防 `this` 丢失）均在编译期明确拒绝。

#### `S7.4`：`class` 单继承、方法重写、`super` 与 `instanceof`
- **核心交付**：支持 `extends` 单继承、构造链 `super(...)`（严格执行 `super()` 前禁止访问 `this`）、方法重写与受控静态虚表派发、`super.method()` 调用、`instanceof` 运行时类型标签检查与前后端类型缩窄，并支持 `class MyError extends Error`。
- **正向验收**：3 层类继承多态派发、`instanceof` 在联合与基类引用下的精确缩窄、`catch` 内使用 `err instanceof MyError` 与 Node 差分一致。
- **负向验收**：多重继承、循环继承、`super()` 前访问 `this`、非法 `instanceof` 右操作数在编译期拒绝；零 `reflect`、零 `any`。

#### `S7.5`：数组与对象展开（`spread`）与 `in` 缩窄
- **核心交付**：支持数组字面量展开（`[a, ...xs, b]`）、对象浅拷贝与覆盖展开（`{ ...base, x: 1 }`，静态形状已知）、函数调用点展开（`fn(...xs)` 匹配尾部剩余参数）以及对象联合中的 `"prop" in obj` 类型缩窄。
- **正向验收**：嵌套展开、右值覆盖左值求值顺序、与不可变对象/数组引用隔离、`in` 缩窄访问可选或分支独有字段，与 Node 差分一致。
- **负向验收**：展开非数组/非对象、展开后静态形状不满足目标接口、对标量使用 `in` 均在编译期拒绝。

#### `S7.6`：`enum`、函数重载与模块默认导出/`export *`
- **核心交付**：支持确定性数字与字符串 `enum`（不含动态计算成员与反向映射隐式 `any`）；支持同文件函数重载签名与单一实现体检查；支持 `export default` / `import Foo from "./m.ts"` 与 `export * from "./sub.ts"`（含冲突导出检测）。
- **正向验收**：`enum` 与 `switch` 穷尽检查组合、多签名函数重载调用分派、默认导出与桶文件（barrel `export *`）跨模块构建通过。
- **负向验收**：`const enum` 或非常量表达式初始化（若暂不开放）给出明确错误码；`export *` 导出同名冲突报模块图冲突错误；重复 `export default` 编译期拒绝。

#### `S7.7`：工具链适配与 Stage 7 综合验收
- **核心交付**：升级 `tynel fmt` / `doc` / `lsp` / `debug` / `profile` / `test` 以完整支持 Stage 7 全部新语法；刷新 [兼容性矩阵](../language/compatibility.md)、[操作支持表](../reference/support.md)、[语言语义索引](../language/semantics/README.md) 与黄金快照；产出 `docs/validation/stage-7-errors-and-syntax.md`。
- **验收**：全量 `./tools/test`、`--test-fork`、`./bridge/tsgo/check`、`./bridge/go/check`、四目标 `CGO_ENABLED=0` 交叉编译、`./tools/clean-build` 与 `./tools/independent-run` 全绿。

## 5. 明确不在本阶段

- 不实现 `async` / `await`、`Promise`、事件循环或用户态并发（归属 Stage 8）；
- 不新增 `@tynel/net`、`@tynel/regex`、`@tynel/encoding` 或异步定时器（归属 Stage 8）；
- 不脱离 `typescript-go` Checker（自有 Semantic Layer 与 Type Checker 归属 Stage 9）；
- 不实现 `any`、`unknown`、装饰器、条件类型、映射类型、`infer`、JSX/TSX、`eval`、`bigint` 或 `npm` 兼容；
- 不将 Tier 2 目标在无真机运行证据时标为 `supported`（实机验证晋升 Tier 1 归属 Stage 10）；
- 不修改上游 Go `src/runtime`、`cmd/link` 或 `cmd/asm`；
- 本阶段**不启动编译器自举**（自举暂缓至 Stage 11）。

## 6. 主要风险与缓解

- **异常栈展开与 Go `panic`/`recover` 边界混淆**：如果直接把 Tynel `throw` 映射成无约束 Go `panic`，Go 运行时自身崩溃（如除零、栈溢出或内部 bug）可能被用户 `catch` 误截获。缓解方式：使用 Tynel 私有未导出哨兵包装类型（如 `tynelThrowSignal`），`catch` 生成代码仅拦截该私有类型，其他内部 `panic` 一律原样上抛为内部故障。
- **数据错误（退出码 `6`）与语言异常（`throw`）语义边界**：Stage 2–6B 已锁定数组越界与非法容量按数据错误退出 `6`。Stage 7 必须明确维持两者分界，避免破坏既有回归测试，待后续 RFC 评估是否提供显式越界异常模式。
- **`class` 继承虚表与 Go GC 可见性**：方法表指针和实例字段若使用 `unsafe.Pointer` 强转会危及 GC 扫描。缓解方式：沿用 Go Fork 受控强类型结构体与静态函数指针表，所有对象引用字段保持显式 Go 指针类型，并纳入 `GOGC=1` 压测。
