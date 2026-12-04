# Tynel 语言宪章

> 文档版本：1.0（Stage 16 基线对齐）  
> 状态：Stage 16 修订，涵盖语言定位、四维兼容性政策与 Stage 16–20 演进治理  
> 适用基线：Tynel v0.1.0（Stage 15 收口提交 `7c303eaf`，Stage 16 代码审计基线 `490f5f7`，2026-12-04）  
> 长期路线：[ROADMAP.md](ROADMAP.md)

## 1. 目的

本文规定 Tynel 作为一门语言长期要做什么、不做什么，以及语法、类型、运行时和后端/平台兼容性怎样分别判断。它回答方向问题，不替代逐项语言行为规范；具体语义以[兼容性矩阵](docs/language/compatibility.md)、[语义索引](docs/language/semantics/README.md)、[v1 版本冻结规范](docs/reference/release-v1-freeze.md)、参考文档和测试为准。

## 2. 语言定位

Tynel 的长期定位是：**TypeScript 语法超集（TypeScript Syntax Superset），基于 Go Runtime 构建并扩展 Tynel Runtime 能力，拥有独立语言规范与自有语义引擎，面向原生编译并支持编译器核心自举。**

长期链路是：

```text
TypeScript 语法
      │
      ▼
Tynel 语义
      │
      ▼
Tynel IR
      │
      ▼
Tynel 维护的工具链
      │
      ▼
原生可执行文件
      │
      ▼
编译器核心自举
```

Tynel 不是 TypeScript 子集的临时转译器，也不是 Go 编译器的语法适配层。Go 当前提供成熟的编译、链接、运行时和平台能力；这些能力可以被长期复用，但不能反过来决定 Tynel 的公共语言设计。

## 3. 长期承诺

### 3.1 TypeScript 语法是长期入口

Tynel 持续以 TypeScript 语法作为开发者编写程序的主要方式。新增字符串、数组、对象、泛型、函数类型、类和异步等能力时，优先沿用 TypeScript 已有的语法表达，不为了后端实现方便另造不兼容的表层语法。

对尚未实现的语法或语言特性，编译器必须给出明确诊断，并在兼容性矩阵中标记状态。不得悄悄改变源码含义，也不得把当前未支持写成永久不支持。

### 3.2 三种兼容性分开管理

「兼容 TypeScript」不是单一承诺。Tynel 分别记录三层：

| 兼容层次 | 含义 | 长期目标 |
| --- | --- | --- |
| 语法兼容 | 能识别 TypeScript 的词法、语法结构和类型语法 | 以锁定的 TypeScript 版本为基线，持续扩大覆盖面 |
| 类型系统兼容 | 对接口、类型别名、联合、泛型、结构类型等给出类型检查结果 | 分阶段实现。以 Tynel 语言规范为准，不复刻 TypeScript Checker 的全部内部规则 |
| 运行时语义兼容 | 程序执行时的数值、字符串、对象、异常、求值顺序等行为与 JavaScript / TypeScript 生态的对应关系 | 按特性逐项决定。明确兼容的行为和有意不同的行为 |

TypeScript 主要定义类型语法和类型检查，把运行时行为交给 JavaScript。Tynel 必须把所用部分变成自己的语言规范，因此语法可以保持熟悉，运行时必须有明确、可测试的 Tynel 定义。

### 3.3 Tynel 拥有自己的语言语义

上游 TypeScript Parser、Checker 和 `typescript-go` 可以提供语法树与类型事实，但不能成为 Tynel 语义的最终裁判。Tynel 必须明确规定：

- 类型之间的关系、可赋值规则和类型推断边界；
- 表达式求值顺序、短路行为、控制流与作用域；
- `number`、`string`、`boolean`、数组、对象等值类型的表示和行为；
- 函数调用、闭包、模块初始化、异常和异步执行规则；
- 内存分配、对象身份、可变性、垃圾回收及跨语言调用边界。

上游对象只能在受控会话内使用。NIR 及后续阶段只消费 Tynel 自有数据，不保存 Go `ir.Node`、Go 类型对象或 TypeScript Checker 句柄。

### 3.4 Go 是基础设施来源，不是语言边界

Tynel 可以长期维护自己的 Go Toolchain Fork，修改编译器、运行时、链接器和平台适配逻辑。但 Go 的公共语言 API 不能成为 Tynel 的标准库 API。

例如，Tynel 的文件、网络、时间和并发 API 不应直接暴露 `io.Reader`、`os.File`、`context.Context`、goroutine 或 channel 等 Go 语言概念。底层可以借用 Go 实现，公共契约由 Tynel 定义。

### 3.5 标准库由 Tynel 定义

