# 0007 暂缓编译器自举：语言完备化与架构独立路线重规划

> 状态：已采纳（2026-12-01，基于 Stage 6B 收口 `b540983` 后的十维能力复盘）
> 关联：[ROADMAP.md](../../ROADMAP.md)、[LANGUAGE.md](../../LANGUAGE.md)、[ADR 0006](0006-bootstrap-readiness-language-and-stdlib.md)、[Stage 6B 综合验收报告](../validation/stage-6b-bootstrap-readiness.md)、[Stage 7 实施计划](../plans/stage-7.md)、[TypeScript 兼容性矩阵](../language/compatibility.md)

## 背景

截至 `b540983`（2026-11-30），Tynel 已按 [ADR 0006](0006-bootstrap-readiness-language-and-stdlib.md) 与 [Stage 6B 实施计划](../plans/stage-6b.md) 完成全部 14 个工作包（`S6B.0`–`S6B.13`），演进至 **NIR schema `4`**、**12 个内置标准库模块（`tynel-stdlib/1`）**、**196 项 Native ABI 绑定（`tynel-native-abi/1`）**与 **48 个全绿 Go 测试包**，并通过纯 Tynel 编写的 NIR 校验器与迷你 TS 前端美化器自举试金石差分验收。

按原路线图顺序，下一阶段为「编译器自举」。但在 Stage 6B 收口后，从「独立编程语言」与「编译器工程」两个维度对项目做全面复盘，暴露出九项尚未跨过成熟门槛的结构性差距：

| 领域 | 当前评价 | 主要问题 |
| --- | --- | --- |
| 语法系统 | 基础扎实 | 只开放部分 TypeScript 语法（缺 `class`、展开运算符、`enum`、重载、默认导出等） |
| 类型系统 | 部分独立 | 仍以 `typescript-go` Checker 为重要类型来源，尚未建立自有语义与类型检查层 |
| 中间表示 | 成熟 | 仍需随错误模型、类与并发演进并最终冻结 Schema 与语义契约 |
| 原生后端 | 成熟 | 深度依赖 Go Fork 与 Go IR，尚未验证后端抽象的可替换性 |
| 内存管理 | 过渡状态 | 仍直接使用 Go GC，部分逻辑对象布局与 Go 内部表示绑定 |
| 标准库 | 基础较完整 | 工程工具能力较强（`fs`/`json`/`crypto`/`process`），通用应用生态（网络、正则、异步定时、流式编解码）不完整 |
| 错误模型 | 尚未完备 | 没有语言级异常（`try`/`catch`/`finally`/`throw`）和栈展开机制 |
| 并发模型 | 未定义 | 没有 `async`/`await`、`Promise` 和用户态并发模型 |
| 跨平台 | 分层支持 | 只有 `darwin/arm64` 完成 Tier 1 实机验证，`linux/*` 与 `windows/amd64` 仍停留在 Tier 2 交叉编译验证 |
| 自举 | 前置条件通过 | 尚未实现完整编译器自举 |

如果在上述基础语言能力（错误模型、并发模型、类与高频语法、独立类型检查器、多端实机验证与运行时解耦）均未完备时立刻启动自举，将用一套过渡子集把编译器代码固化下来：后续每补齐一项核心语言语义或 ABI 契约，自举版编译器与种子编译器都需要同步返工，大幅放大维护成本，且背离 [ROADMAP.md](../../ROADMAP.md) 第 10.5 节「不要过早自举」的工程原则。

## 选项

### 1. 阶段推进策略

