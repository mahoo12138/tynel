# S6B.9 任务清单

- [x] **M1**: 提交 S6B.8（`2085267`）并完成 S6B.9 现状审计与规格落盘
- [x] **M2**: 标准库契约、类型与 Native ABI 扩展
  - [x] `compiler/stdlib/declarations/text.d.ts`、`compiler/stdlib/stdlib.go`、`compiler/natives/{pattern.go,natives.go}`：新增 `TextResult<T>`、`StringBuilder` 与 23 项 `@tynel/text` 原生绑定并刷新黄金快照
  - [x] `bridge/tsgo/_adapter/facts.go`、`compiler/{frontend,nir,capability,lower,merge,docgen}`：支持 `KindStringBuilder` / `TypeKindStringBuilder` / `PatternStringBuilder` 与引用身份比较
- [x] **M3**: 运行时与 Go Fork 后端实现
  - [x] `runtime/text/{text.go,engineering.go,text_test.go}`、`bridge/go/support/support.go`：实现全部 23 项 `@tynel/text` 原语与单元测试
  - [x] `toolchain/go/overlay/cmd/compile/internal/tynel/{types.go,natives.go,tynel_test.go}`：注册 `tynelStringBuilder` 类型与 23 项绑定（19 direct + 4 object wrapper），重编 Go Fork、验证四目标交叉编译并刷新工具链黄金哈希
- [x] **M4**: 端到端回归、GC 压力测试与文档收口
  - [x] 同步前端适配包、重编 `./bin/tynel`，新增 `text-engineering.ts`、`gc-visible-text-engineering.ts` 与负向用例，更新 `cases.json`、`reference.json`、`source_test.go`
  - [x] 运行全量 `go test`、`./bridge/tsgo/check`、`./bridge/go/check`、`git diff --check`
  - [x] 产出 `docs/validation/s6b-09-text-engineering.md` 并更新 `docs/plans/stage-6b.md`
