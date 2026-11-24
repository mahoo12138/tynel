# S5.4 任务清单：Tynel Runtime 适配层与模块化原生支持

> 关联规格：[spec.md](./spec.md)

- [x] 1. 创建核心包 `runtime/tynelrt/`（`string.go`、`format.go`、`error.go`）与 8 个原生域支持包 `runtime/{math,text,io,process,collections,path,fs,time}/`
- [x] 2. 为 `runtime/tynelrt` 与 8 个 `runtime/<domain>` 包编写完整 Go 单元测试（`*_test.go`），覆盖正常语义与全部 `DataError` / 显式失败边界
- [x] 3. 将 `bridge/go/support/support.go` 收敛为极薄 `package main`（`//go:build tynelapp`）入口，通过 `type tynelString = tynelrt.String` 与 1 行转发函数暴露全部 `tynel*` 符号
- [x] 4. 更新 `internal/build`（`SupportSHA256` 同时覆盖 `bridge/go/support` 与 `runtime` 非测试源码）、`internal/release`、`tools/release`、`tools/test` 与 `internal/archtest`（新增 `TestRuntimePackagesStayIsolated` 与 `TestNoUpstreamRuntimePatches`）
- [x] 5. 补充 Runtime 边界回归与负向测试：`tests/native`（`GOGC=1`、深递归栈增长、退出 `6` 无 panic 栈、无限递归栈溢出与退出 `6` 隔离、Mach-O 动态库白名单）、`bridge/go/check`（缺失标准库原生绑定编译期拒绝）与 `internal/build/identity_test.go`（`runtime/` 源码变更触发身份变化）
- [x] 6. 串行执行全量验证（`gofmt`、`git diff --check`、`./bridge/go/check`、`./tools/build && ./bridge/tsgo/check`、`./tools/test`、本地 `./tools/package` 打包搬移与篡改探针），记录二进制基线对比、`docs/reference/runtime-adapter.md`、`docs/validation/s5-04-runtime-adapter.md` 并同步文档
