# S6B.8 任务清单

- [x] **M1**: 提交 S6B.7（`0b7dea7`）并完成 S6B.8 现状审计与规格落盘
- [x] **M2**: 类型系统与契约扩展
  - [x] `compiler/stdlib/declarations/collections.d.ts`、`compiler/stdlib/stdlib.go`、`compiler/natives/{pattern.go,natives.go}`：新增 `Map<K, V>`、`Set<T>` 与 21 项集合原生绑定并同步黄金快照
  - [x] `bridge/tsgo/_adapter/facts.go`、`compiler/frontend/{type.go,generics.go}`、`compiler/merge/merge.go`、`compiler/docgen/source.go`：支持 `KindMap` / `KindSet` 与 `PatternMap`/`PatternSet`/`PatternOptional`/`PatternFunc`
  - [x] `compiler/nir/{types.go,codec.go,verify.go}`、`compiler/capability/capability.go`、`compiler/lower/{types.go,lower.go}`：支持 `TypeKindMap` / `TypeKindSet`、标量键校验、`===`/`!==` 引用比较与 `OpNative` 降低
- [x] **M3**: 运行时与 Go Fork 后端降低
  - [x] `runtime/collections/collections.go`、`bridge/go/support/support.go`：实现 `SameValueZero` 键规范化与零反射 `StableSort`
  - [x] `toolchain/go/overlay/cmd/compile/internal/tynel/{nir.go,goir_adapter.go,types.go,natives.go,collections.go,lower.go}`：实现 `Map<K, V>`、`Set<T>` 与 21 项多态集合助手，重编 Go Fork 并通过 `--test-fork` 与四目标交叉编译，刷新工具链黄金哈希
- [x] **M4**: 端到端回归、GC 压力测试与文档收口
  - [x] 重编 `./bin/tynel`，新增 `collections-complete.ts`、`gc-visible-collections-complete.ts` 与负向用例，同步 `cases.json` / `reference.json` / `source_test.go`
  - [x] 运行全量 `go test`、`./bridge/tsgo/check`、`./bridge/go/check`、`git diff --check`
  - [x] 产出 `docs/validation/s6b-08-collections-complete.md` 并更新 `docs/plans/stage-6b.md`
