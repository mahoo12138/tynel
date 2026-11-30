# S6B.4: 递归对象/接口与泛型接口/泛型别名

- **Task ID**: `S6B.4`
- **Status**: `implemented`
- **Parent Plan**: `docs/plans/stage-6b.md`
- **ADR**: `docs/decisions/0006-bootstrap-readiness-language-and-stdlib.md`

## 1. 目标与边界

支持 TypeScript 自举所需的核心类型能力：

1. **递归对象与递归接口**（单递归、互递归、嵌套容器递归）：
   - 链表节点：`interface ListNode { value: number; next?: ListNode }` / `next: ListNode | undefined` / `next: ListNode | null`
   - 树结构：`interface TreeNode<T> { value: T; left?: TreeNode<T>; right?: TreeNode<T> }`
   - 互递归 AST：`interface Expr { kind: string; left?: Expr; stmt?: Stmt }` + `interface Stmt { kind: string; expr?: Expr; body: Stmt[] }`
   - 容器间接递归：`children: Node[]`、`List<Node>`、函数参数/返回值中的递归引用
2. **泛型接口与泛型类型别名**：
   - `interface Box<T> { value: T }`、`interface Result<T, E> { ok: boolean; value?: T; error?: E }`
   - `type Maybe<T> = T | undefined`、`type Mapper<A, B> = (a: A) => B`
   - 在变量/函数参数/返回值注解、对象字面量以及泛型函数内部实例化并正确单态化
3. **非法无基例递归拒绝**：
   - 拒绝无可选属性、无 nullable 联合、无数组/List/函数阻断的直接值环（如 `interface Bad { self: Bad }`、`interface A { b: B }; interface B { a: A }`），报 `cap.bad-type`。

### 架构红线（不可违背）

- 零用户业务 `.go` 代码生成；
- 零内置 JS 引擎；
- `typescript-go` 句柄不得泄漏出 `bridge/tsgo`；
- 零上游 Go `src/runtime`、`cmd/link`、`cmd/asm` 补丁，仅在 `toolchain/go/overlay/cmd/compile/internal/tynel/` 内完成；
- 递归结构体指针全部由 Go 编译器生成标准 GC 可见指针类型（通过 `GOGC=1` 压力测试）；
- 保持 4 目标 `CGO_ENABLED=0` 交叉编译兼容与非递归 `Facts` JSON 100% 向后兼容。

## 2. 技术设计

### 2.1 Frontend `TypeTable` 与 `KindRef`

- 在 `compiler/frontend` 中新增：
  - `KindRef Kind = "ref"`
  - `Type.Ref int`（`json:"ref,omitempty"`，仅 `KindRef` 使用，1-based 指向 `Facts.TypeTable`）
  - `TypeEntry { ID int; Type Type }`
  - `Facts.TypeTable []TypeEntry`（`json:"typeTable,omitempty"`）
  - `Alias.TypeParams []string`（`json:"typeParams,omitempty"`）
- **选择性入表策略**（`bridge/tsgo/_adapter/facts.go`）：
  - `factTypeBuilder` 维护当前活跃 `*checker.Type` 栈与回边标记；
  - 非递归类型完全保持内联输出，确保现有非递归 `Facts` JSON 与黄金测试零漂移；
  - 当构建过程中遇到已在活跃栈上的 `*checker.Type`（环回边）时，按需为其分配 `TypeTable` ID（1-based），返回 `{Kind: "ref", Ref: id, Name: name}`；外层退出时将展开体写入 `TypeTable` 并缓存 `typeTableByPtr[t] = id`，后续同一类型复用该 `Ref`；
  - 提升安全上限：`maxFactTypeDepth = 32`、`maxFactTypeNodes = 512`（`compiler/frontend/type.go` 中 `maxTypeDepth = 32`、`maxTypeNodes = 1024`）。
- **合并与文档兼容**：
  - `compiler/merge/merge.go` 合并多模块 `Facts.TypeTable` 时按模块偏移量重映射所有 `Type.Ref`（包含 `TypeTable` 条目本身、函数/类/变量/表达式/调用/别名中的类型）；
  - `compiler/docgen/source.go` 支持 `KindRef` 渲染（优先展示 `Name`，防环展开）。

### 2.2 协归纳结构等价与泛型替换

