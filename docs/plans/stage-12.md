# Stage 12 实施计划：Runtime Reliability（运行时可靠性）

> 状态：已完成（2026-12-03，`S12.0`–`S12.5` 全部收口，详见 [Stage 12 综合验收报告](../validation/stage-12-runtime-reliability.md)）
> 前置：Stage 11（Semantic Independence）已收口（`c3ef3c7`，详见 [Stage 11 综合验收报告](../validation/stage-11-semantic-independence.md)）
> 路线图：[ROADMAP.md](../../ROADMAP.md) 阶段 12（架构决策见 [ADR 0008](../decisions/0008-engineering-maturity-stages-and-quality-system.md)）
> 关联：[Runtime ABI v2 规范](../reference/runtime-abi-v2.md)、[错误模型与栈展开 RFC](../language/semantics/errors.md)

## 1. 阶段目标与验收重点

Stage 12 的核心目标是保证复杂 Tynel 程序在长时间运行、高并发、异常嵌套与多后端执行下的**内存安全、并发无泄漏、异常传播准确与资源释放确定性**：

1. **内存生命周期与所有权模型**：明确 Go Fork（Go GC 托管、100% 指针可见）与 C99 后端（静态字面量池 + 受控堆/Arena 生命周期与退出回收）的边界契约。
2. **Promise 与并发取消**：消除 `MapConcurrentRaw` 等原语中的多余 goroutine 放大与失败后无效派发，确保 `Promise.race` / `all` / `allSettled`、`WithTimeout`、`SleepCancellable` 在取消、超时与大规模永不落定输入下零协程泄漏、零定时器泄漏。
3. **异常传播与资源释放**：确保深层 `try`/`catch`/`finally` 穿透、跨 `PromiseGo`/`PromiseAwait` 异常传播、非 Tynel panic 透传边界以及 LIFO 受控退出钩子与资源释放原语在部分异常下仍完整执行。
4. **长时间运行压力测试（Stress Test）**：在 `GOGC=1` 与高并发循环下验证内存、协程与异常栈展开稳定性。
5. **Sanitizer 与 Fuzz 测试**：在 Go 运行时启用 `-race` 竞态检测与 `testing.F` 运行时 Fuzz（UTF-16 字符串与 IEEE 754 数值格式化）；在 C99 后端启用 AddressSanitizer + UndefinedBehaviorSanitizer（`-fsanitize=address,undefined`）验证长循环分配与释放安全。

## 2. 工作包分解（`S12.0`–`S12.5`）

| ID | 工作包名称 | 状态 | 核心交付物与验收重点 |
| --- | --- | --- | --- |
| `S12.0` | Stage 12 运行时可靠性实施计划 | 已完成 | 本计划文档 |
| `S12.1` | Promise、并发取消与防泄漏硬化 | 已完成 | 导出 `tynelrt.RunProtected` 消除 `async.invokeSafe` 多余 goroutine 派生；为 `MapConcurrentRaw` 增加失败短路与 `MapConcurrentCancellableRaw`；新增 `promise_reliability_test.go` 与 `runtime/async/reliability_test.go` 通过 `-race` 验证 |
| `S12.2` | 异常传播与受控资源释放可靠性 | 已完成 | 硬化 `RunExitHooks`（单个钩子异常不阻断后续 LIFO 释放）；新增 `ResourceScope` 受控 LIFO 资源释放原语（`runtime/tynelrt/resource.go`）；新增 `unwind_reliability_test.go` 验证深层 `try`/`catch`/`finally`、跨异步异常元数据保留、非 Tynel panic 透传与 `-race` 并发幂等关闭 |
| `S12.3` | C99 内存生命周期压力与 ASan/UBSan 验证 | 已完成 | 新增 `internal/backend/c99/runtime_reliability_test.go`，在 `-O2` 与 `-fsanitize=address,undefined` 下压测 2,000 轮跨多 Arena chunk 的字符串拼接、对象分配、跨帧返回与退出 Arena 销毁，零内存错误与零 UB |
| `S12.4` | 运行时 Stress、`-race` 与 Fuzz 套件 | 已完成 | 新增 `runtime/tynelrt/fuzz_test.go`（`FuzzStringUTF16Operations`、`FuzzFormatNumberRoundTrip`）与 `runtime/tynelrt/stress_test.go`（16 路并发混合字符串/Promise/异常/资源释放/GC 压测），通过 `-race` 与短时 Fuzz 验证 |
| `S12.5` | Stage 12 综合验收、全仓回归与收口 | 已完成 | `GOGC=1 -race`、两项运行时 Fuzz（累计 >230 万次执行）与 C99 ASan+UBSan 压力测试全绿；产出 [Stage 12 综合验收报告](../validation/stage-12-runtime-reliability.md) 并更新 `ROADMAP.md` 基线 |

## 3. 退出门禁（Exit Criteria）

- `S12.0`–`S12.5` 全部完成并有独立提交与实测证据；
- `go test -race ./runtime/tynelrt/... ./runtime/async/...` 全部通过，无数据竞争、无 goroutine 泄漏；
- 运行时 Fuzz 测试（UTF-16 字符串与数值格式化）短时压测零 panic；
- C99 后端长循环内存分配与字符串拼接在 ASan + UBSan 下零内存错误、零未定义行为；
- 产出包含真实命令与时间戳的综合验收报告 `docs/validation/stage-12-runtime-reliability.md`。
