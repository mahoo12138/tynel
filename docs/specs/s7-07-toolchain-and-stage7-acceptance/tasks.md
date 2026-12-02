# S7.7 任务清单：工具链适配与 Stage 7 综合验收

- [x] M1：调研 `fmt`/`doc`/`lsp`/`debug`/`profile`/`test` 对 Stage 7 语法与错误模型的缺口，落盘 S7.7 规格与任务文档
- [x] M2：实现 `compiler/docgen`（`class`/`enum`/`export default`）、`internal/debuginfo`（类与异常闭包符号还原）、`internal/testrunner`（未捕获异常 `StatusException`），补充单元测试并完成 `fmt`/`doc`/`test`/`debug`/`profile` 端到端验证
- [x] M3：刷新 `compatibility.md`、`support.md`、`semantics/README.md`、`stage-7.md` 与 `ROADMAP.md`
- [x] M4：运行 Stage 7 全量综合验收（`./tools/test`、`--test-fork`、`./bridge/go/check`、`./bridge/tsgo/check`、四目标交叉编译、`./tools/independent-run`），撰写 `docs/validation/stage-7-errors-and-syntax.md` 并本地提交
