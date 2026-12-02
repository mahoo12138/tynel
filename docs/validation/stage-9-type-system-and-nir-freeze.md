# Stage 9 综合验收报告：类型系统独立化与 NIR 契约冻结

> 验收日期：2026-12-02
> 阶段范围：`S9.0`–`S9.6`（独立语义层 `compiler/sema`、用户类型守卫 `x is T`、高级类型与内置工具类型、`tsgo` Checker 脱钩模式、NIR Schema 6 长期契约冻结）
> 关联计划：[Stage 9 实施计划](../plans/stage-9.md)、[类型系统语义 RFC](../language/semantics/type-system.md)、[NIR Schema 6 契约规范](../reference/nir-spec-v6.md)

## 1. 交付总览

| 节点 | 提交 | 核心交付 | 验证记录 |
| --- | --- | --- | --- |
| `S9.0` | `e1db2a3` | 阶段计划、`docs/language/semantics/type-system.md` RFC、`S9.1` 规格与任务拆分 | — |
| `S9.1` | `8a719f5` | 纯 Go 独立语义层 `compiler/sema`（结构子类型、协归纳递归等价、高级类型求值器、控制流与只读检查） | [s9-01-semantic-layer.md](s9-01-semantic-layer.md) |
| `S9.2` | `9b9c2f4` | 用户类型守卫 `x is T`（函数与类方法）、`frontend.Declaration.TypePredicate`、`sema` 流敏感缩窄、`asserts` 能力拦截 | [s9-02-type-guards.md](s9-02-type-guards.md) |
| `S9.3` | `0b4aa5a` | 交叉类型 `A & B` 展平、`keyof T`、`T[K]`、泛型约束 `extends` 与默认类型参数、`Partial`/`Required`/`Readonly`/`Pick`/`Omit`/`Record` | [s9-03-advanced-types.md](s9-03-advanced-types.md) |
| `S9.4` | `9fc5469` | `tsgo` `SyntaxOnly` 脱钩模式、`frontend.DecodeUnvalidated`、`TYNEL_CHECKER=sema\|dual` 管线集成与独立诊断回归 | [s9-04-sema-integration.md](s9-04-sema-integration.md) |
| `S9.5` | `58227af` | NIR Schema 6 长期契约冻结（`tynel-nir/6-frozen`、`Frozen = true`）、`docs/reference/nir-spec-v6.md`、`compiler/nir/conformance_test.go` | `TestNIRv6*` |
| `S9.6` | 本次收口 | 文档基线刷新、四目标 `CGO_ENABLED=0` 编译、全仓回归与综合验收报告 | 本文 |

## 2. 全量回归与交叉编译结果

| 验收项 | 命令 | 结果 |
| --- | --- | --- |
| 主程序构建 | `./tools/build` | PASS |
| 四目标 `CGO_ENABLED=0` 静态编译 | `GOOS={darwin,linux} GOARCH={arm64,amd64} CGO_ENABLED=0 go build ./runtime/...` | PASS（4/4 目标全绿） |
| 编译器全包测试 | `go test -count=1 ./compiler/...` | PASS（20/20 包，含 `compiler/sema` 与 `compiler/nir` `TestNIRv6*`） |
| 内部子系统全包测试 | `go test -count=1 ./internal/...` | PASS（11/11 包，含 `archtest`、`host`、`lsp`、`release`、`testrunner`） |
| 原生与自举试金石测试 | `go test -count=1 ./tests/native ./tests/bootstrap` | PASS（`tests/native` 34.7s，`tests/bootstrap` 17.9s） |
| 前端适配包与 CLI 全量验证 | `./bridge/tsgo/check` | PASS（全部通过） |
| Stage 9 源码端到端测试 | `go test -v -count=1 ./tests/source -run "TestS92\|TestS93\|TestS94\|TestManifest\|TestIdentityChain\|TestSerialization"` | PASS（含 `GOGC=1 GOMAXPROCS=1` 压测与 `TYNEL_CHECKER=sema` 独立语义检查） |

## 3. 架构红线复核

- **零业务 `.go` 源码生成**：全部用户代码经由 NIR Schema 6 与 Go Fork IR 桥接直出机器码。
- **零内置 JS 引擎**：无 V8 / QuickJS / Goja 依赖。
- **`typescript-go` 严格隔离**：仅限 `bridge/tsgo/_adapter`，且已实证 `SyntaxOnly: true` 下核心语义裁决可脱离 `tsgo` Checker 由 `compiler/sema` 独立完成。
- **零上游 Go `src/runtime` / `cmd/link` / `cmd/asm` 补丁**：保持 `tools/toolchain/go.lock.json` 补丁清单不变。
- **100% Go GC 可见与四目标静态构建**：`GOGC=1 GOMAXPROCS=1` 与四目标 `CGO_ENABLED=0` 全部通过。
- **100% 向后兼容**：`tynel-stdlib/1`（16 模块）、`tynel-native-abi/1`（249 项绑定）与 `NIR v1`–`v5` → `v6` 迁移零破坏。
