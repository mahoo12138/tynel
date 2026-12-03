# 0008 转向五个工程成熟阶段与六类编译器质量验证体系

> 状态：已采纳（2026-12-03，基于 Stage 10 收口与 `SEMA-M1`–`SEMA-M4` 基线 `2c4fb42`）
> 关联：[ROADMAP.md](../../ROADMAP.md)、[ADR 0007](0007-defer-bootstrap-and-language-completeness-roadmap.md)、[Stage 9 综合验收报告](../validation/stage-9-type-system-and-nir-freeze.md)、[Stage 10 综合验收报告](../validation/stage-10-multiplatform-and-backend-decoupling.md)、[Stage 11 实施计划](../plans/stage-11.md)

## 背景

截至 `2c4fb42`（2026-12-03），Tynel 已完成 [ADR 0007](0007-defer-bootstrap-and-language-completeness-roadmap.md) 规划的 Stage 7–10（语言级异常与 `class`/高频语法、异步 `Promise` 与 `@tynel/net`/`regex`/`encoding` 标准库、独立语义层 `compiler/sema` 与 NIR Schema 6 冻结、Runtime ABI v2 与零 Go Runtime 依赖的 C99 后端原型及五目标构建验证），并在代码审查修复后进一步推进了 `SEMA-M1`–`SEMA-M4` 独立语义覆盖。

此时 Tynel 已具备独立语言项目的雏形，但从生产级编译器工程标准审视，当前存在三项核心缺口：

1. **语义独立性尚未彻底证明**：`compiler/sema` 已具备结构子类型、协归纳递归比较、基础缩窄与标准库调用检查，但完整语义链路仍需彻底证明不依赖上游 `tsgo` Checker 结论，尤其要确保「不会错误接受非法程序」（Soundness），而非继续堆叠新的语法特性。
2. **运行时生产级可靠性尚未证明**：内存生命周期与所有权模型、异步取消、异常传播、资源释放与跨后端一致性，仍缺乏长时压力与 Sanitizer 实证。
3. **缺少系统的编译器质量验证体系**：现有测试主要围绕功能验收与端到端执行，缺少 Conformance、Differential（扩展维度）、Property-based、Fuzz、Metamorphic 与 Stress 六类系统化质量证据。

同时，社区与内部多次讨论是否应尽早重写 Go 后端或让 C99 后端接管全部生产编译，以加速「脱离 Go」与自举进程。若在语义与 Runtime ABI 尚未经过系统性质量验证前就投入大规模后端重写或启动自举，将把未暴露的语义缺陷与 ABI 变动成本放大到多套基础设施上。

## 选项

### 1. Stage 10 之后的演进主线

1. **继续按 TypeScript 语法特性推进，或按 ADR 0007 原计划直接重启编译器自举**：继续扩展语法面会掩盖语义健全性漏洞；在语义独立性、运行时可靠性与生产工具链未验证前启动自举，仍存在高返工风险。
2. **停止按语法特性扩张，转入五个工程成熟阶段（Stage 11–15），将编译器自举顺延至 Stage 15（推荐）**：按「Semantic Independence → Runtime Reliability → Backend & Platform Maturity → Production Toolchain & Ecosystem → Production Release & Bootstrap」依次加固工程地基，每阶段以可验证的质量证据而非语法数量作为出口门禁。

### 2. Stage 11 的核心验收导向

1. **以「支持更多 TypeScript 高级类型特性」作为 Stage 11 目标**：扩大类型系统表面积但无法证明既有规则健全，容易引入静默放行路径。
2. **以「证明已有类型系统不会错误接受程序」作为 Stage 11 最高优先级目标（推荐）**：明确 `tsgo` 仅作为语法与前端信息来源的边界，建立零静默放行审计、Flow State / 数据流与效果分析闭环，以及正向 / 负向 / 差分 / Property-based / Fuzz 验证体系。

### 3. Go Fork 后端与 C99 后端的长期分工

1. **立即启动 Go 后端重写，并推动 C99 后端承担全部生产任务**：Go Fork 已提供成熟的 SSA、代码生成、链接、GC、平台适配与优化基础设施，过早重写会消耗大量工程精力且无法解决当前的语义与运行时可靠性瓶颈。
2. **固定语言语义、NIR 与 Runtime ABI，Go Fork 继续承担成熟生产后端，C99 继续作为架构独立性验证与双后端差分后端（推荐）**：直到 NIR 与 Runtime ABI 经多后端差分与长时压测证明稳定后，再评估自研优化器、代码生成与链接基础设施。

