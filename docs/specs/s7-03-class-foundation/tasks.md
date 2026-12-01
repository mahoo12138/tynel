# S7.3 任务清单

- [x] 起草 `docs/specs/s7-03-class-foundation/spec.md` 与任务清单
- [x] 扩展 `compiler/nir`（`OpAlloc` 与可变 `Global`）与 Go Fork `lower.go`（`alloc` 语句）并补充单测
- [x] 扩展 `bridge/tsgo/_adapter/facts.go`、`compiler/frontend` 与 `compiler/merge` 支持 `DeclClass`/`DeclConstructor`/`DeclMethod`/`DeclField`/`DeclStaticField` 与 `ThisKeyword`
- [x] 扩展 `compiler/capability`（`class` 检查、访问/结构检查、`extends` 拒绝与防未绑定 `this` 逃逸 `cap.unbound-method`）
- [x] 扩展 `compiler/lower` 降低类构造器、字段初始化顺序、实例/静态方法与静态字段初始化
- [x] 重编工具链并补充正向/负向/跨模块/Node 差分/`GOGC=1` 测试，产出 `docs/validation/s7-03-class-foundation.md`
