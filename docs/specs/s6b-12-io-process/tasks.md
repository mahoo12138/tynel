# S6B.12 任务清单

- [x] **M1**: 提交 S6B.11（`03e809f`）并完成 S6B.12 现状审计与规格落盘
- [x] **M2**: 标准库契约、Native ABI 与编译器支持
  - [x] 扩展 `compiler/stdlib/declarations/{io,process}.d.ts`、`compiler/stdlib/stdlib.go`、`compiler/natives/{natives.go,natives_test.go}`（188 → 196 项绑定）并刷新黄金快照
  - [x] 验证 `go test -count=1 ./compiler/...` 全绿
- [x] **M3**: 运行时与 Go Fork 后端实现
  - [x] 扩展 `runtime/io/{io.go,io_test.go}` 与 `runtime/process/{process.go,process_test.go}`
  - [x] 更新 `bridge/go/support/support.go` 与 `toolchain/go/overlay/cmd/compile/internal/tynel/{natives.go,lower.go,tynel_test.go}`，重编 Go Fork、验证四目标交叉编译并刷新 `toolchain.golden.json`
- [x] **M4**: 端到端回归、GC 压力测试与文档收口
  - [x] 重编 `./bin/tynel`，新增 `tests/source/testdata/{io-process.ts,gc-visible-io-process.ts}` 及负向用例 `process-print-cwd.ts`/`process-bad-exec.ts`
  - [x] 运行全量 `go test`、`TestGCVisibleIoProcess`、`./bridge/tsgo/check`、`./bridge/go/check`、`git diff --check`
  - [x] 产出 `docs/validation/s6b-12-io-process.md` 并更新 `docs/plans/stage-6b.md`
