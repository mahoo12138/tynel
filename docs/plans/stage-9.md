# Stage 9 实施计划：类型系统独立化与 NIR 契约冻结

> 状态：已完成（2026-12-02）—— `S9.0`–`S9.6` 全部落地并通过综合验收，详见 [Stage 9 综合验收报告](../validation/stage-9-type-system-and-nir-freeze.md)
> 前置：Stage 8 已收口（`05e5d74`，NIR schema `6`，16 个内置标准库模块，249 项 Native ABI 绑定，详见 [Stage 8 综合验收报告](../validation/stage-8-concurrency-and-stdlib.md)）
> 路线图：[ROADMAP.md](../../ROADMAP.md) 阶段 9（架构决策见 [ADR 0007](../decisions/0007-defer-bootstrap-and-language-completeness-roadmap.md)）
> 关联：[语言宪章](../../LANGUAGE.md)、[类型系统语义 RFC](../language/semantics/type-system.md)、[兼容性矩阵](../language/compatibility.md)

## 1. 阶段目标与底线

Stage 9 的核心目标是建立 Tynel 自己的独立语义层（`compiler/sema`），减少并验证脱离 `typescript-go` Checker 的语义裁决能力，按需开放高频高级类型演算，并正式冻结长期稳定的 NIR Schema `6` 契约：

- **独立语义层 `compiler/sema`**：纯 Go 实现，零 `tsgo` 内部对象依赖，仅消费 `compiler/frontend.Facts` 与 `compiler/source.Snapshot`，独立完成结构子类型判定、泛型替换、只读赋值校验、控制流返回路径与判别联合穷尽性分析；
- **用户类型守卫与高级类型**：支持 `x is T` 用户类型守卫缩窄、交叉类型 `A & B`、`keyof T`、索引访问 `T[K]`、泛型约束（`extends`）与默认类型参数，以及 `Partial`、`Required`、`Pick`、`Record`、`Omit`、`Readonly` 等工具类型——全部在编译期消解为规范 NIR 类型，零运行时开销；
- **`tsgo` Checker 脱钩实证**：在 `bridge/tsgo/_adapter` 中增加 `SyntaxOnly` 解析模式（跳过 `GetSemanticDiagnostics`），通过双轨与独立语义层回归测试证明核心类型裁决可由 `compiler/sema` 独立完成；
- **NIR Schema 6 长期契约冻结**：正式固化 NIR Schema `6` 协议版本、操作码全集、类型系统不变式与 `v1`–`v5` → `v6` 迁移矩阵，建立前后端解耦一致性测试套件；
- **架构红线不退让**：继续保持零业务 `.go` 源码生成、零内置 JS 引擎、`typescript-go` 严格隔离、零上游 Go `src/runtime` / `cmd/link` / `cmd/asm` 补丁、`GOGC=1` 与四目标 `CGO_ENABLED=0` 静态编译全绿。

## 2. 工作包分解（`S9.0`–`S9.6`）

| ID | 工作包名称 | 直接依赖 | 核心交付物 |
| --- | --- | --- | --- |
| `S9.0` | Stage 9 实施计划、类型系统 RFC 与 `S9.1` 规格 | Stage 8（`05e5d74`） | 本计划、[类型系统语义 RFC](../language/semantics/type-system.md)、[S9.1 规格](../specs/s9-01-semantic-layer/spec.md) |
| `S9.1` | Tynel 自有语义层 `compiler/sema` 核心引擎 | `S9.0` | `compiler/sema`（结构子类型、协归纳递归比较、只读/作用域校验、控制流返回与判别联合穷尽性检查）与单元测试 |
| `S9.2` | 用户类型守卫 `x is T` 与增强控制流缩窄 | `S9.1` | `tsgo` 适配包提取类型谓词、`frontend.Declaration.TypePredicate`、`sema`/`capability`/`lower` 缩窄支持与端到端测试 |
| `S9.3` | 高级类型演算与内置工具类型 | `S9.1` | `A & B` 交叉合并、`keyof T`、`T[K]`、泛型约束/默认类型参数、`Partial`/`Required`/`Pick`/`Record`/`Omit`/`Readonly` 端到端实测 |
| `S9.4` | 管线集成与 `tsgo` Checker 脱钩模式 | `S9.1`–`S9.3` | `tsgo` `SyntaxOnly` 模式、`compiler/sema` 管线集成、独立语义诊断回归测试 |
| `S9.5` | NIR Schema 6 长期契约冻结与一致性套件 | `S9.4` | `compiler/nir` 冻结标记、`docs/reference/nir-spec-v6.md`、`compiler/nir/conformance_test.go` |
| `S9.6` | Stage 9 综合验收与收口 | `S9.5` | 刷新兼容矩阵与快照、全仓回归、四目标编译、`docs/validation/stage-9-type-system-and-nir-freeze.md` |
