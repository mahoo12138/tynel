# Stage 16 实施计划：Language Baseline（语言与运行时能力基线重建）

> 状态：已完成（2026-12-04，详见 [Stage 16 综合审计报告](../validation/stage-16-language-baseline.md)）
> 规划基线：Stage 15 收口提交 `7c303eaf`，实际代码审计基线：`490f5f7`（含 Stage 15 收口后的 Dogfooding、CFG 健全性加固、条件/映射/模板字面量/递归类型、泛型类与可变参数元组、剩余解构与断言函数、访问器与泛型基类继承、静态迭代协议与生成器）
> 路线图：[ROADMAP.md](../../ROADMAP.md) 阶段 16–20

## 1. 阶段目标与定位

Stage 16 是 Tynel Language Evolution（Stage 16–20）的 P0 前置阶段，聚焦**以源码、测试和工具链实时输出为唯一事实来源**，重建可信、可审计、可持续更新的语言能力基线与兼容性矩阵，而非大规模新增语言特性。

本阶段围绕四维评估模型开展全面盘点：

| 维度 | 核心问题 |
| --- | --- |
| Grammar | TypeScript 语法能否被锁定前端识别；哪些属于 Tynel 扩展 |
| Type Semantics | 是否由 `compiler/sema` 独立定义、检查并给出稳定诊断 |
| Runtime Semantics | 是否具备明确的 Tynel 运行时行为、资源释放与错误契约 |
| Backend / Platform | NIR Schema 6、Go Fork 生产后端、C99 差分后端及目标平台是否具备对应能力 |

## 2. 工作包分解（`S16.1`–`S16.4`）

| ID | 工作包名称 | 状态 | 核心交付物与验收重点 |
| --- | --- | --- | --- |
| `S16.1` | TypeScript Grammar Inventory | 已完成 | 盘点 `typescript/v7.0.2` 语法产生式在 `bridge/tsgo`、`compiler/capability`、`compiler/lower` 的真实状态（`parsed`/`typed`/`lowered`/`runnable`），区分纯类型、可擦除与运行时构造，独立登记 Tynel 扩展，核实未实现语法均由稳定 `cap.*` 诊断拒绝而非崩溃或静默降级 |
| `S16.2` | Type System Inventory | 已完成 | 审计 `compiler/sema`（`types.go`、`type_eval.go`、`check.go`、`flow.go`、`soundness.go`）已独立裁决的类型构造、控制流缩窄、类型计算预算（`maxEvalDepth = 64`、`maxTemplateExpansion = 128`、`maxTypeDepth = 32`、`maxTypeNodes = 4096`）以及 `any` / `unknown` / `as` / `satisfies` 逃逸边界，明确 Stage 17 剩余缺口 |
| `S16.3` | Runtime Capability Inventory | 已完成 | 盘点 `runtime/*`（18 个运行时包）与 `compiler/stdlib`（16 个 `@tynel/*` 模块、249 项 Native ABI 绑定）对照 Go Runtime 能力域（GC、调度/任务、Channel/Select、同步原语、Atomic、Timer/Ticker、网络、FS/进程/时间、诊断观测）的覆盖与缺口，作为 Stage 19 API 设计基线 |
| `S16.4` | Compatibility Matrix & Specification Alignment | 已完成 | 重写 `docs/language/compatibility.md`（纳入四维矩阵与三大盘点表），同步 `LANGUAGE.md`、`ROADMAP.md`、`docs/reference/support.md`、`docs/language/semantics/README.md`，沉淀 TypeScript 基线升级回归流程，产出 `docs/validation/stage-16-language-baseline.md` |

## 3. 验收标准

- 兼容性矩阵与当前源码（`490f5f7`）、测试结果及 `./bin/tynel dump` 实时导出完全一致；
- 所有已知 TypeScript 核心语法构造均有明确状态（`supported` / `syntax-only` / `planned` / `rejected` / `deferred` / `not-targeted`），不使用含糊的「部分支持」掩盖阻塞层；
- Tynel 自有扩展（如 `@tynel/*` 标准库、品牌集合类型、独立退出码契约）均单独登记，不与原生 TypeScript 语法混淆；
- Runtime 能力矩阵清晰区分「Go Runtime 底层已有」「Tynel 当前已暴露」与「Stage 19 待设计/开发」三层；
- 明确标注 Stage 15 收口后已提前落地的 Stage 17/18 能力及剩余真实缺口，为 Stage 17–20 排期提供准确输入。
