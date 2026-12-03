# Stage 11 综合验收报告：Semantic Independence（语义独立性）

> 验收日期：2026-12-03
> 架构决策：[ADR 0008](../decisions/0008-engineering-maturity-stages-and-quality-system.md)
> 实施计划：[Stage 11 实施计划](../plans/stage-11.md)
> 验证环境：`darwin/arm64`，Go `go1.27.0`

## 1. 阶段收口总览

Stage 11 围绕「不以支持更多类型特性为目标，而以证明已有类型系统不会错误接受程序（Soundness）为目标」完成了全部 6 个工作包（`S11.0`–`S11.5`）：

| ID | 工作包名称 | 提交 | 核心交付物 |
| --- | --- | --- | --- |
| `S11.0` | 五阶段路线图固化与 Stage 11 计划 | `4c77c6d` | [ADR 0008](../decisions/0008-engineering-maturity-stages-and-quality-system.md)、`ROADMAP.md`（v0.7）、`docs/plans/stage-11.md` |
| `S11.1` | 前端边界硬化与 Sema 零静默放行审计 | `5aa3cf7` | `compiler/sema/soundness.go`、`soundness_audit_test.go`、修复 `Narrow` 单调性、补齐函数值调用/非可调用值/运算符/索引/`await`/基础类型属性/标准库展开调用显式拒绝诊断与 `bridge/tsgo/consumer` 诊断码注册 |
| `S11.2` | Flow State、数据流与效果分析闭环 | `3809adf` | `compiler/sema/flow.go`、`flow_effect_test.go`（显式 `FlowState`、无初始值 `let` 确定性赋值分析 `sema.definite-assignment`、调用图不动点效果分析 `AnalyzeEffects` 及纯函数调用保缩窄） |
| `S11.3` | Property-based 类型健全性测试与 Fuzz 套件 | `ca11b10` | `compiler/sema/property_test.go`、`compiler/sema/fuzz_test.go`、`compiler/nir/fuzz_test.go`、回归种子 `testdata/fuzz/FuzzSemaTypeOperations/434def66103756f2` |
| `S11.4` | 语义 Conformance 与双轨 Differential 测试矩阵 | `8a73b77` | `tests/source/sema_conformance_diff_test.go`（7 组正向 Conformance + 13 组 `TYNEL_CHECKER=sema` vs `default` 负向双轨差分矩阵） |
| `S11.5` | Stage 11 综合验收、全仓回归与收口 | 本次收口提交 | 本报告、更新 `docs/plans/stage-11.md` 与 `ROADMAP.md` |

## 2. 健全性审计与属性/Fuzz 测试实际发现并修复的缺陷

1. **`Narrow(base, target)` 扩大不可能值域缺陷（`S11.1`）**：原实现在联合类型无匹配成员或非联合不相交类型缩窄时会落入 `return ut`，将 `string | number` 缩窄为 `boolean` 或将子类型反向拓宽为父类型。已修复为严格满足单调性：不相交返回 `never`，子类型向父类型缩窄保持更窄类型。
2. **多处静默放行路径消除（`S11.1`）**：原 `checkCalls` 对函数值变量与非函数声明直接跳过；算术/位/比较/一元运算符、`await` 上下文、基础类型属性访问、非法索引与标准库展开实参缺少独立诊断。已在 `compiler/sema/soundness.go` 与 `stdlib_check.go` 全部补齐显式诊断码。
3. **`sameExact` 嵌套字面量去重误删缺陷（`S11.3` Property-based 测试发现）**：原 `sameExact` 仅在顶层检查 `IsLiteral()` 后即委托 `frontend.SameType`，导致 `0[] | 1[]` 等嵌套字面量类型在 `evalUnion` 去重时被错误合并为 `0[]`。已改写为带环保护的递归精确结构等价比较。
4. **未规约交叉类型结构等价自反性缺陷（`S11.3` Fuzz 测试发现）**：`FuzzSemaTypeOperations` 在 0.04 秒内检出 `Exclude(string & number | number, number)` 拷贝成员后在 `assignableTo` 缺失 `KindIntersection` 分支导致自反性失败。已补充 `KindIntersection` 等价分支并将触发用例保留为回归语料。

## 3. 实测验证结果

- **语义层与 NIR 全量单元测试**：
  - `go test ./compiler/sema/... ./compiler/nir/...` — **PASS**（含 `TestS111*`、`TestS112*`、`TestS113PropertyTypeSystemSoundness` 全部 8 项属性断言与全部历史回归）。
- **Fuzz 测试（3 秒短时压测，10 workers）**：
  - `go test ./compiler/sema -fuzz=FuzzSemaTypeOperations -fuzztime=3s` — **PASS**（`604,349 execs`，零 panic，零单调性违背）。
  - `go test ./compiler/sema -fuzz=FuzzSemaCheckFacts -fuzztime=3s` — **PASS**（`595,338 execs`，零 panic）。
  - `go test ./compiler/nir -fuzz=FuzzNIRDecodeAndVerify -fuzztime=3s` — **PASS**（`773,926 execs`，零 panic）。
- **独立语义端到端与 Conformance / 双轨 Differential 测试**：
  - `go test ./tests/source -run "TestS94SemaIndependentChecker|TestSemaIndependentFullLanguageFeatures|TestS114SemaConformanceAndDifferential"` — **PASS**（覆盖 7 组正向 Conformance、28 组 `TYNEL_CHECKER=sema` 独立拒绝与 13 组 `sema` vs `default` 双轨差分拒绝，以及 `ok_sema`/`ok_dual`/完整语言特性原生编译运行验证）。
- **全仓核心包回归**：
  - `compiler/...`（全部 19 个包）— **PASS**。
  - `internal/...`（含 `archtest`、`backend/c99`、`backend/gofork`、`build`、`lsp`、`testrunner` 等全部 12 个包）— **PASS**。
  - `runtime/...`（除 `runtime/net` 外全部 13 个包）— **PASS**；`runtime/net` 的 3 项 loopback `127.0.0.1:0` 绑定测试在无网络权限沙箱中返回 `bind: operation not permitted`，属于沙箱环境限制而非本次语义改动回归。

## 4. 架构红线与后续阶段衔接

- 继续保持零业务 `.go` 源码生成、零内置 JS 引擎、`typescript-go` 仅限 `bridge/tsgo` 隔离、零上游 Go `src/runtime`/`cmd/link`/`cmd/asm` 补丁。
- Stage 11 全部退出门禁已满足；下一阶段按 [ADR 0008](../decisions/0008-engineering-maturity-stages-and-quality-system.md) 与 [ROADMAP.md](../../ROADMAP.md) 进入 **Stage 12：Runtime Reliability（运行时可靠性）**。
