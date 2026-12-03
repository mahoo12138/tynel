# Stage 15 综合验收报告：Production Release & Bootstrap（正式发布与自举）

> 验收日期：2026-12-03
> 架构决策：[ADR 0008](../decisions/0008-engineering-maturity-stages-and-quality-system.md)
> 实施计划：[Stage 15 实施计划](../plans/stage-15.md)
> 发布冻结：[Tynel 正式发布基线与七维版本冻结规范](../reference/release-v1-freeze.md)
> 验证环境：`darwin/arm64`，Go `go1.27.0`，系统原生 `cc`

## 1. 阶段收口总览

Stage 15 围绕「正式发布七维版本契约冻结与 15A–15D 编译器核心自举闭环」完成了全部 6 个工作包（`S15.0`–`S15.5`）：

| ID | 工作包名称 | 提交 | 核心交付物 |
| --- | --- | --- | --- |
| `S15.0` | Stage 15 正式发布与自举实施计划 | `9279620` | [Stage 15 实施计划](../plans/stage-15.md) |
| `S15.1` | 语言规范冻结、版本兼容矩阵与发布基线审计 | `96b38ac` | [v1 版本冻结规范](../reference/release-v1-freeze.md)、`tests/bootstrap/release_freeze_audit_test.go`（锁定 NIR Schema 6 / Runtime ABI v1&v2 / Native ABI v1 / Stdlib v1 16 模块 / Toolchain v1 / Release Manifest v3 及 `./bin/tynel version` 输出） |
| `S15.2` | Stage 1 纯 Tynel 编译器核心 | `c36fcb9` | `tests/bootstrap/stage1_compiler/main.ts`（纯 Tynel 实现 Lexer → Parser → 符号/类型检查 → IEEE 754 binary64 位编码 → NIR Schema 6 JSON Lowering） |
| `S15.3` | 15A–15D 连续自举验证、双后端执行与固定点一致性测试 | `e024b0b` | `tests/bootstrap/stage15_bootstrap_test.go`（Stage 0 编译 Stage 1、可重复 Bootstrap 构建身份零漂移、`GOGC=1` 下 NIR SHA-256 确定性、Go `nir.Verify` + 纯 Tynel `nir-checker` 双重校验、Go Fork 与 C99 双后端执行与 Stage 0 逐字节差分一致、4 类负向语义拒绝） |
| `S15.4` | 全仓发布前回归与五目标/架构红线总检 | 已验证 | `./compiler/...`（19 包）、`./internal/...`（13 包含 `archtest`）、`./runtime/...`（16 个非环回监听包）、`./tests/bootstrap/...` 与五目标二进制/Debug Info 回归全通过 |
| `S15.5` | Stage 15 综合验收与全路线图收口 | 本次收口提交 | 本报告、更新 `docs/plans/stage-15.md` 与 `ROADMAP.md` |

## 2. 实测验证结果

- **15A–15D 连续自举与全量 Bootstrap 套件**：
  - `go test -v ./tests/bootstrap/...` — **PASS**（`36.011s`，覆盖 `TestBootstrapNIRCheckerDifferential`、`TestBootstrapMiniTSParserAndPrettyPrinter`、`TestS151ReleaseV1VersionFreezeAndCLIContract`、`TestS153BootstrapStage0ToStage1AndDualBackendVerification`）。
- **全仓核心包与架构红线总回归**：
  - `go test ./compiler/... ./internal/...` — **PASS**（全部 19 个 `compiler/*` 包与 13 个 `internal/*` 包全通过，含 `internal/archtest`、`internal/release`、`internal/toolchain`、`internal/backend/{gofork,c99,nircheck}`）。
  - `go test ./runtime/...` — 除 `runtime/net` 在无网络沙箱下禁止 `127.0.0.1` 端口绑定（`operation not permitted`）外，其余 16 个运行时包全部 **PASS**。
- **五目标二进制与构建身份确定性**：
  - `go test ./tests/native -run "TestS104|TestS134"` — **PASS**（`darwin/arm64`、`darwin/amd64`、`linux/amd64`、`linux/arm64`、`windows/amd64` 全部校验通过）。

## 3. 全路线图收口与架构红线复核

- 全仓严格保持：零业务 `.go` 源码生成、零内置 JS 引擎、`typescript-go` 严格隔离、零上游 Go `src/runtime`/`cmd/link`/`cmd/asm` 补丁、零 Go 内部类型向公共语言/标准库/ABI 契约泄漏。
- 至此，按 [ADR 0008](../decisions/0008-engineering-maturity-stages-and-quality-system.md) 规划的 **Stage 11–15 五个工程成熟阶段**（语义独立性、运行时可靠性、后端与平台成熟度、生产工具链与生态、正式发布与自举）已全部验收收口。
