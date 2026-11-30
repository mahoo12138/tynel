# S6B.4 验证报告：递归对象/接口与泛型接口/泛型别名

- **任务编号**：`S6B.4`
- **规格文档**：[docs/specs/s6b-04-recursive-and-generic-types/spec.md](../specs/s6b-04-recursive-and-generic-types/spec.md)
- **验证日期**：2026-11-30
- **验证环境**：macOS `darwin/arm64`，Go 1.27.3（隔离 Go Fork 工具链 `tynel-toolchain/1`，`overlay` 模式，零上游 `src/runtime` / `cmd/link` / `cmd/asm` 补丁）

## 1. 交付摘要

1. **前端 `TypeTable` / `KindRef` 与协归纳类型系统（`compiler/frontend`、`bridge/tsgo/_adapter`）**：
   - 新增 `KindRef = "ref"`、`Type.Ref`（1-based）、`TypeEntry`、`Facts.TypeTable` 与 `Alias.TypeParams`，非递归类型保持内联输出，确保既有 `Facts` JSON 100% 向后兼容。
   - `bridge/tsgo/_adapter/facts.go` 实现选择性 `TypeTable` 环回边提取（严格在 `checker.TypeFlagsObject` 节点断环，保证 `T` 与 `T | undefined` 保持同相位展开）并同步至 `.work/frontend/typescript-go/tyneladapter/`。
   - 在 `compiler/frontend/{type,generics,validate}.go` 实现指针键协归纳 `Facts.SameType` / `SameTypeSubst`、`InferTypeParams`、`ContainsTypeParameter`、`TypeByRef`、`RemapTypeRefs` 及 `TypeTable` 完整性校验。
2. **多模块合并、文档生成与能力检查（`compiler/merge`、`compiler/docgen`、`compiler/capability`）**：
   - `compiler/merge/merge.go` 支持多模块 `TypeTable` 拼接与全量 `Type.Ref` 偏移重映射。
   - `compiler/docgen/source.go` 支持 `KindRef` 安全渲染与 `ResolveType` 防环展开。
   - `compiler/capability/capability.go` 用基于活跃 `Ref` 栈与阻断深度（`typeCheckState`）的可终止环检测替换旧 `depth > 16` 限制：放行经由可选属性（`?`）、可空联合（`T | null` / `T | undefined`）、数组、`List<T>` 或函数阻断的递归对象/互递归接口；拒绝无阻断直接值环（如 `interface Bad { self: Bad }` → `cap.bad-type`）；放行泛型 `Alias` 声明并在校验体时临时绑定 `alias.TypeParams`。
3. **NIR 降低与递归泛型单态化（`compiler/lower`）**：
   - `compiler/lower/types.go` 实现两阶段 `idRef` 预分配与基于 `Facts.SameTypeSubst` 的 `refCache` 协归纳去重，支持递归类型与泛型接口（如 `TreeNode<number>` 与 `TreeNode<string>`）分别单态化为闭环 NIR `TypeTable` 节点。
   - `compiler/lower/lower.go` 泛型调用推导切换为 `l.facts.InferTypeParams(params, actuals)`，完整保留递归 `KindRef`。
4. **Go Fork 两阶段具名自引用结构体（`toolchain/go/overlay/cmd/compile/internal/tynel/`）**：
   - `goir_adapter.go` 新增 `irNewNamedType`、`irSetUnderlying`、`irDeferCheckSize`、`irResumeCheckSize` 四个受控薄封装。
   - `types.go` 在 `loadSupport` 外层包裹 `irDeferCheckSize()` / `defer irResumeCheckSize()`，将 `object`、`list`、`tuple`、`union` 统一升级为两阶段具名类型（`_tynel_obj_<id>`、`_tynel_list_<id>`、`_tynel_tuple_<id>`、`_tynel_union_<id>`），解除递归 NIR 类型 ID 阻断并生成 Go GC 完全可见的标准指针结构体。

## 2. 实际执行的验证命令与结果

| 验证项 | 命令 | 结果 |
| --- | --- | --- |
| Go Fork 编译与内部包单测 | `./tools/toolchain/build-fork && ./tools/toolchain/build-fork --test-fork` | **PASS**（`cmd/compile/internal/tynel` 全部 9 项测试通过） |
| 全量核心 Go 测试套件（无缓存） | `go test -count=1 ./compiler/... ./internal/... ./runtime/... ./cmd/... ./tests/...` | **PASS**（全部 43 个含测试包全绿：`compiler/*` 18 包、`internal/*` 11 包、`runtime/*` 11 包、`cmd/tynel`、`tests/native`、`tests/source`） |
| 递归与泛型专项端到端及 GC 压测 | `go test -count=1 -v ./tests/source -run 'TestPrograms/(recursive-and-generic-types\|generic-alias)\|TestErrors/recursive-direct-cycle\|TestGCVisibleRecursive'` | **PASS**（深度 60 链表、泛型递归 `TreeNode<T>`、互递归 `Expr`/`Stmt` AST、`Box<T>`/`Result<T, E>`/`Maybe<T>`/`Mapper<A, B>`、`List<ListNode>`、`generic-alias` 升级为正向用例输出 `1`、`recursive-direct-cycle` 报 `cap.bad-type`、`GOGC=1 GOMAXPROCS=1` 压测输出 `204620`） |
| 跨模块递归/泛型接口 CLI 与 GC 压测 | `go test -count=1 -v ./cmd/tynel -run 'TestCrossModuleRecursiveAndGenericTypesCLI'` | **PASS**（`GOGC=1 GOMAXPROCS=1` 下跨模块递归与泛型接口程序输出 `42\n15\n`） |
| TypeScript 前端桥接检查 | `./bridge/tsgo/check` | **PASS**（全部检查通过） |
| Go 后端桥接检查 | `./bridge/go/check` | **PASS**（全部 26 项检查通过） |
| 工作区格式与空白检查 | `git diff --check` | **PASS**（零格式与尾随空白问题） |

## 3. 架构红线核查

- 零用户业务 `.go` 源码生成：已确认（递归结构体与值操作全部通过 Go Fork `cmd/compile/internal/tynel` 直接构造 Go IR）。
- 零 JS 引擎嵌入、零 `typescript-go` 句柄泄漏出 `bridge/tsgo`：已确认（`./bridge/tsgo/check` 与 `internal/archtest` 全绿）。
- 零上游 Go `src/runtime`、`cmd/link`、`cmd/asm` 补丁：已确认（仅修改 `toolchain/go/overlay/cmd/compile/internal/tynel/{goir_adapter,types}.go`）。
- GC 指针可见性：已确认（单文件 `TestGCVisibleRecursive` 与跨模块 `TestCrossModuleRecursiveAndGenericTypesCLI` 均在 `GOGC=1 GOMAXPROCS=1` 激进回收模式下运行通过）。
- 四目标 `CGO_ENABLED=0` 兼容性与非递归 `Facts` 向后兼容性：已确认（全量 `runtime/...`、`internal/release`、`internal/toolchain`、`internal/lsp` 与 `compiler/docgen` 回归全绿）。
