# S6.4 任务清单：API 与标准库文档生成器（`tynel doc`）

> 状态：已实现并验证（2026-11-28）
> 规格：[spec.md](./spec.md) · [验收记录](../../validation/s6-04-docgen.md)

- [x] 新建 `docs/specs/s6-04-docgen/spec.md` 与 `tasks.md`
- [x] 实现 `compiler/docgen` 包（`model.go`、`jsdoc.go`、`source.go`、`stdlib.go`、`discover.go`、`render.go`）及单测 `docgen_test.go`
- [x] 在 `internal/archtest/arch_test.go` 添加 `compiler/docgen` 分层依赖守卫
- [x] 实现 `cmd/tynel/doc_cmd.go` 并接入 `cmd/tynel/main.go` 与 `cmd/tynel/help.go`
- [x] 编写 `cmd/tynel/doc_cmd_test.go` 端到端测试（标准库 Markdown/JSON、单模块、多模块含本地依赖与测试文件过滤、搬移逐字节一致、语法/类型错误不产生残缺 `-o` 文件、未知标准库与非法参数负向覆盖）
- [x] 运行全量回归（`./tools/test`、`./bridge/go/check`、`./bridge/tsgo/check`、`./tools/build` 与实机 CLI 烟测），更新 `docs/plans/stage-6.md` 并沉淀 `docs/validation/s6-04-docgen.md`