1. **立即按原计划启动编译器自举，在自举过程中顺带补齐异常、异步和自有类型系统**：把编译器迁移与语言核心语义设计耦合在一起，极易产生两套编译器双轨返工，且自举代码被迫采用无异常、无异步、无类的临时写法。
2. **保持 Stage 0–6B 历史不动，暂缓自举并重排后续路线为 Stage 7–10（语言完备化与架构独立），将编译器自举顺延至 Stage 11（推荐）**：Stage 7 原先尚未动工，不存在已发布标签或历史代码引用冲突；将「错误模型与核心语法」「并发模型与通用标准库」「独立类型系统与 NIR 冻结」「多平台 Tier 1 与运行时/后端解耦」作为四个独立可验收的主阶段推进，自举作为 Stage 11 暂缓，待语言与基础设施真正独立后再重启。

### 2. 四个新阶段的依赖排序

1. **先做独立类型系统（脱离 `tsgo` Checker），再补异常、类和异步**：在语言核心语法和运行时语义尚未定型时从零手写完整 TypeScript 类型检查器，意味着每增加一个特性（如 `class`、`try/catch`、`async/await`）都要同步修改类型推导、收窄与约束引擎，前期研发速度显著变慢。
2. **先语言语义与生态（Stage 7 错误与核心语法 → Stage 8 并发与通用标准库），再类型系统独立与 IR 冻结（Stage 9），最后跨平台实机验证与运行时/后端解耦（Stage 10）（推荐）**：
   - `try`/`catch`/`finally`/`throw` 是 `Promise` 拒绝传播和 `class` 构造失败的前置基础，因此 **Stage 7 必须早于 Stage 8**；
   - 借助锁定版 `tsgo` 快速走通 Stage 7–8 的语法与运行时语义后，核心语言面基本定型，此时在 **Stage 9** 一次性收口 Tynel 自有 Semantic Layer / Type Checker 并冻结 NIR 契约，返工成本最低；
   - 在 **Stage 10** 将 `linux/arm64`、`linux/amd64`、`windows/amd64` 全部推进到 Tier 1 实机验证（连同 Stage 7–8 新增的异常展开、异步 I/O 与 `@tynel/net` 一起验证），并完成 Runtime ABI v2 与后端抽象硬化。

### 3. 向后兼容与既有架构红线

1. **借引入语言级异常之机，破坏性重写现有 12 个 `@tynel/*` 标准库签名**：破坏 `tynel-stdlib/1` 向后兼容承诺，令 Stage 4–6B 既有测试和纯 Tynel 试金石大面积失效。
2. **新旧错误风格平滑共存，继续严守零业务 `.go`、零 JS 引擎、零 `src/runtime` 补丁红线（推荐）**：既有 `tynel-stdlib/1` 同步接口的扁平 `*Result<T>` 签名保持零破坏兼容；语言级 `try`/`catch`/`finally`/`throw` 与 `Error` 用于用户代码、类构造、新增异步/网络 API 以及未来 `tynel-stdlib/2` 演进评估；继续禁止在 Go 上游 `src/runtime`、`cmd/link`、`cmd/asm` 增加补丁（若 Stage 10 评估独立 GC 或新后端，另行通过 ADR 决策）。

## 决定

采用推荐方案，正式重规划 Stage 6B 之后的发展路线：

