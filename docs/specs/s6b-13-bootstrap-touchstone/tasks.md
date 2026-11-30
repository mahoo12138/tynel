# S6B.13 任务清单

- [x] **M1**: 提交 S6B.12（`eaa6086`）并完成工具脚本与文档审计、落盘 `docs/specs/s6b-13-bootstrap-touchstone/{spec.md,tasks.md}`
- [x] **M2**: 编写纯 Tynel 自举试金石与 Go vs Tynel 差分测试
  - [x] 编写 `tests/bootstrap/nir_checker/main.ts`（纯 Tynel NIR Schema 4 校验与符号分析器）
  - [x] 编写 `tests/bootstrap/mini_ts/main.ts`（纯 Tynel 迷你 TS 词法/递归下降分析与美化打印器）
  - [x] 编写 `tests/bootstrap/bootstrap_test.go`（原生编译、Go vs Tynel 差分、`GOGC=1` 压测）并验证通过
- [x] **M3**: 全仓综合门禁验证
  - [x] 运行全量 `./tools/test`（48 包 + Fork 9/9）、14 个 `runtime/...` 四目标交叉编译、`./bridge/tsgo/check`、`./bridge/go/check`
  - [x] 运行 `./tools/independent-run`（完成载荷核对与传输；嵌套沙箱内 `sandbox-exec` 退出 3 已如实记录）
- [x] **M4**: 文档同步与 Stage 6B 综合收口
  - [x] 同步更新 `docs/language/compatibility.md`、`docs/reference/support.md`、`docs/language/semantics/README.md`、`docs/plans/stage-6b.md`
  - [x] 产出综合验收报告 `docs/validation/stage-6b-bootstrap-readiness.md`