标准库的公共 API 由 Tynel 的 TypeScript 声明和语义决定，而不是对 Go 包的薄包装。实现可以分为可移植的 Tynel 代码和原生 Runtime 两层，但用户只依赖 `@tynel/*` 这样的 Tynel 模块，不感知底层是否由 Go 实现。

### 3.6 自举分层推进

自举分为编译器核心自举和完整工具链自举两个层次。编译器主要实现可以由 Tynel 编写，不代表汇编器、链接器、系统库和平台 SDK 也必须由 Tynel 重写。

是否自举成功，以 Bootstrap 过程、Stage 0 / Stage 1 / Stage 2 的连续编译、测试一致性和干净环境重建来判断，不以仓库里是否出现用 Tynel 编写的编译器代码来判断。

## 4. 文档体系与效力

| 文档 | 职责 | 性质 |
| --- | --- | --- |
| [ROADMAP.md](ROADMAP.md) | 长期阶段、工作顺序和验收框架 | 规划，不承诺日期 |
| `LANGUAGE.md` | 语言方向、兼容政策和决策流程 | 政策 |
| [兼容性矩阵](docs/language/compatibility.md) | 每项 TypeScript 能力的当前状态和阻塞层 | 状态索引 |
| [语义索引](docs/language/semantics/README.md) | 已定义与未定义语义的规范入口 | 规范入口 |
| [决策记录](docs/decisions/) | 影响语言、IR、ABI 或兼容性的设计决定 | 决策依据 |
| [SPEC.md](SPEC.md) | 首版 MVP 的范围契约 | 历史范围契约 |
| [参考文档](docs/reference/) | 当前实现的行为、协议和错误码 | 描述性参考 |
| [验证记录](docs/validation/) | 实际执行的命令、结果和时间 | 证据 |

发生冲突时，按以下顺序判断：

1. 当前可执行行为以源码、测试和验证记录为准；
2. 长期方向以本文和路线图为准；
3. 实现细节、后端布局和上游内部对象不自动成为语言语义；
4. 尚未记录的语义视为未定义，必须通过 RFC 或 ADR 补齐，不能从某个后端的偶然行为反推。

## 5. 兼容性政策

### 5.1 版本基线

当前基线由锁文件与 [v1 版本冻结规范](docs/reference/release-v1-freeze.md) 固定：

| 项目 | 基线 |
| --- | --- |
| TypeScript 语法前端 | `microsoft/typescript-go` 标签 `typescript/v7.0.2`，提交 `2bd066d87f5b` |
| Go 工具链 | `tynel-toolchain/1`（上游 `go1.27.3`，零 `src/runtime` 补丁） |
| 中间表示与 ABI | NIR Schema 6（`tynel-nir/6`）、`tynel-runtime-abi/1` & `2`、`tynel-native-abi/1`（249 项绑定） |
| 标准库 | `tynel-stdlib/1`（16 个 `@tynel/*` 模块） |
| 原生目标 | Tier 1 实机验证：`darwin/arm64`；Tier 2 交叉编译：`linux/arm64`、`linux/amd64`、`windows/amd64` |
| 语言里程碑 | v0.1.0 / Stage 16 Language Baseline（代码基线 `490f5f7`） |

`typescript/v7.0.2` 是语法与诊断的参考版本，不等于 Tynel 承诺 TypeScript 7.0 的全部类型规则或 JavaScript 运行时行为。升级前端基线时，必须先运行语法与诊断回归、更新兼容性矩阵，再决定是否跟随。

### 5.2 状态词汇

兼容性矩阵统一使用以下状态，不再使用含义不清的「部分支持」：

| 状态 | 含义 |
| --- | --- |
| `supported` | 语法、Tynel 类型规则和原生运行时语义均通过对应验收 |
| `syntax-only` | 能识别语法，但尚不能生成可执行程序，也没有稳定的拒绝路径 |
| `planned` | 已确定方向，尚未实现 |
| `rejected` | 当前明确拒绝，诊断稳定，有错误码 |
| `deferred` | 技术方向未定，等待 RFC |
| `not-targeted` | 明确不属于当前语言目标 |

一个能力可以同时「当前 `rejected`」和「长期 `planned`」。矩阵同时记录当前行为和长期方向；两者不一致时，以矩阵的状态说明为准。必须说明某个能力卡在哪一层：语法、类型规则还是运行时。

### 5.3 什么才算支持

只有 Parser 能解析，不算语言特性完成。新增能力至少需要：

- 解析成功用例；
- 类型正确用例；
- 类型错误用例；
- 运行时行为用例；
- 与其他特性的组合回归用例；
- 在兼容性矩阵和语义索引中登记状态与规范入口。

「已实现」和「已验证」分开记录。测试没有执行、环境缺失或只覆盖单一平台时，不能标记为 `supported`。

