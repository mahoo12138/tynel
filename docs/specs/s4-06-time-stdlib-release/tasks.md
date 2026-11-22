# S4.6 任务清单：`@tynel/time` 与标准库发行验收

> 关联规格：[spec.md](./spec.md)

## Phase 1：实现、本地发行验证与全量回归

- [x] 1. `compiler/natives`：新增 `EffectClock = "clock"` 与 `9` 条 `tynel.time.*` 绑定（累计 `101` 项），更新单测与 `native-abi-v1.json`
- [x] 2. `compiler/stdlib`：新增 `declarations/time.d.ts`（`16` 项导出），新增 `tynel-stdlib/1` 版本与 `Snapshot`/`Encode()`，补齐 `stdlib-v1.json` 黄金快照与单测
- [x] 3. `cmd/tynel`：新增 `tynel dump stdlib`，更新 `tynel version` 与 `help` 文本
- [x] 4. `bridge/go/support` 与 `bridge/go/gc`：实现 `9` 个 `tynelTime*` 支持函数，泛化 `objectNativeHelper` 支持同时含对象参数与对象返回，新增 `native-time.nir.json` 与 `./bridge/go/check` 第 `23` 项
- [x] 5. `internal/release`、`examples/stdlib`、`tools/release` 与 `tools/clean-build`：升级 `release.json` 至 `schemaVersion: 2` 并校验 `stdlib` 摘要；新增覆盖 `8` 个模块的 `examples/stdlib/`，扩展打包自测与 `clean-build`
- [x] 6. 回归测试：补齐 `tests/source` 正向、`Node 22` 对照、`GOGC=1` 压力、负向用例及 `cmd/tynel` 多文件时钟/休眠/`dump stdlib` 回归
- [x] 7. 本地发行与篡改验收：运行 `./tools/package`、搬移验证与 `stdlib.digest` 篡改退出 `4` 验证
- [x] 8. 文档同步与串行全量复检：更新规格/计划/参考/兼容性矩阵与 `docs/validation/s4-06-time-stdlib-release.md`，串行跑通格式、链接、bridge、frontend 与全部 Go 测试包

## Phase 2：干净 worktree 发行构建与 Stage 4 收口（已完成）

- [x] 9. 提交 Phase 1 实现（`Task: S4.6`，本地提交 `b54bf53`）
- [x] 10. 运行 `./tools/clean-build --out out/clean/s4-06 --tests` 完成干净 worktree 全量工具链重建、测试、发行打包与空格/中文搬移验证
- [x] 11. 补充 [Stage 4 综合验收报告](../../validation/stage-4-stdlib.md) 与 [S4.6 验收记录](../../validation/s4-06-time-stdlib-release.md) 并收口
