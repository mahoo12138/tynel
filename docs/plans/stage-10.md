# Stage 10 实施计划：多平台 Tier-1 实机验证与运行时/后端解耦

> 状态：已完成（2026-12-02）—— `S10.0`–`S10.5` 全部收口，详见 [Stage 10 综合验收报告](../validation/stage-10-multiplatform-and-backend-decoupling.md)
> 前置：Stage 9 已收口（`bebc7bf`，独立语义层 `compiler/sema`、`tsgo` `SyntaxOnly` 脱钩模式、NIR Schema 6 长期契约冻结 `tynel-nir/6-frozen`，详见 [Stage 9 综合验收报告](../validation/stage-9-type-system-and-nir-freeze.md)）
> 路线图：[ROADMAP.md](../../ROADMAP.md) 阶段 10（架构决策见 [ADR 0007](../decisions/0007-defer-bootstrap-and-language-completeness-roadmap.md)）
> 关联：[NIR Schema 6 契约规范](../reference/nir-spec-v6.md)、[Runtime ABI v2 规范](../reference/runtime-abi-v2.md)

## 1. 阶段目标与底线

Stage 10 的核心目标是切断 Tynel 逻辑内存模型、Runtime ABI 与 Go 内部表示的强绑定，实证 NIR Schema 6 可由非 Go 原生后端独立编译为无 Go Runtime 依赖的原生可执行文件，并建立覆盖多目标平台（`darwin/arm64`、`darwin/amd64`、`linux/amd64`、`linux/arm64`、`windows/amd64`）的自动化构建与 Tier-1 验证体系：

- **Runtime ABI v2（`tynel-runtime-abi/2`）**：在 100% 保持 `tynel-runtime-abi/1` 向后兼容的基础上，定义与 Go 内部布局解耦的对象头、UTF-16 字符串、动态切片、判别联合、闭包、错误对象、Promise 句柄与显式分配器/GC 边界抽象，并支持确定性导出标准 C99 头文件（`abi.EmitCHeader()`）。
- **多后端注册与窄接口硬化**：在 `compiler/backend` 中提供后端注册表与中立能力描述符（`Capabilities`），支持构建管线按名称（`gofork`、`c99` 等）切换后端，不泄漏任何 Go 内部类型。
- **非 Go 原生后端原型（`internal/backend/c99`）**：直接消费冻结的 NIR Schema 6 快照，经由 C99 + 系统原生 `cc` 编译链接为**零 Go Runtime 依赖**的原生可执行文件，覆盖核心算术（含 IEEE 754 `-0`/`+Inf`/`-Inf`/`NaN`）、布尔、UTF-16 字符串、对象、数组、元组、联合、控制流、函数与递归，并与 `gofork` 后端逐字节差分验证。
- **多平台交叉构建与 Tier-1 验证流水线**：实测跨五目标（`darwin/arm64`、`darwin/amd64`、`linux/amd64`、`linux/arm64`、`windows/amd64`）真实 Tynel 程序构建并校验 Mach-O / ELF / PE 二进制格式头与架构标识；交付标准化 Tier-1 多端实机 CI 流水线（`.github/workflows/tier1-matrix.yml`）与验证脚本（`tools/verify-targets`），诚实区分本机已实机运行目标与待 CI 容器/Runner 实机验证目标。
- **架构红线不退让**：零业务 `.go` 源码生成、零内置 JS 引擎、`typescript-go` 严格隔离、零上游 Go `src/runtime` / `cmd/link` / `cmd/asm` 补丁、100% Go GC 可见与五目标 `CGO_ENABLED=0` 静态编译全绿。

## 2. 工作包分解（`S10.0`–`S10.5`）

| ID | 工作包名称 | 状态 | 提交 | 核心交付物 |
| --- | --- | --- | --- | --- |
| `S10.0` | Stage 10 实施计划与 Runtime ABI v2 规范 | 已完成 | `e156214` | 本计划、[Runtime ABI v2 规范](../reference/runtime-abi-v2.md) |
| `S10.1` | Runtime ABI v2 契约模型与 C99 头文件导出 | 已完成 | `ffcd44c` | `compiler/abi/v2.go`、`compiler/abi/v2_test.go`（零 Go 内部类型泄漏校验与确定性 C99 ABI 头生成） |
| `S10.2` | `compiler/backend` 多后端注册表与构建路由 | 已完成 | `389c776` / `ef10bc7` | `compiler/backend/registry.go`、`internal/build` 多后端选择（`Options.BackendName` / `TYNEL_BACKEND`） |
| `S10.3` | 非 Go 原生 C99 后端原型与双后端差分测试 | 已完成 | `dbf3481` | `internal/backend/c99`（NIR v6 → C99 → 零 Go 原生二进制）、`internal/backend/c99/c99_test.go`、`tests/source/backend_diff_test.go` |
| `S10.4` | 五目标二进制构建校验与 Tier-1 多端验证流水线 | 已完成 | `3da8fd0` | `tests/native/cross_target_test.go`（Mach-O / ELF / PE 格式验证）、`tools/verify-targets`、`.github/workflows/tier1-matrix.yml` |
| `S10.5` | Stage 10 综合验收、全仓回归与收口 | 已完成 | 本次收口提交 | 更新 `ROADMAP.md` 与 `docs/plans/stage-10.md`、[Stage 10 综合验收报告](../validation/stage-10-multiplatform-and-backend-decoupling.md)、全仓回归 |
