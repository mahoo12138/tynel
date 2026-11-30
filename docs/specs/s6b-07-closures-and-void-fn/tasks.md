# S6B.7 任务清单

- [x] **M1**: 提交 S6B.6（`c660b54`）并完成 S6B.7 现状审计与规格落盘
- [x] **M2**: NIR Schema 4 `OpClosure` 与 Go Fork 闭包降低
  - [x] `compiler/nir/{nir.go,codec.go,verify.go}`：新增 `OpClosure = "closure"` 语句及编解码/校验支持，补齐单测
  - [x] `toolchain/go/overlay/cmd/compile/internal/tynel/{goir_adapter.go,inject.go,lower.go}`：通过 `ir.NewClosureFunc` + `ir.NewClosureVar` + `ODCL` 降低 `OpClosure`，重编 Go Fork 并通过 `--test-fork`
- [x] **M3**: 能力检查与降低器实现
  - [x] `compiler/capability/`：放开 `void` 匿名函数与词法闭包捕获，允许闭包内写入捕获的外层局部 `let`
  - [x] `compiler/lower/`：实现闭包捕获分析、可变 `let` 单字段对象堆单元装箱、多层嵌套闭包穿透、`for`/`for...of` 每轮独立闭包语义、泛型单态化闭包装箱与 `void` 匿名函数降低
  - [x] 更新/补齐 `compiler/nir`、`compiler/capability` 与 `compiler/lower` 单元测试
- [x] **M4**: 端到端回归、GC 压力测试与文档收口
  - [x] 重编 `./bin/tynel`，新增 S6B.7 端到端正负用例与 `GOGC=1` 闭包 GC 压测
  - [x] 运行全量 `go test`、`./bridge/tsgo/check`、`./bridge/go/check`、`git diff --check`
  - [x] 产出 `docs/validation/s6b-07-closures-and-void-fn.md` 并更新 `docs/plans/stage-6b.md`
