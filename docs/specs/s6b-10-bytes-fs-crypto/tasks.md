# S6B.10 任务清单

- [x] **M1**: 提交 S6B.9（`897df85`）并完成 S6B.10 现状审计与规格落盘
- [x] **M2**: 标准库契约、类型与 Native ABI 扩展
  - [x] 新增 `compiler/stdlib/declarations/{bytes,crypto}.d.ts`，扩展 `compiler/stdlib/declarations/fs.d.ts`、`compiler/stdlib/stdlib.go`、`compiler/natives/{pattern.go,natives.go}`（11 模块，179 项绑定）并刷新黄金快照
  - [x] `bridge/tsgo/_adapter/facts.go`、`compiler/{frontend,nir,capability,lower,merge,docgen}`：支持 `KindBytes` / `TypeKindBytes` / `PatternBytes` 与引用身份比较
- [x] **M3**: 运行时与 Go Fork 后端实现
  - [x] 新增 `runtime/bytes/`、`runtime/crypto/`，扩展 `runtime/fs/` 与 `bridge/go/support/support.go` 并编写单元测试
  - [x] `toolchain/go/overlay/cmd/compile/internal/tynel/{types.go,natives.go,tynel_test.go}`：注册 `tynelBytes` 类型与 24 项绑定（17 direct + 7 object wrapper），重编 Go Fork、验证四目标交叉编译并刷新工具链黄金哈希
- [x] **M4**: 端到端回归、GC 压力测试与文档收口
  - [x] 同步前端适配包、重编 `./bin/tynel`，新增 `bytes-crypto.ts`、`fs-extended` 测试、`gc-visible-bytes-crypto.ts` 与负向用例，更新 `cases.json`、`reference.json`、`source_test.go`
  - [x] 运行全量 `go test`、`./bridge/tsgo/check`、`./bridge/go/check`、`git diff --check`
  - [x] 产出 `docs/validation/s6b-10-bytes-fs-crypto.md` 并更新 `docs/plans/stage-6b.md`
