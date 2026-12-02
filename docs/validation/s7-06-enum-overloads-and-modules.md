# S7.6 验证与验收报告：`enum`、函数重载与模块默认导出/`export *`

## 1. 交付范围与架构结论

S7.6 实现了静态确定性的数字/字符串 `enum`、同文件函数与类方法重载、模块默认导出与默认/混合导入（`export default`、`import Foo from`、`import Foo, { bar } from`）以及桶文件透传再导出（`export * from`）。

- **零 NIR Schema / Go Fork / 运行时改动**：`enum` 成员在降低阶段直接折叠为 `OpNumber` / `OpString` 常量；函数与方法重载在调用点依据前端窄化后的返回类型插入 `OpUnwrap` / `rewrapUnion`；默认导出与 `export *` 在模块图与合并阶段完成静态解析与符号重映射。NIR Schema `5`、Go Fork overlay 与 `runtime/` 均无新增或修改。
- **前端与事实层**：
  - `compiler/frontend/{facts.go,validate.go}` 新增 `DeclEnum`、`EnumMember` 与 `Declaration.EnumMembers`，放行 `Node.Decl` 指向 `DeclEnum`，并在函数/方法重载调用点允许调用结果类型为实现体返回联合的窄化子类型。
  - `bridge/tsgo/_adapter/facts.go` 新增 `declareEnum`（支持从 `0` 自增、正负数字字面量、字符串字面量，并对 `const enum` 与计算成员打标）、函数/类方法重载签名过滤（`hasFunctionImplementation` / `hasMethodImplementation` + `GetSignatureFromDeclaration`）、`export default` 匿名/具名函数、匿名/具名类与 `ExportAssignment` 表达式导出（拒绝 `export =`）、默认/混合 `import`、`export * from`，以及默认导出类的真实类名回填。
- **模块图、合并、能力检查与降低器**：
  - `compiler/modules/modules.go` 与 `compiler/merge/merge.go` 支持 `export * from` 传递展开（跳过 `default`、显式导出覆盖星号再导出、菱形同目标去重、不同目标冲突报 `module.duplicate-export`、支持标准库模块星号再导出），并仅在直接标识符调用位置使用 `namedImportRefs` 回退解析默认导入函数，避免误匹配跨模块类静态方法调用。
  - `compiler/capability/{enum.go,capability.go,classes.go,capability_test.go}` 开放确定性 `enum`、重载、默认导出/导入与 `export *`，继续拒绝 `const enum`、计算枚举成员、数字枚举反向映射（`Color[0]`）、裸枚举名作运行时值、`declare function` 环境函数与 `export =`。
  - `compiler/lower/{enum.go,lower.go,classes.go,switch_union.go}` 实现 `tryEnumMemberRead`、`coerceCallResult`、`EnumDeclaration` / `ExportAssignment` 顶层无副作用放行、枚举字面量 `switch` 穷尽检查，以及默认导出类的 `classByName` 索引。

## 2. 自动化验证矩阵

| 验证项 | 命令 | 结果 |
| --- | --- | --- |
| S7.6 专项端到端（数字/字符串 `enum`、`switch` 穷尽、函数/方法重载、默认导出/混合导入、`export *` 桶文件、`GOGC=1`、负向拒绝） | `go test -count=1 -v -run 'TestS76' ./tests/source` | 5/5 通过（含 6 项负向子用例） |
| 编译器、运行时、工具链、架构守卫与 CLI 全量测试 | `go test -count=1 ./compiler/... ./runtime/... ./internal/toolchain ./internal/archtest ./cmd/tynel` | 全部通过（18 个编译器包 + 14 个运行时包 + 2 个内部包 + `cmd/tynel`） |
| 源码到原生全量端到端回归（含升级为 `program` 的 `default-export-anon`、`default-export-named`、`cap-export-star`） | `go test -count=1 ./tests/source` | 全部通过（说明：本机未安装 `node`，`TestNodeReference` 与专项内 Node 实时差分自动跳过，其余所有原生构建与运行断言均逐字节通过） |
| 原生与自举回归 | `go test -count=1 ./tests/native ./tests/bootstrap` | 全部通过 |
| 4 平台纯 Go 运行时交叉编译 | `GOOS=... GOARCH=... CGO_ENABLED=0 go build ./runtime/...`（`darwin/arm64`、`linux/arm64`、`linux/amd64`、`windows/amd64`） | 4/4 通过 |
| Go Fork 桥接验证 | `./bridge/go/check` | 全部通过 |
| TypeScript 前端桥接与外部消费者验证 | `./bridge/tsgo/check` | 全部通过 |
| 格式与尾随空白检查 | `git diff --check` | 零告警 |

## 3. 红线核对

- 零生成业务 `.go` 源码，零内置 JS 引擎，`typescript-go` 继续隔离于 `bridge/tsgo`。
- 零上游 Go `src/runtime` / `cmd/link` / `cmd/asm` 补丁，零 `reflect` / `unsafe.Pointer`。
- `GOGC=1 GOMAXPROCS=1` 压力测试通过，跨模块重载与默认导出对象/数组 100% 对 Go GC 可见。
- `tynel-stdlib/1`（12 模块、196 项原生绑定）100% 向后兼容。