1. **暂缓编译器自举至 Stage 11**：保留 Stage 0–6B 全部已完成里程碑与不可变标签（包括 `b540983` 达成的自举前置试金石证据），短期内不启动 Stage 0 / Stage 1 / Stage 2 自举迁移。
2. **设立 Stage 7：错误模型与核心 TS 语法补齐**：落地语言级 `try`/`catch`/`finally`/`throw`、`Error` 栈展开与 **NIR schema `5`**，补齐 `class`（构造函数、字段/方法、访问控制、单继承、`implements`、`instanceof`）、展开运算符、`enum`、函数重载、默认导出与 `export * from`（详见 [Stage 7 实施计划](../plans/stage-7.md)）。
3. **设立 Stage 8：并发模型与通用生态标准库**：定义 Tynel 自己的 `Promise<T>`、`async`/`await` 与受控结构化并发（`@tynel/async`，不暴露 goroutine/channel），补齐 `@tynel/net`、`@tynel/regex`、`@tynel/encoding`、异步定时器与本地时区，并同步升级 `tynel test`/`debug`/`profile`。
4. **设立 Stage 9：类型系统独立化与 NIR 契约冻结**：构建 Tynel 自有 Semantic Layer 与 Type Checker，将 `bridge/tsgo` 降级为纯 Parser + 语法诊断提供方；按需开放交叉类型、`keyof`、索引访问类型、泛型约束/默认参数与核心工具类型；正式冻结长期稳定的 NIR 契约与一致性测试套件。
5. **设立 Stage 10：多平台 Tier-1 实机验证与运行时/后端解耦**：将 `linux/arm64`、`linux/amd64`、`windows/amd64` 升级为 Tier 1（`compile-and-run-verified`）；定义与 Go 内部表示解耦的 **Runtime ABI v2** 与内存/GC 边界抽象；硬化 `compiler/backend` 接口并通过最小非 Go 后端原型实证后端可替换性。
6. **确立 Stage 11（自举）重启门禁**：仅当 Stage 7–9 全部验收通过、NIR 契约已冻结且至少有两个 Tier 1 实机验证平台时，再重新评估并开启编译器核心自举。

## 影响

- [ROADMAP.md](../../ROADMAP.md) 更新第 5 节阶段划分（新增 Stage 7–10，自举顺延至 Stage 11 并标明暂缓与重启门禁）及当前基线说明。
- [TypeScript 兼容性矩阵](../language/compatibility.md) 与 [语言语义索引](../language/semantics/README.md) 的里程碑指针更新为「Stage 6B 已完成，下一阶段为 Stage 7（错误模型与核心 TS 语法补齐）；自举暂缓至 Stage 11」。
- 新增 [Stage 7 实施计划](../plans/stage-7.md) 与首项语言设计文档 [错误模型与栈展开 RFC](../language/semantics/errors.md)，作为进入 `S7.1` 实现的直接依据。
- 既有 `mvp/01-native-ir` 至 `mvp/06-compiler-mvp`、Stage 4 (`4cbc205`)、Stage 5 (`1274c89`)、Stage 6 (`64d12a9`) 与 Stage 6B (`b540983`) 历史记录保持不可变。

## 代价与风险

- **自举里程碑延后**：短期内编译器仍以 Go 实现为主；但换取的是更低的双轨维护成本以及真正面向完整 Tynel 语言的自举起点。
- **异常与异步对 Go Fork 后端的压力**：语言级 `try`/`catch`/`finally` 栈展开与 `async`/`await` 调度若设计不当，容易泄漏 Go `panic` 或 goroutine 语义；缓解方式是先在 `S7.1` 与 Stage 8 首包落盘独立语义 RFC，强制通过 NIR 显式表达并做 Node 差分和零 `src/runtime` 补丁审计。
- **自有 Type Checker 的复杂度（Stage 9）**：从零构建完整 TypeScript 7.0 Checker 风险过高；缓解方式是在 Stage 9 只实现 Tynel 语言规范范围内的类型系统（拒绝 `any`、动态 `eval` 与无边界元编程），并用全仓回归矩阵与 `tsgo` Checker 结果逐项差分迁移。

## 复评条件

出现以下任一情况时重新评估本决定：

- Stage 7 异常模型或 Stage 8 异步调度在零 `src/runtime` 补丁约束下遇到无法优雅解决的性能或栈映射瓶颈，需要通过新 ADR 调整 Go Fork 边界；
- 在 Stage 9 完成自有类型检查器之前，用户或实际工程场景已强烈需要多端 Tier 1 实机验证，可将 Stage 10 的跨平台 CI/实机验证子任务提前与 Stage 8/9 并行推进；
- 完成 Stage 7–9 后发现语言与 IR 契约已足够稳定，可评估是否在 Stage 10 运行时解耦的同时并行启动 Stage 11 自举试点。
