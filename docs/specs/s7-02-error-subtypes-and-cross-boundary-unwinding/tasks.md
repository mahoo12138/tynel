# S7.2 任务清单

- [x] 起草 `docs/specs/s7-02-error-subtypes-and-cross-boundary-unwinding/spec.md` 与任务清单
- [x] 扩展 `compiler/nir` 支持 `OpNewError.Name` 内置错误子类白名单校验并补充单测
- [x] 扩展 `bridge/tsgo/_adapter/facts.go`、`compiler/capability/errors.go`、`compiler/lower/errors.go` 支持内置错误子类及闭包内 `CatchClause` 绑定隔离
- [x] 扩展 `runtime/tynelrt/unwind.go`、`bridge/go/support/support.go` 与 Go Fork 后端，支持 `ErrorNewNamed` 并净化 `.ts` 源码堆栈帧（去 `mN$`、过滤 Go 内部包与合成帧）
- [x] 重编工具链（`prep`、`build-fork`、`build`）并刷新 `toolchain.golden.json`
- [x] 补充跨 3 层模块、词法闭包、`listSort` 高阶回调、严格 `finally` 覆盖、未捕获路径净化与 `GOGC=1` 压测用例，产出 `docs/validation/s7-02-error-subtypes-and-cross-boundary-unwinding.md`
