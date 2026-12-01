# S7.5 任务清单

- [x] 本地提交 S7.4（`35dd9dc`），起草 `docs/specs/s7-05-spread-and-in-narrowing/{spec.md,tasks.md}`
- [x] 扩展 `bridge/tsgo/_adapter/facts.go` 提取 `SpreadAssignment`、`in` 运算符与调用点 `hasSpread` 标记，并同步前端宿主
- [x] 扩展 `compiler/capability` 开放数组展开、对象展开、调用点展开（rest 与定长元组）与 `"prop" in obj` 检查
- [x] 扩展 `compiler/lower` 实现数组展开拼接、对象浅拷贝覆盖展开、调用点展开与 `in` 缩窄降级
- [x] 补充 `tests/source/spread_in_test.go`（正向/负向/跨模块/Node 差分/`GOGC=1`），更新既有负向夹具并完成全量回归与验收报告
