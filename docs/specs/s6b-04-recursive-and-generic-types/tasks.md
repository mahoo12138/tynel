# S6B.4 任务清单

- [x] **M1**: 现状审计与规格落盘（`bridge/tsgo/_adapter`、`compiler/frontend`、`compiler/merge`、`compiler/capability`、`compiler/lower`、`compiler/nir`、`compiler/docgen`、`toolchain/go/overlay/.../tynel` 及 Go 1.27.3 具名类型 API）
- [x] **M2**: Frontend `TypeTable` / `KindRef`、Merge 重映射、Docgen 兼容与 Capability 环检测/泛型别名放行
  - [x] `compiler/frontend/{facts,type,validate,generics}.go`：新增 `KindRef`/`Type.Ref`/`TypeEntry`/`Facts.TypeTable`/`Alias.TypeParams` 及协归纳 `SameType`/`SameTypeSubst`
  - [x] `bridge/tsgo/_adapter/facts.go`：选择性 `TypeTable` 环回边提取与 `Alias.TypeParams` 提取，并同步前端适配器
  - [x] `compiler/merge/merge.go`：多模块 `TypeTable` 合并与 `Type.Ref` 偏移重映射
  - [x] `compiler/docgen/source.go`：`KindRef` 安全格式化
  - [x] `compiler/capability/capability.go`：活跃栈可终止环检测、拒绝无基例直接值环、放行泛型别名
- [x] **M3**: NIR 与 Lowering 递归类型表及泛型实例化
  - [x] `compiler/lower/types.go` 及调用点：两阶段 `KindRef` 预分配 + 协归纳去重 + 泛型替换
  - [x] `compiler/nir` 与 `compiler/lower` 单元测试
- [x] **M4**: Go Fork 两阶段具名结构体与全量验证
  - [x] `toolchain/go/overlay/cmd/compile/internal/tynel/{goir_adapter,types}.go`
  - [x] 重编 Go Fork、前端宿主与 `./bin/tynel`
  - [x] 端到端单文件/跨模块/负例/`GOGC=1` GC 压力测试
  - [x] 全量测试、桥接检查、更新 `docs/validation/s6b-04-recursive-and-generic-types.md` 与 `docs/plans/stage-6b.md`
