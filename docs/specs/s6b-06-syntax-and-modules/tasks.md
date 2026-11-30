# S6B.6 任务清单

- [x] **M1**: 提交 S6B.5（`4e6866c`）并完成 S6B.6 现状审计与规格落盘
- [x] **M2**: 前端提取与结构化事实支持
  - [x] `bridge/tsgo/_adapter/{facts.go,adapter.go}`：模板插值、`HasDefault` 初始化表达式、`Rest` 剩余参数、对象/元组解构 `BindingPattern`、再导出 `ExportDeclaration` 与命名空间导入 `NamespaceImport`（并同步至 `.work/frontend/typescript-go/tyneladapter/`）
  - [x] `compiler/frontend/{facts.go,type.go,signature.go,validate.go}`：新增 `Rest`、`FromModule`/`FromName`、`Namespace` 字段、变长 `Arity` 与事实校验
- [x] **M3**: 能力检查、模块图/合并、NIR/Fork 与降低器实现
  - [x] `runtime/tynelrt/format.go`、`bridge/go/support/support.go`、`compiler/nir/`、`toolchain/go/overlay/cmd/compile/internal/tynel/`：新增 `NumberToString` 与 NIR `toString` 表达式
  - [x] `compiler/capability/`：模板插值、默认/剩余参数、基础解构、再导出与命名空间导入白名单及负例拒绝
  - [x] `compiler/modules/`、`compiler/merge/`：再导出链解析与命名空间成员静态解析
  - [x] `compiler/lower/`：模板插值、默认/剩余参数、解构声明与参数解构降低
- [x] **M4**: 端到端测试、全量验证与文档收口
  - [x] 重编 Go Fork 与 `./bin/tynel`，新增 S6B.6 端到端测试与跨模块 CLI 测试
  - [x] 运行全量 `go test`、`./bridge/tsgo/check`、`./bridge/go/check`、`git diff --check`
  - [x] 产出 `docs/validation/s6b-06-syntax-and-modules.md` 并更新 `docs/plans/stage-6b.md`
