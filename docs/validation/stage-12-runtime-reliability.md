# Stage 12 综合验收报告：Runtime Reliability（运行时可靠性）

> 验收日期：2026-12-03
> 架构决策：[ADR 0008](../decisions/0008-engineering-maturity-stages-and-quality-system.md)
> 实施计划：[Stage 12 实施计划](../plans/stage-12.md)
> 验证环境：`darwin/arm64`，Go `go1.27.0`，系统原生 `cc`（ASan + UBSan）

## 1. 阶段收口总览

Stage 12 围绕「保证复杂程序长期运行时的正确性、并发无泄漏、异常传播准确与资源释放确定性」完成了全部 6 个工作包（`S12.0`–`S12.5`）：

| ID | 工作包名称 | 提交 | 核心交付物 |
| --- | --- | --- | --- |
| `S12.0` | Stage 12 运行时可靠性实施计划 | `d534cd3` | [Stage 12 实施计划](../plans/stage-12.md) |
| `S12.1` | Promise、并发取消与防泄漏硬化 | `0318929` | 导出 `tynelrt.RunProtected` 消除 `async.invokeSafe` 多余 goroutine 派生；`MapConcurrentRaw` 失败短路 + `MapConcurrentCancellableRaw`；`promise_reliability_test.go` 与 `runtime/async/reliability_test.go` |
| `S12.2` | 异常传播与受控资源释放可靠性 | `7ff2388` | 硬化 `RunExitHooks`（单钩子异常不阻断其余 LIFO 释放）；新增 `ResourceScope` 并发幂等 LIFO 释放原语（`runtime/tynelrt/resource.go`）；`unwind_reliability_test.go` |
| `S12.3` | C99 内存生命周期压力与 ASan/UBSan 验证 | `8639a10` | `internal/backend/c99/runtime_reliability_test.go`（2,000 轮跨多 Arena chunk 分配、字符串拼接跨帧返回、周期性 `try`/`catch` 异常展开与退出 Arena 销毁，`-std=c99 -pedantic-errors -O2` 与 `-fsanitize=address,undefined` 双通过） |
| `S12.4` | 运行时 Stress、`-race` 与 Fuzz 套件 | 本轮前置提交 | `runtime/tynelrt/fuzz_test.go`（`FuzzStringUTF16Operations`、`FuzzFormatNumberRoundTrip`）、`runtime/tynelrt/stress_test.go`（16 路并发混合字符串/Promise/异常/资源释放/GC 压测） |
| `S12.5` | Stage 12 综合验收、全仓回归与收口 | 本次收口提交 | 本报告、更新 `docs/plans/stage-12.md` 与 `ROADMAP.md` |

## 2. 实测验证结果

- **Go 运行时 `-race` 与 `GOGC=1` 并发/GC 压测**：
  - `GOGC=1 go test -race ./runtime/tynelrt/... ./runtime/async/...` — **PASS**（覆盖 500 路永不落定 Promise 竞速/快速失败观察者清理、并发 settle 竞态、失败短路与取消令牌、深层嵌套 `try`/`catch`/`finally`、跨异步异常元数据保留、16 路 200 轮高并发混合压力测试，零数据竞争、零协程泄漏）。
- **运行时 Fuzz 测试（3 秒短时压测，10 workers）**：
  - `go test ./runtime/tynelrt -fuzz=FuzzStringUTF16Operations -fuzztime=3s` — **PASS**（`690,031 execs`，零 panic，UTF-16 长度可加性、合法 UTF-8 无损往返与切片重拼均通过）。
  - `go test ./runtime/tynelrt -fuzz=FuzzFormatNumberRoundTrip -fuzztime=3s` — **PASS**（`1,624,589 execs`，零 panic，`-0`/`+Inf`/`-Inf`/`NaN` 与有限数值往返解析全通过）。
- **C99 后端 ASan + UBSan 压力验证**：
  - `go test -v ./internal/backend/c99 -run TestS123C99ArenaStressAndASanUBSan` — **PASS**（`-O2` 与 `-fsanitize=address,undefined` 均零错误、零 stderr、输出完全匹配）。

## 3. 架构红线与后续阶段衔接

- 继续保持零业务 `.go` 源码生成、零内置 JS 引擎、`typescript-go` 严格隔离、零上游 Go `src/runtime`/`cmd/link`/`cmd/asm` 补丁。
- Stage 12 全部退出门禁已满足；下一阶段按 [ADR 0008](../decisions/0008-engineering-maturity-stages-and-quality-system.md) 与 [ROADMAP.md](../../ROADMAP.md) 进入 **Stage 13：Backend & Platform Maturity（后端与平台成熟度）**。
