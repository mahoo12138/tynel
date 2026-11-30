# S6B.5 任务清单

- [x] **M1**: 提交 S6B.4（`01a56e3`）并完成 S6B.5 现状审计与规格落盘
- [x] **M2**: 前端提取与能力检查
  - [x] `bridge/tsgo/_adapter/facts.go`：字面量类型值提取、标量联合去重坍缩、`CaseBlock`/`CaseClause`/`DefaultClause` 骨架提取与预算提升，并同步前端适配器
  - [x] `compiler/frontend/type.go`：`Type.Literal` 与多成员无序 `KindUnion` 协归纳等价
  - [x] `compiler/capability/{capability.go,switch_union.go}`：多成员联合、联合共有属性读取、`typeof` 缩窄与模糊判断拒绝、`switch` 语句检查与非空 fallthrough 拒绝
- [x] **M3**: NIR 与降低器支持
  - [x] `compiler/nir/{codec,returns}.go`：默认预算提升与 `while(true)` 带 `break` 精确返回分析
  - [x] `compiler/lower/{types,lower,switch_union}.go`：多成员联合去重/同形判别标签匹配/子超联合转换/共有字段读取/`typeof` 降低/`switch` 扁平 `while(true)` 降低
  - [x] 补齐 `frontend` / `capability` / `lower` / `nir` 单元测试
- [x] **M4**: Go Fork 核查与全量验证
  - [x] 核查并同步 `toolchain/go/overlay/cmd/compile/internal/tynel/nir.go` 多成员联合与 `while(true)` 返回分析，重编 Go Fork 与 `./bin/tynel`
  - [x] 端到端测试（32 标签判别联合 AST 求值器、`typeof`、`switch`、负例、`GOGC=1`）
  - [x] 全量测试、桥接检查、产出 `docs/validation/s6b-05-literals-unions-switch.md` 并更新 `docs/plans/stage-6b.md`