- 在 `compiler/frontend` 提供 `(f *Facts) SameType(a, b *Type) bool` 与 `(f *Facts) SameTypeSubst(a *Type, substA map[string]Type, b *Type, substB map[string]Type) bool`：
  - 通过已访问 `(refA, refB)`（或展开后的引用对）集合执行协归纳等价判定，支持跨模块合并后不同 `Ref` ID 的同构递归类型比较，以及泛型函数内 `TreeNode<T>[T=number]` 与 `TreeNode<number>` 的比较；
  - `ResolveType`、`TypeParametersOf`、`ContainsTypeParameter`、`InferTypeParams`、`SubstituteType`、`Combine` 均通过 `Facts` 感知 `KindRef` 并防止在环上无限递归。

### 2.3 Capability 环检测与泛型别名放行

- 在 `compiler/capability/capability.go` 中：
  - 将 `frontend.SameType` 替换为 `c.facts.SameType`；
  - 以活跃 `Ref` 栈替代硬编码 `depth > 16` 截断：记录路径上是否经过“可终止阻断点”（可选属性 `Optional`、含 `undefined`/`null` 的可空联合、数组 `KindArray`、`KindList` 或函数 `KindFunction`）。若回到栈上已有 `Ref` 且路径包含至少一个阻断点则放行；若形成无阻断的直接值环则拒绝并报 `cap.bad-type`；
  - 对带 `TypeParams` 的 `Alias` 声明，在校验 `alias.Type` 时临时将 `alias.TypeParams` 绑定进 `c.typeParams`，不再直接报 `cap.unsupported-syntax`。

### 2.4 NIR 与 Lowering 两阶段递归类型表

- `compiler/nir/types.go` 的 `checkTypes` 已支持通过 `TypeID` 引用的有环图，补充单测验证递归对象/联合/容器/互递归场景；
- `compiler/lower/types.go` 改造 `typeTable`：
  - 遇到 `KindRef` 时，先查找是否已存在与 `(ref, subst)` 协归纳等价的已注册 NIR `TypeID`；
  - 若不存在，先预分配 `nir.TypeDef.ID` 并占位（注册 `(ref, subst) -> nirID`），再递归降低子字段/成员并回填 `TypeDef`，最后执行去重与规范化；
  - 泛型函数单态化实例化递归泛型接口（如 `TreeNode<T>`）时，以 `(ref, subst)` 正确展开为具体的闭环 NIR `TypeDef`。

### 2.5 Go Fork 两阶段具名自引用结构体

- 在 `toolchain/go/overlay/cmd/compile/internal/tynel/goir_adapter.go` 新增薄封装：
  - `irNewNamedType(pos irPos, sym *irSym) *irType`
  - `irSetUnderlying(named, underlying *irType)`
  - `irDeferCheckSize()` / `irResumeCheckSize()`
- 在 `toolchain/go/overlay/cmd/compile/internal/tynel/types.go` 中：
  - `loadSupport` 构建类型表前调用 `irDeferCheckSize()`，全部底层结构体填充完成后调用 `irResumeCheckSize()`；
  - 为 `object`、`tuple`、`union`、`list` 等结构体先创建具名 `TFORW` 类型（如 `_tynel_obj_<id>`）及其指针类型 `irNewPtr(named)` 并提前注册到 `s.objects`/`s.byPointer` 等映射，再递归解析字段类型，最后调用 `irSetUnderlying(named, irNewStruct(fields))`，彻底解除对递归 NIR 类型 ID 的拒绝。

## 3. 验证策略

- **Frontend / Merge / Capability / Lower / NIR 单元测试**：覆盖 `TypeTable` 校验、跨模块 `Ref` 重映射、协归纳等价、合法递归放行、非法直接环拒绝、泛型别名放行与带环 NIR 降低；
- **Go Fork 单元测试**：`./tools/toolchain/build-fork --test-fork`，验证自引用与互递归 NIR `TypeDef` 构造；
- **端到端编译与执行测试**：
  - 深度 > 50 的递归链表、泛型二叉树 `TreeNode<T>`、互递归 `Expr`/`Stmt` AST、`Box<T>`、`Result<T, E>`、`Maybe<T>`、`Mapper<A, B>` 及泛型函数互操作；
  - 多文件跨模块递归接口与泛型接口；
  - 负例 `errors/recursive-direct-cycle.ts`（预期 `cap.bad-type`），更新原 `errors/generic-alias.ts`；
  - `GOGC=1 GOMAXPROCS=1` 递归结构体 GC 压力测试；
- **红线与桥接检查**：`./bridge/go/check`、`./bridge/tsgo/check`、`go test -count=1 ./compiler/... ./internal/... ./runtime/... ./cmd/... ./tests/...`。
