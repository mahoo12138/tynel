# Stage 11 实施计划：Semantic Independence（语义独立性）

> 状态：已完成（2026-12-03，`S11.0`–`S11.5` 全部收口，详见 [Stage 11 综合验收报告](../validation/stage-11-semantic-independence.md)）
> 前置：Stage 10 已收口（详见 [Stage 10 综合验收报告](../validation/stage-10-multiplatform-and-backend-decoupling.md)）
> 路线图：[ROADMAP.md](../../ROADMAP.md) 阶段 11（架构决策见 [ADR 0008](../decisions/0008-engineering-maturity-stages-and-quality-system.md)）
> 关联：[语言宪章](../../LANGUAGE.md)、[类型系统语义 RFC](../language/semantics/type-system.md)、[NIR Schema 6 契约规范](../reference/nir-spec-v6.md)

## 1. 阶段目标与核心原则

Stage 11 是 Stage 10 之后的**最高优先级**阶段，核心目标是彻底证明 Tynel 能够独立完成**名称解析、类型检查、控制流/数据流/效果分析与语义诊断**，而不依赖上游 `typescript-go` Checker 的诊断结论。

本阶段坚持一条硬原则：

> **Stage 11 不以「支持更多类型特性」为目标，而以「证明已有类型系统不会错误接受程序（Soundness）」为目标。**

具体验收重点：

1. **独立语义测试不依赖 TypeScript Checker 的诊断结果**：在 `SyntaxOnly` / `TYNEL_CHECKER=sema` 模式下，全量语义诊断完全由 `compiler/sema` 产出；任何未支持的语法或类型构造必须显式拒绝，严禁静默放行。
2. **建立类型系统正向、负向与差分测试**：按 Tynel 类型规则构建系统化的正向接受用例、负向拒绝用例，以及 `compiler/sema` 与上游 `tsgo` Checker 的诊断差分测试，明确记录「有意一致」与「Tynel 有意更严格」的边界。
3. **明确 TS Checker 仅作为语法与前端信息来源的边界**：固化 `bridge/tsgo` → `compiler/frontend.Facts` → `compiler/sema` 的单向契约，确保语义裁决权 100% 归属 `compiler/sema`。
4. **建立 Flow State、数据流与效果分析**：将声明类型与当前流类型分离，系统处理变量重新赋值、属性/索引写入、循环回边与闭包别名导致的类型缩窄失效（invalidation），完善确定性赋值、控制流终止/可达性与基础效果分析。
5. **对类型系统进行健全性测试（含 Property-based 与 Fuzz）**：落地随机类型属性测试与编译器前端/语义/NIR Fuzz 套件，主动反证类型关系、替换、缩窄与终止性缺陷。
6. **架构红线不退让**：继续保持零业务 `.go` 源码生成、零内置 JS 引擎、`typescript-go` 严格隔离、零上游 Go `src/runtime`/`cmd/link`/`cmd/asm` 补丁、五目标 `CGO_ENABLED=0` 静态编译全绿。

## 2. 当前基线与已有前置成果（`2c4fb42`）

在进入 Stage 11 前，仓库已通过四笔 `SEMA-M1`–`SEMA-M4` 提交完成初步铺垫：

- `c98cfa0`（`SEMA-M1`）：`KindRef` 协归纳子类型比较、`AssignableToWithSubst` 与泛型字面量拓宽；
- `08baef7`（`SEMA-M2`）：可选链、控制流 `do-while` 终止性、`switch` 缩窄/穷尽性与显式 `LiteralValues`；
- `fd94043`（`SEMA-M3`）：变量初始化检查、标准库导入与调用检查、不透明句柄校验、未解析标识符诊断与完整诊断码；
- `2c4fb42`（`SEMA-M4`）：扩展 `tests/source/sema_independent_test.go` 独立语义端到端覆盖。

上述提交为 Stage 11 提供了可运行起点，但尚未完成：全路径零静默放行审计、完整 Flow State 失效与数据流/效果分析、Property-based 类型属性测试、Fuzz 语料与回归门禁，以及基于语义规范的 Conformance / Differential 验收矩阵。

## 3. 工作包分解（`S11.0`–`S11.5`）