### 5.4 不静默改变语义

修复实现、升级前端或调整后端时，不得让同一段源码在不同版本下产生未记录的不同行为。会改变可观察语义的改动，必须先有 ADR 或 RFC，并更新兼容性矩阵、语义索引和差分测试。

完成标签不可移动。后续文案修订使用独立文档提交；实验结果仍指向原标签。

## 6. 版本模型

以下版本分别维护，不用一个版本号混合表达所有兼容性：

| 版本 | 内容 |
| --- | --- |
| Language Version | 语言语法和语义版本 |
| Compiler Version | 编译器实现版本 |
| NIR Schema Version | 中间表示协议版本 |
| Runtime ABI Version | 用户程序与 Runtime 的调用契约版本 |
| Standard Library Version | 标准库公共 API 版本 |
| Toolchain Version | Go Fork、目标工具、链接器和平台 SDK 的组合版本 |

它们可以有关联，但各自的兼容承诺分别记录。

## 7. 决策流程

### 7.1 什么时候需要 ADR

以下改动先记录决策，再实现：

- 改变语言语义或类型规则；
- 改变 NIR schema、验证规则或序列化兼容性；
- 改变 Runtime ABI、对象布局或内存模型；
- 改变 TypeScript 或 Go 的版本基线；
- 改变某个能力的兼容性状态；
- 新增标准库公共模块或原生绑定接口；
- 引入会影响多个子系统的工具链补丁。

### 7.2 什么时候需要 RFC

跨阶段、跨子系统、会持续影响用户代码的方案使用 RFC 讨论，例如字符串编码与索引单位、对象与数组表示、泛型实现策略、异常模型、异步调度和自举顺序。RFC 形成结论后，用 ADR 固化最终决定。

### 7.3 决策记录的最低内容

沿用 [0001](docs/decisions/0001-target-darwin-arm64.md) 的结构：背景、选项、决定、影响、代价与风险、复评条件。决策必须说明它约束哪些子系统、需要哪些测试，以及什么情况下重新评估。

### 7.4 变更与验收

影响实现的决策落地后，需要：

1. 更新本文或对应语义文档；
2. 更新兼容性矩阵；
3. 增加正向、负向和边界用例；
4. 运行受影响回归并保存验证记录；
5. 确认旧完成标签和实验历史没有被改写。

## 8. 当前基线：v0.1.0 / Stage 16 Language Baseline

截至 2026-12-04（Stage 15 收口 `7c303eaf`、Stage 16 审计基线 `490f5f7`），Tynel 已从历史 `mvp/06-compiler-mvp` 演进为完整的原生编译器工程骨架：

- **独立语义层**：`compiler/sema`（支持 `TYNEL_CHECKER=sema` 独立检查），覆盖结构子类型、递归类型、判别联合、交叉类型、`keyof`、索引访问、条件类型/`infer`、映射类型与 Key Remapping、模板字面量类型、可变参数元组、泛型函数/接口/别名/类/方法及控制流缩窄；
- **核心语言能力**：字符串与模板插值、静态对象/数组/元组、解构与 `...rest`/展开、闭包、`class`（继承、抽象类、访问器、泛型基类、`instanceof`）、`enum`、重载、`try`/`catch`/`finally`/`throw` 与 `Error`、`async`/`await` 与 `Promise<T>`、静态 `[Symbol.iterator]()` 与同步生成器 `function*`/`yield`/`yield*`；
- **标准库与双后端**：16 个 `@tynel/*` 内置模块（249 项 Native ABI 绑定）、Go Fork 生产后端与 C99 差分后端、完整开发工具链（`init`/`pkg`/`fmt`/`check`/`test`/`doc`/`lsp`/`build`/`run`/`debug`/`profile`）及编译器核心自举闭环。

逐项能力与 Stage 17–20 剩余缺口以[兼容性矩阵](docs/language/compatibility.md)与 [Stage 16 综合审计报告](docs/validation/stage-16-language-baseline.md)为准。

## 9. 不承诺的事项

- 不承诺完整 TypeScript 类型系统兼容；
- 不承诺完整 JavaScript 运行时兼容；
- 不承诺 Node.js API、npm 生态或现有 JavaScript 包的直接运行；
- 不承诺任意 Go 包可以作为用户 API 导入；
- 不承诺所有平台同时可用；
- 不承诺在语义、ABI 或标准库稳定前实现自举。

## 10. 复评条件

出现以下情况时重新评估本文：

- 升级 TypeScript 或 Go 基线；
- 开始字符串、对象、数组等基础值类型的设计；
- 引入标准库公共 API 或 Native ABI；
- 开始 Go Toolchain Fork 的实质性修改；
- 开始编译器自举；
- 发现某个实现细节正在未经记录地决定用户可见语义。
