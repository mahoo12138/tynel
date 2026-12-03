# Stage 13 实施计划：Backend & Platform Maturity（后端与平台成熟度）

> 状态：已完成（2026-12-03，详见 [Stage 13 综合验收报告](../validation/stage-13-backend-and-platform-maturity.md)）
> 前置：Stage 12（Runtime Reliability）已收口（`11d0c65`，详见 [Stage 12 综合验收报告](../validation/stage-12-runtime-reliability.md)）
> 路线图：[ROADMAP.md](../../ROADMAP.md) 阶段 13（架构决策见 [ADR 0008](../decisions/0008-engineering-maturity-stages-and-quality-system.md)）
> 关联：[NIR Schema 6 契约规范](../reference/nir-spec-v6.md)、[Runtime ABI v2 规范](../reference/runtime-abi-v2.md)

## 1. 阶段目标与战略边界

Stage 13 的核心目标是建立稳定、可扩展、可差分验证的多后端实现体系。按 [ADR 0008](../decisions/0008-engineering-maturity-stages-and-quality-system.md)，本阶段坚持：

> **在 NIR 与 Runtime ABI 彻底稳定前，不提前重写 Go Fork 后端；Go Fork 继续承担成熟生产后端角色，C99 后端继续承担架构独立性验证与双后端差分验证角色。**

验收重点：

1. **NIR 指令覆盖矩阵**：自动校验 `gofork` 与 `c99` 两个后端的 `FeatureMatrix` 完整性，确保不支持的 NIR 操作在构建前产出结构化能力诊断。
2. **Runtime ABI 正式规范与兼容性**：验证 Runtime ABI v1/v2 向后兼容与确定性 C99 头文件导出，确保零 Go 内部类型泄漏。
3. **全维度后端差分测试（Go Fork vs C99）**：不仅比较 `stdout`，还比对退出码（含数据错误 `6`、未捕获异常 `8`）、`stderr`、IEEE 754 浮点边界、UTF-16 字符串边界与异常控制流。
4. **优化正确性与 Metamorphic 测试**：通过语义等价变换（死代码插入、循环重写、常量提取、代数恒等变换）以及 C99 `-O0` vs `-O2` 对比，验证代码生成与优化前后语义一致。
5. **Debug Information、多平台构建与二进制兼容性**：验证 DWARF / 符号映射、五目标 Mach-O / ELF / PE 二进制格式与构建身份确定性。

## 2. 工作包分解（`S13.0`–`S13.5`）

| ID | 工作包名称 | 状态 | 核心交付物与验收重点 |
| --- | --- | --- | --- |
| `S13.0` | Stage 13 后端与平台成熟度实施计划 | 已完成 | 本计划文档 |
| `S13.1` | NIR 指令覆盖矩阵自动审计与前置诊断测试 | 已完成 | 新增 `internal/backend/nircheck/matrix_audit_test.go`，自动审计 `gofork`/`c99` 对 NIR Schema 6 核心类型/语句/表达式的显式分级声明，并验证不支持特性的构建前置能力拒绝（`backend.unsupported-nir-feature`） |
| `S13.2` | 全维度双后端差分测试（Go Fork vs C99） | 已完成 | 新增 `tests/source/backend_diff_extended_test.go`，覆盖 stdout、stderr、退出码（0 / 6 / 8）、未捕获异常、数组越界、IEEE 754 浮点边界与 UTF-16 代理对边界 |
| `S13.3` | Metamorphic 语义等价变换与优化正确性测试 | 已完成 | 新增 `tests/source/metamorphic_test.go`，验证死代码插入、`for`/`while` 等价重写、常量提取与代数恒等变换在双后端下输出完全一致，并验证 C99 `-O0` vs `-O2` 优化一致性 |
| `S13.4` | Debug Info、ABI 兼容性与五目标二进制验证 | 已完成 | 新增 `tests/native/platform_maturity_test.go`，验证构建身份确定性、Debug 构建 DWARF/符号解析、Runtime ABI v1/v2 向后兼容及五目标（Mach-O/ELF/PE）交叉构建校验 |
| `S13.5` | Stage 13 综合验收、全仓回归与收口 | 已完成 | 产出 `docs/validation/stage-13-backend-and-platform-maturity.md`，更新 `docs/plans/stage-13.md` 与 `ROADMAP.md` 基线 |
