# S6B.1 任务清单

- [x] 确认 S6B.0 决策并更新 `ADR 0006` 与 `docs/plans/stage-6b.md` 状态
- [x] 升级 `compiler/nir` 至 Schema `4`（`version.go` / `codec.go` / `verify.go` / `OpSetField` / `OpSetIndex`）并补充 v3 回放夹具与单测
- [x] 扩展 `compiler/capability` 支持对象字段与数组元素的简单赋值、复合赋值和自增自减，拒绝非法目标
- [x] 扩展 `compiler/lower` 降低对象字段与数组元素写入，确保严格从左到右求值顺序与单次求值
- [x] 适配 Go Fork `toolchain/go/overlay/cmd/compile/internal/tynel` 并重编编译器与运行 Fork 单测
- [x] 补充端到端正向/负向/运行时越界退出 `6` 测试与 `reference.json` 登记
- [x] 运行全量测试与检查并产出 `docs/validation/s6b-01-nir-v4-field-index-write.md`
