# S4.2 `@tynel/text` 基础切片任务清单

> 状态：已实现并验证

- [x] 1. Native ABI 与 `@tynel/text` 标准库契约
  - [x] 1.1 更新 `compiler/natives`：追加 21 个 `"tynel.text.*"` 纯原生绑定，保持 `tynel-native-abi/1` 与现有 `tynel.math.*` 不变，更新 `testdata/native-abi-v1.json` 与 `natives_test.go`。
  - [x] 1.2 新增 `compiler/stdlib/declarations/text.d.ts`（21 个固定签名导出函数），在 `compiler/stdlib/stdlib.go` 注册 `"@tynel/text"`。
  - [x] 1.3 更新 `compiler/stdlib/stdlib_test.go`，抽取共享辅助校验函数，对 `@tynel/math` 与 `@tynel/text` 做双向一致性核对。
- [x] 2. NIR 与验证测试
  - [x] 2.1 更新 `compiler/nir/verify_test.go`，覆盖 `OpNative` 使用 `TypeString` 与 `TypeBool` 参数/返回值的合法放行及错误拒绝用例。
- [x] 3. Runtime 支持与 Go Bridge
  - [x] 3.1 在 `bridge/go/support/support.go` 实现 21 个 `tynelText*` 纯 Go 支持函数（严格基于 UTF-16 `[]uint16`、保留孤立代理项、遵循 ECMA-262 空白集与 `lastIndexOf(..., NaN)` 边界，`repeat` 非法次数按状态 `6` 退出）。
  - [x] 3.2 在 `bridge/go/gc/tynel_bridge.go` 注册 21 个 `"tynel.text.*"` 原生映射，重新编译 `./bridge/go/build`。
  - [x] 3.3 新增 `bridge/go/testdata/native-text.nir.json` 并接入 `./bridge/go/check`。
- [x] 4. 前端重建、源码测试与 Node 对照
  - [x] 4.1 运行 `./tools/toolchain/prep --frontend-only && ./bridge/tsgo/check` 确认声明纳入宿主哈希并通过全部前端检查。
  - [x] 4.2 更新 `tests/source/source_test.go` 中的 `runNodeWithStdlib`，补充 `"@tynel/text"` 的 Node 22 ESM loader 映射。
  - [x] 4.3 新增 `tests/source/testdata/text.ts` 与 4 个 `tests/source/testdata/errors/text-*.ts` 负向用例，登记进 `cases.json` 与 `reference.json`。
  - [x] 4.4 在 `cmd/tynel/stdlib_test.go` 增补 `@tynel/text + @tynel/math` 多文件协同用例，以及 `repeat` 负次数 / 无穷大运行时数据错误退出 `6` 的原生校验。
- [x] 5. 文档与验收
  - [x] 5.1 全量运行格式检查、`bridge/go/check`、`bridge/tsgo/check` 与 `go test -p 1 -count=1 ./compiler/... ./cmd/... ./internal/... ./tests/...`。
  - [x] 5.2 更新 `stage-4.md`、参考表、兼容性矩阵、`strings.md`、`semantics/README.md` 与 `README.md`，编写 `docs/validation/s4-02-text-module.md`。
