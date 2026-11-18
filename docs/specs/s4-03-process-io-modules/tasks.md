# S4.3 `@tynel/process` 与 `@tynel/io` 任务清单

> 状态：已实现并验证

- [x] 1. Native ABI 副作用标签与标准库契约
  - [x] 1.1 更新 `compiler/natives`：定义 `EffectIO`、`EffectProcess` 与 `Effect.Valid()`，新增 7 项 `tynel.process.*` / `tynel.io.*` 绑定（总计 50 项），更新 `testdata/native-abi-v1.json` 与 `natives_test.go`。
  - [x] 1.2 新增 `compiler/stdlib/declarations/process.d.ts`（`argCount`、`argAt`、`exit`）与 `io.d.ts`（`writeStdout`、`writeStdoutLine`、`writeStderr`、`writeStderrLine`），在 `compiler/stdlib/stdlib.go` 注册并更新 `stdlib_test.go`（支持 0 参数与 `void` 返回值核对）。
- [x] 2. NIR 验证测试
  - [x] 2.1 更新 `compiler/nir/verify_test.go`，覆盖零参数 `OpNative` 与 `OpDiscard` 里的 `TypeVoid` `OpNative` 正反向检查。
- [x] 3. Runtime 支持与 Go Bridge
  - [x] 3.1 在 `bridge/go/support/support.go` 实现 `tynelProcess*` 与 `tynelIO*` 7 个支持函数，抽取整数下标校验与 UTF-16 流写入共享助手（越界/非法退出码退出 `6`）。
  - [x] 3.2 在 `bridge/go/gc/tynel_bridge.go` 注册 7 个映射并重编 `./bridge/go/build`。
  - [x] 3.3 新增 `bridge/go/testdata/native-process-io.nir.json` 并接入 `./bridge/go/check`。
- [x] 4. `tynel run` 参数透传与帮助文档
  - [x] 4.1 更新 `cmd/tynel/source.go` 与 `cmd/tynel/help.go`，支持 `tynel run ... -- <args...>` 透传参数到被运行程序（其余命令拒绝 `--`），并同步更新现有 CLI 测试替身。
- [x] 5. 前端同步、正反向测试与 CLI 集成验证
  - [x] 5.1 运行 `./tools/toolchain/prep --frontend-only` 同步新声明文件。
  - [x] 5.2 新增 `tests/source/testdata/io-order.ts`、`errors/io-void-value.ts`、`errors/process-function-value.ts`、`errors/process-global.ts`，更新 `source_test.go`（Node 22 `@tynel/io` 与 `@tynel/process` loader）、`cases.json`、`reference.json`。
  - [x] 5.3 在 `cmd/tynel/stdlib_test.go` 新增多文件 `@tynel/process + @tynel/io + @tynel/text + @tynel/math` 测试、`tynel run -- ...` 参数透传、stderr/exit code 验证以及非法 `argAt` / `exit` 退出 `6` 测试。
- [x] 6. 全量验证与文档同步
  - [x] 6.1 全量串行执行 `gofmt -l`、`git diff --check`、`./bridge/go/build && ./bridge/go/check`、`./tools/toolchain/prep --frontend-only && ./bridge/tsgo/check` 与 `go test -p 1 -count=1 ./compiler/... ./cmd/... ./internal/... ./tests/...`。
  - [x] 6.2 更新 `stage-4.md`、参考表、兼容性矩阵、`semantics/README.md` 与 `README.md`，编写 `docs/validation/s4-03-process-io-modules.md`。