## 决定

采用推荐方案，正式修订 [ADR 0007](0007-defer-bootstrap-and-language-completeness-roadmap.md) 中 Stage 10 之后的路线规划：

1. **进入五个工程成熟阶段（Stage 11–15）**：
   - **Stage 11（最高优先级）：Semantic Independence** —— 证明 Tynel 可独立完成名称解析、类型检查、控制流/数据流/效果分析与语义诊断，核心目标为「证明已有类型系统不会错误接受程序」（详见 [Stage 11 实施计划](../plans/stage-11.md)）。
   - **Stage 12：Runtime Reliability** —— 保证复杂程序长期运行时的正确性，覆盖内存生命周期与所有权模型、GC / 内存管理策略、Promise 与并发取消、异常传播、资源释放、长时压力测试与 Sanitizer / Fuzz 测试。
   - **Stage 13：Backend & Platform Maturity** —— 建立稳定可扩展的后端体系，覆盖 NIR 指令覆盖矩阵、Runtime ABI 正式规范、跨后端差分测试、多平台真实运行、Debug Information、优化正确性测试与二进制兼容性测试。
   - **Stage 14：Production Toolchain & Ecosystem** —— 让外部开发者可独立使用 Tynel 开发、测试、发布与维护软件，覆盖稳定包管理器、依赖锁文件、离线与可复现构建、LSP / Formatter、Debugger / Profiler、标准库稳定性与安全/供应链审计。
   - **Stage 15：Production Release & Bootstrap** —— 冻结语言规范与版本兼容承诺，交付发布工具链与跨平台发行，并完成 Stage 0 / Stage 1 / Stage 2 自举验证、连续构建一致性与真实项目反馈闭环。
2. **建立六类编译器质量验证体系**：在既有功能与端到端测试之外，系统引入 **Conformance Test、Differential Test、Property-based Test、Fuzz Test、Metamorphic Test、Stress Test**。Stage 11 优先落地 **Property-based Type System Testing**（含自反性、规则感知传递性、函数参数逆变、`never` 吸收、递归终止、类型替换保义与缩窄单调性）与前端/语义/NIR **Fuzz Testing**；Stage 12–13 持续扩张 **Differential Runtime Testing**（覆盖 stdout、stderr、退出码、异常、IEEE 754 浮点边界、UTF-16 字符串边界、内存生命周期与并发行为）。
3. **暂不重写 Go Fork 后端**：保留 Go Fork 作为成熟生产后端；C99 后端定位为架构边界验证、Runtime ABI 解耦验证与双后端差分基线，不为了证明「脱离 Go」而提前承担全部生产任务。

## 影响

- [ROADMAP.md](../../ROADMAP.md) 升级至 `0.7`：更新第 5 节为 Stage 11–15 五个工程阶段（原暂缓的 Stage 11 编译器自举顺延至 Stage 15），更新第 8.2 节测试体系纳入六类验证模型，并在第 10 节明确「不过早重写 Go 后端与 C99 后端定位」约束。
- 新增 [Stage 11 实施计划](../plans/stage-11.md)，作为下一阶段研发与验收的直接依据。
- 既有 Stage 0–10 的历史记录与验收报告保持不可变；`SEMA-M1`–`SEMA-M4` 作为 Stage 11 的前置基线纳入追踪。

## 代价与风险

- **新语法特性推进放缓**：在 Stage 11–12 期间不再以新增 TypeScript 语法特性作为主要里程碑，短期内兼容性矩阵覆盖率增幅有限；但可显著降低后续语义返工与运行时隐性缺陷。
- **自举里程碑继续后移至 Stage 15**：换取的是建立在健全类型系统、可靠运行时、成熟后端与可复现工具链之上的正式发布级自举，而非实验性自举。
- **Property-based 与 Fuzz 测试维护成本**：随机类型生成器容易对函数参数逆变等非平凡规则产生误报，因此属性断言必须严格锚定 Tynel 类型系统规范，而非套用过度简化的代数公理。

## 复评条件

出现以下任一情况时重新评估本决定：

- Stage 11 完成后发现某个真实核心场景必须补充少量语法特性才能完成 Conformance 或运行时验证，可通过窄范围 RFC 单独审批，但不改变整体工程阶段排序；
- Go Fork 上游演进或跨平台维护成本发生结构性恶化，且 NIR 与 Runtime ABI 已在 Stage 13 冻结稳定时，可启动评估自研后端或替代后端（如 LLVM / Cranelift / 增强版 C 后端）的生产化路线。
