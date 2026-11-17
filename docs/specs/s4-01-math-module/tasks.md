# S4.1 `@tynel/math` 与 Native ABI 基础任务清单

> 状态：已实现并验证

- [x] 1. Native ABI 与内置标准库契约
  - [x] 1.1 新增 `compiler/natives`：定义 `tynel-native-abi/1`、绑定结构体、22 个 `tynel.math.*` 纯原生绑定、`Lookup` / `SupportsTarget` / `Digest` 与 `testdata/native-abi-v1.json`。
  - [x] 1.2 编写 `compiler/natives/natives_test.go`，断言与 `nir.Type*` 对齐且黄金快照一致。
  - [x] 1.3 新增 `compiler/stdlib` 与嵌入式声明 `compiler/stdlib/declarations/math.d.ts`（8 常量 + 22 函数），提供 `Lookup` / `IsSpecifier` / `Digest`。
  - [x] 1.4 编写 `compiler/stdlib/stdlib_test.go`，核对声明成员、常量 bit pattern 与 `natives` 绑定一一对应。
- [x] 2. 前端适配与跨模块路径
  - [x] 2.1 更新 `bridge/tsgo/_adapter`（`adapter.go`、`facts.go`）：接入 `Options.Stdlib`、`Paths` 映射与 `@tynel/*` 模块名归一化。
  - [x] 2.2 更新 `bridge/tsgo/consumer/main.go`：注入 `stdlib.Modules()`，单文件仅含标准库导入时走 `lower.Lower`。
  - [x] 2.3 更新 `internal/host/host.go`：`hashSources` 纳入 `compiler/` 下非测试 `.d.ts`。
  - [x] 2.4 更新 `compiler/graph`：识别 `@tynel/*`、拒绝未知 `@tynel/*`（`stdlib.unknown-module`）、记录 `g.Stdlib` 与依赖边但不污染 `g.Files`。
  - [x] 2.5 更新 `compiler/modules`、`compiler/frontend`（`DeclStdlib` 与校验放行）、`compiler/merge`（多文件标准库目标重映射，避免字节偏移冲突）。
  - [x] 2.6 更新 `internal/build` 与 `cmd/tynel`：记录 `StdlibSHA256` / `NativeABI`，支持 `tynel dump natives`。
- [x] 3. 能力检查、NIR 与降低
  - [x] 3.1 `compiler/capability`：实现 `stdlibUse`，支持纯标准库常量与 `natives` 函数调用；保持原生函数作值使用报 `cap.unsupported-syntax`、全局 `Math` 报 `cap.unknown-callee`。
  - [x] 3.2 `compiler/nir`：新增 `OpNative = "native"`、`codec.go` 字段预算检查与 `verify.go` 绑定签名核对，补充 `verify_test.go`。
  - [x] 3.3 `compiler/lower`：同时在单文件与合并路径上把标准库常量降为 `OpNumber`、把原生函数调用按从左到右求值降为 `OpNative`。
- [x] 4. Runtime 支持与 Go Bridge
  - [x] 4.1 `bridge/go/support/support.go`：实现 22 个 `tynelMath*` 纯 Go 支持函数，修正 `round` 与 `pow` 的 ECMA-262 binary64 边界。
  - [x] 4.2 `bridge/go/gc/tynel_bridge.go`：在 `loadSupport` 挂载原生 ID 映射，实现 `OpNative` 的节点构建与类型推导。
  - [x] 4.3 新增 `bridge/go/testdata/native-math.nir.json` 并运行 `./bridge/go/build` 与 `./bridge/go/check`。
- [x] 5. 测试与 Node 对照
  - [x] 5.1 新增 `tests/source/testdata/math.ts` 与 `cases.json` / `reference.json` 条目，核对常量、函数、副作用顺序与 IEEE 754 边界并与 Node 22 `Math.*` 数值比对一致。
  - [x] 5.2 新增负向用例（`stdlib-unknown-module.ts`、`stdlib-unknown-export.ts`、`stdlib-bad-arg.ts`、`stdlib-type-only.ts`、`stdlib-function-value.ts`、`stdlib-namespace.ts`、`stdlib-global-math.ts`）。
  - [x] 5.3 新增 `cmd/tynel/stdlib_test.go`：验证多文件导入 `@tynel/math` 别名、`check` / `build` / `run` / `dump graph|modules|init|nir|natives`。
- [x] 6. 文档与验收
  - [x] 6.1 更新 `stage-4.md`、参考表与兼容性矩阵（实现通过后切换支持状态）。
  - [x] 6.2 新增 `docs/validation/s4-01-math-module.md` 并执行全量验收命令。
