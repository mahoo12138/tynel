# S6.1 任务清单：项目清单、包管理与锁文件供应链校验

> 状态：已完成（2026-11-26）
> 规格：[spec.md](./spec.md) · [验收记录](../../validation/s6-01-manifest-pkg-lock.md)

- [x] 实现 `compiler/manifest` 核心数据模型与校验：`semver.go`、`manifest.go`、`lock.go`（`tynel.json` / `tynel.lock` schema v1、包名与保留域检查、semver 约束匹配、确定性树摘要）
- [x] 实现 `compiler/manifest` 归档解包与缓存、依赖图解析与锁校验：`archive.go`、`resolve.go`、`workspace.go`（实现 `compiler/project.Resolver`、严格导出与无幽灵依赖封装、包级环/版本冲突检测、`.work/pkg/` 内容寻址缓存）
- [x] 为 `compiler/manifest` 补充完整正向与负向单元测试（`manifest_test.go`）
- [x] 扩展 `bridge/tsgo/_adapter/adapter.go`、`bridge/tsgo/consumer/main.go` 与 `internal/host/host.go` 支持包说明符 `Paths` 映射透传并同步 `_adapter` 副本
- [x] 将 `internal/build/identity.go` 升级至 schema v4（支持 `LockSHA256` 与 `File.DiskPath`），更新 `internal/build` 测试与 `internal/archtest` 分层依赖守卫
- [x] 实现 `cmd/tynel/pkg.go`（`tynel init` 与 `tynel pkg lock|verify|list|cache`），并在 `cmd/tynel/main.go`、`source.go`、`help.go` 接入 `tynel.json` 项目根/默认入口与包解析器
- [x] 补充 `cmd/tynel/pkg_test.go` 端到端集成测试（`init`、多包 `path`+`archive` 锁定/校验/构建/运行、离线缓存复用、目录搬移哈希一致、全部负向探针）
- [x] 运行全量回归（`./tools/test`、`./bridge/go/check`、`./bridge/tsgo/check`、端到端实测），更新 `docs/plans/stage-6.md` 并沉淀 `docs/validation/s6-01-manifest-pkg-lock.md`
