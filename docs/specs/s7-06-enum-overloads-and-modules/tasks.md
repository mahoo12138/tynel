# S7.6 任务清单：`enum`、函数重载与模块默认导出/`export *`

- [x] M1：调研前端适配、模块图/合并、能力检查与降低器现有机制，落盘 S7.6 规格与任务文档
- [x] M2：扩展 `compiler/frontend` 与 `bridge/tsgo/_adapter`（`enum`、重载、默认导出/导入、`export *`），同步前端宿主并验证 `compiler/frontend`
- [x] M3：实现 `compiler/modules`、`compiler/merge`、`compiler/capability` 与 `compiler/lower`，通过全量 `compiler/...` 测试
- [x] M4：重新构建 CLI，更新旧负向夹具与 `bridge/tsgo/check` / `bridge/tsgo/consumer`，新增 S7.6 端到端与 `GOGC=1` 测试，完成全量回归与验收报告并本地提交