| ID | 工作包名称 | 状态 | 核心交付物与验收重点 |
| --- | --- | --- | --- |
| `S11.0` | 五阶段路线图固化与 Stage 11 计划 | 已完成 | [ADR 0008](../decisions/0008-engineering-maturity-stages-and-quality-system.md)、更新 [ROADMAP.md](../../ROADMAP.md)（v0.7）、本计划文档 |
| `S11.1` | 前端边界硬化与 Sema 零静默放行审计 | 已完成 | 审计 `bridge/tsgo` 与 `compiler/sema/check.go` 跳过路径；修复 `Narrow` 不得扩大不可能值域；补齐函数值调用、非可调用值、算术/位/比较/一元运算符、`await` 上下文、基础类型属性/索引访问与标准库展开调用的显式拒绝诊断（`compiler/sema/soundness.go`、`soundness_audit_test.go`） |
| `S11.2` | Flow State、数据流与效果分析闭环 | 已完成 | 落地显式 `FlowState`（`Types`/`Assigned`/`Reachable`）、无初始值 `let` 的确定性赋值分析（`sema.definite-assignment`）与调用图不动点效果分析（`AnalyzeEffects`：`EffectMutate`/`EffectThrow`/`EffectAsync`/`EffectIO`，纯函数调用保缩窄），见 `compiler/sema/flow.go`、`flow_effect_test.go` |
| `S11.3` | Property-based 类型健全性测试与 Fuzz 套件 | 已完成 | 落地 `compiler/sema/property_test.go`（自反性、传递性、`never` 吸收、函数逆变、递归终止、替换保义、缩窄单调性）、`compiler/sema/fuzz_test.go`（`FuzzSemaTypeOperations`/`FuzzSemaCheckFacts`）与 `compiler/nir/fuzz_test.go`（`FuzzNIRDecodeAndVerify`），期间发现并修复 `sameExact` 嵌套字面量去重误删与未规约交叉类型等价缺陷 |
| `S11.4` | 语义 Conformance 与双轨 Differential 测试矩阵 | 已完成 | 新增 `tests/source/sema_conformance_diff_test.go`（7 组正向 Conformance 与 13 组 `TYNEL_CHECKER=sema` vs `default` 负向双轨差分矩阵，验证完全脱离 `tsgo` 语义诊断后的接受/拒绝一致性与明确 `sema.*` 诊断码） |
| `S11.5` | Stage 11 综合验收、全仓回归与收口 | 已完成 | 全仓核心包回归、独立语义正负向/Conformance/差分与 3 项 Fuzz 测试通过；产出 [Stage 11 综合验收报告](../validation/stage-11-semantic-independence.md) 并更新 `ROADMAP.md` 基线 |

## 4. `S11.3` Property-based 类型系统验证规则约束

随机生成类型时（例如对象类型 `{ x: number }` / `{ x: number; y: string }`、联合 `A | B`、交叉 `A & B`、函数类型、元组、字面量类型、只读修饰与递归引用 `KindRef`），必须按 Tynel 实际类型规则校验，不得盲目套用简化数学假设：

1. **自反性**：任意合法规范类型 `T` 满足 `AssignableTo(T, T)` 与类型等价自反性。
2. **规则感知传递性**：在不含隐式拓宽/不安全逃逸口的纯结构子类型子集上，若 `A <: B` 且 `B <: C`，验证 `A <: C`；对存在字面量拓宽或可选属性特例的规则，在属性测试中显式标注前提。
3. **函数型变正确性**：函数返回值协变、参数逆变（不能把函数子类型错误按参数协变验证）。
4. **`never` 吸收律**：`T | never` 等价于 `T`，`never` 可赋值给任意类型 `T`，非 `never` 类型不可赋值给 `never`。
5. **递归类型终止性**：任意有界深度的互递归 `KindRef` 类型在 `AssignableTo`、规范化与格式化中必须在有限步内终止，无栈溢出或死循环。
6. **类型替换保义**：满足泛型约束的替换 `S` 保持已有子类型与可调用关系，不因替换引入非法只读退化或空字符串字面量丢失。
7. **缩窄单调性**：任意合法类型守卫（`typeof`、判别字段、`in`、`instanceof`、`x is T`）产生的缩窄结果必须是原流类型的子集（或 `never`），不得扩大不可能的值域。

## 5. 退出门禁（Exit Criteria）

满足以下全部条件后，Stage 11 方可收口并进入 Stage 12（Runtime Reliability）：

- `S11.0`–`S11.5` 全部完成且有对应提交与测试证据；
- 关闭 `tsgo` Checker 语义诊断路径后，全仓 `go test ./...`、独立语义正负向矩阵与 Conformance 套件 100% 通过；
- `compiler/sema` 中不存在「未实现即静默返回无错误」的逃逸路径；
- Property-based 类型系统测试与 `compiler/sema` / `compiler/nir` Fuzz 测试在 CI 默认配置下稳定通过，零 panic、零死循环；
- 产出包含实际命令、时间戳与未覆盖项说明的综合验收报告 `docs/validation/stage-11-semantic-independence.md`。
