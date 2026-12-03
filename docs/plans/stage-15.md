# Stage 15 实施计划：Production Release & Bootstrap（正式发布与自举）

> 状态：已完成（2026-12-03，详见 [Stage 15 综合验收报告](../validation/stage-15-production-release-and-bootstrap.md)）
> 前置：Stage 11–14 全部退出门禁已满足（Stage 14 收口提交 `f12e00a`，详见 [Stage 14 综合验收报告](../validation/stage-14-production-toolchain.md)）
> 路线图：[ROADMAP.md](../../ROADMAP.md) 阶段 15（架构决策见 [ADR 0008](../decisions/0008-engineering-maturity-stages-and-quality-system.md)）

## 1. 阶段目标与验收重点

Stage 15 将正式发布准备与编译器核心自举收口在同一里程碑下，覆盖 [ROADMAP.md](../../ROADMAP.md) 定义的正式发布契约与 **15A–15D** 自举闭环：

1. **语言规范冻结与七维版本兼容承诺**：冻结 Language / Compiler / NIR Schema 6 / Runtime ABI v1&v2 / Native ABI v1 / Stdlib v1 / Toolchain v1 版本矩阵，并通过自动化测试锁定版本标识与确定性摘要。
2. **Stage 0（15A）与 Stage 1 纯 Tynel 编译器核心（15B）**：以当前 Go 实现的 `./bin/tynel` 为可信种子编译器（Stage 0），使用纯 Tynel 实现端到端编译器核心（Lexer → Parser → 符号/类型检查 → NIR Schema 6 JSON Lowering），产出可直接喂给 Go Fork 与 C99 双后端的标准 NIR Schema 6。
3. **Stage 2 连续自举固定点与差分一致性（15C）**：验证 Stage 1 产出的 NIR 通过 Go `nir.Verify` 与纯 Tynel `nir-checker` 双重校验，在 Go Fork 与 C99 双后端原生运行结果与 Stage 0 完全一致，并完成 Stage 1 → Stage 2 连续构建输出 SHA-256 一致性验证。
4. **可重复 Bootstrap 与全仓发布回归（15D）**：在 `GOGC=1` 与隔离构建下验证连续两次构建身份与输出摘要零漂移，并完成全仓核心包、五目标交叉构建与架构红线回归。

## 2. 工作包分解（`S15.0`–`S15.5`）

| ID | 工作包名称 | 状态 | 核心交付物与验收重点 |
| --- | --- | --- | --- |
| `S15.0` | Stage 15 正式发布与自举实施计划 | 已完成 | 本计划文档 |
| `S15.1` | 语言规范冻结、版本兼容矩阵与发布基线审计 | 已完成 | 新增 `docs/reference/release-v1-freeze.md` 与 `tests/bootstrap/release_freeze_audit_test.go`，锁定七维版本契约、`tynel version` 与发行清单兼容性 |
| `S15.2` | Stage 1 纯 Tynel 编译器核心（Lexer/Parser/Sema/NIR v6 Lower） | 已完成 | 新增 `tests/bootstrap/stage1_compiler/main.ts`，纯 Tynel 编写端到端编译器核心，将 Tynel 源码编译为合法 NIR Schema 6 JSON |
| `S15.3` | 15A–15D 连续自举验证、双后端执行与固定点一致性测试 | 已完成 | 新增 `tests/bootstrap/stage15_bootstrap_test.go`，验证 Stage 0 → Stage 1 连续编译、三重 NIR 校验、Go Fork/C99 双后端运行一致与可重复构建 |
| `S15.4` | 全仓发布前回归与五目标/架构红线总检 | 已完成 | 运行全仓核心包测试、五目标交叉构建、`tests/bootstrap` 与 `internal/archtest` 总回归 |
| `S15.5` | Stage 15 综合验收与全路线图收口 | 已完成 | 产出 `docs/validation/stage-15-production-release-and-bootstrap.md`，更新 `docs/plans/stage-15.md` 与 `ROADMAP.md` |
