# S7.7 规格：工具链适配与 Stage 7 综合验收

> 阶段：Stage 7（`S7.7`）
> 依赖：`S7.1`–`S7.6` 全部完成并验证

## 1. 目标

完成 Tynel 开发者工具链（`fmt` / `doc` / `lsp` / `debug` / `profile` / `test`）对 Stage 7 全部新增语法与错误模型的适配，同步更新语言兼容性矩阵、操作支持表、语义索引与路线图，并执行 Stage 7 全量综合验收。

## 2. 工具链适配范围

1. **`tynel doc`（`compiler/docgen`）**：
   - 扩展 `SymbolKind` 新增 `class` 与 `enum`；
   - `ExtractSourceModule` 支持提取公开导出的 `class`（含 `abstract`、`extends` 基类名、公开/受保护/静态字段、构造器与公开方法签名）、`enum`（含数字/字符串成员常量值）、函数重载实现体签名，以及 `export default`（函数、类、常量）规范签名；
   - 保持 `export * from` 与私有成员不泄漏，`Finalize` 维持确定性排序。
2. **`tynel debug` 与 `tynel profile`（`internal/debuginfo`）**：
   - 扩展 `ClassifySymbol` 识别并还原 Stage 7 类合成符号（`$cls$<id>$<Class>$ctor`/`init`/`static$<m>`/`vcall$<m>`/`<m>`）以及 `try`/`catch`/`finally` 生成的 `.funcN` 闭包后缀，面向开发者还原为 `<Class>.constructor` / `<Class>.<method>` 与原始函数名；
   - 将 `_tynel_err_*` 等运行时辅助符号归类为 `KindTynelRuntime`。
3. **`tynel test`（`internal/testrunner` + `cmd/tynel/test_cmd.go`）**：
   - 新增 `StatusException = "exception"`，识别未捕获语言级异常退出码 `tynelrt.ExitUncaughtError`（`8`），提取 `Uncaught ...` 首行摘要，与断言失败（`7`）、数据错误（`6`）及未知崩溃清晰区分。
4. **`tynel fmt` 与 `tynel lsp`**：
   - 通过端到端回归验证 `fmt`（幂等格式化）与 `lsp`（实时诊断、Hover、DocumentSymbol、Formatting）完整覆盖 Stage 7 全套语法（`try`/`catch`/`finally`/`throw`、`class`/`extends`/`super`/`abstract`/`instanceof`、spread/`in`、`enum`/重载/`export default`/`export *`）。

## 3. 文档与验收范围

- 刷新 `docs/language/compatibility.md`、`docs/reference/support.md`、`docs/language/semantics/README.md`、`docs/plans/stage-7.md` 与 `ROADMAP.md`。
- 全量运行 `./tools/test`（含 `--test-fork`）、`./bridge/go/check`、`./bridge/tsgo/check`、四目标 `CGO_ENABLED=0` 交叉编译、`./tools/clean-build` 与 `./tools/independent-run`。
- 产出 `docs/validation/stage-7-errors-and-syntax.md`。
