# S6B.11 任务清单

- [x] **M1**: 提交 S6B.10（`28c7a8d`）并完成 S6B.11 现状审计与规格落盘
- [x] **M2**: 标准库契约、Native ABI 与编译器支持
  - [x] 新增 `compiler/stdlib/declarations/json.d.ts`，扩展 `compiler/stdlib/{stdlib.go,stdlib_test.go}`（12 模块）与 `compiler/natives/{pattern.go,natives.go,natives_test.go}`（`PatternJsonValue`，188 项绑定）并刷新黄金快照
  - [x] 更新 `compiler/{frontend/{generics.go,validate.go},capability/capability.go,lower/{types.go,lower.go},merge/merge.go,nir/types.go,docgen/{stdlib.go,docgen_test.go}}` 支持 `PatternJsonValue`
- [x] **M3**: 运行时与 Go Fork 后端实现
  - [x] 新增 `runtime/json/{json.go,json_test.go}`（手写 RFC 8259 严格解析器与确定性序列化器，零反射、零 `any`、零 `unsafe`）
  - [x] 更新 `bridge/go/support/support.go` 与 `toolchain/go/overlay/cmd/compile/internal/tynel/{types.go,natives.go,lower.go,collections.go,tynel_test.go}`，重编 Go Fork、验证四目标交叉编译并刷新工具链黄金哈希
- [x] **M4**: 端到端回归、GC 压力测试与文档收口
  - [x] 重编 `./bin/tynel`，新增 `tests/source/testdata/{json.ts,gc-visible-json.ts}` 与负向用例，更新 `cases.json`、`reference.json`、`source_test.go`、`internal/release/release_test.go`、`cmd/tynel/stdlib_test.go`
  - [x] 运行全量 `go test`、`./bridge/tsgo/check`、`./bridge/go/check`、`git diff --check`
  - [x] 产出 `docs/validation/s6b-11-json.md` 并更新 `docs/plans/stage-6b.md`
