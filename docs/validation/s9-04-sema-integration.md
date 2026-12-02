# S9.4 验证记录：管线接入 `compiler/sema` 与 `tsgo` Checker 脱钩

## 验证目标

验证 Tynel 独立语义层 `compiler/sema` 正式接入前端分析管线，并在跳过 `tsgo` 语义检查器（`SyntaxOnly: true` / `TYNEL_CHECKER=sema`）时仍能独立拦截核心语义与类型错误并按退出码 `1`（源码错误）报告：

1. `bridge/tsgo/_adapter/adapter.go` 新增 `Options.SyntaxOnly` 选项；开启后 `Session.Diagnostics()` 仅返回语法诊断（`GetSyntacticDiagnostics`），跳过 `GetSemanticDiagnostics`。
2. `compiler/frontend/facts.go` 导出 `DecodeUnvalidated`，允许在独立语义检查模式下先严格解码 JSON 事实并执行 `sema.Check`，优先产出源码级 `sema.*` 诊断，通过后再执行 `Facts.Validate()`。
3. `bridge/tsgo/consumer/main.go` 支持 `TYNEL_CHECKER=sema`（纯 `compiler/sema` 语义检查）与 `TYNEL_CHECKER=dual`（`tsgo` 与 `compiler/sema` 双检对照），并将 `sema.Finding` 规范映射为 `pipeline.Diagnostic`（退出码 `1`）。

## 验证命令与结果

| 检查项 | 命令 | 结果 |
| --- | --- | --- |
| 前端适配层同步 | `./tools/toolchain/prep --frontend-only` | PASS |
| 独立语义检查与双检对照端到端测试 | `go test -v -count=1 ./tests/source -run TestS94` | PASS（7/7 子测试 + CLI `TYNEL_CHECKER=sema`） |

## 覆盖矩阵

- `ok_sema` / `ok_dual`：合法程序在 `TYNEL_CHECKER=sema` 与 `TYNEL_CHECKER=dual` 下均编译为原生可执行文件并输出一致结果 `25`。
- `sema_only_arg_type_mismatch`：脱离 `tsgo` 语义检查器后独立检出 `sema.type-mismatch`（退出码 `1`）。
- `sema_only_arg_count_mismatch`：独立检出 `sema.arg-count`（退出码 `1`）。
- `sema_only_immutable_const_assign`：独立检出 `sema.immutable-assign`（退出码 `1`）。
- `sema_only_missing_return_path`：独立检出 `sema.missing-return`（退出码 `1`）。
- `sema_only_return_type_mismatch`：独立检出 `sema.type-mismatch`（退出码 `1`）。
