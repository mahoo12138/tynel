# S7.4 任务清单

- [x] 起草 `docs/specs/s7-04-inheritance-and-instanceof/spec.md` 与任务清单
- [x] 扩展 `runtime/tynelrt/unwind.go`、`compiler/nir` 与 Go Fork 支持 `Error` 子类标签/载荷（`OpErrorClassID`、`OpErrorAttach`、`OpErrorSetName`、`OpErrorUnwrap`）
- [x] 扩展 `bridge/tsgo/_adapter/facts.go`、`compiler/frontend` 与 `compiler/merge` 提取并合并 `extends` 基类引用、`abstract` 标记、`SuperKeyword` 与 `instanceof`
- [x] 扩展 `compiler/capability` 支持 `extends`、`super`、`abstract`、`instanceof` 与 `class MyError extends Error`
- [x] 扩展 `compiler/lower` 实现继承树统一对象布局、`$classId` 标签、`$init` 构造链、受控虚分派、`$vcall$`、`instanceof` 与自定义 `Error` 子类
- [x] 重编工具链并补充正向/负向/跨模块/Node 差分/`GOGC=1` 测试，产出 `docs/validation/s7-04-inheritance-and-instanceof.md`
