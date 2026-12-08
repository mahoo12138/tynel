# Tynel 正式发布基线与多维版本契约规范

> 状态：持续同步（历史冻结节点 2026-12-03 Stage 15 `S15.1`；当前由 [`docs/release-manifest.json`](../release-manifest.json) 自动同步）  
> 关联：[ROADMAP.md](../../ROADMAP.md)、[ADR 0008](../decisions/0008-engineering-maturity-stages-and-quality-system.md)、[ADR 0010](../decisions/0010-nir-schema-7-and-runtime-abi-v3.md)

## 1. 多维独立版本契约

按照 [ROADMAP.md](../../ROADMAP.md) 与 [LANGUAGE.md](../../LANGUAGE.md) 要求，Tynel 将编译器、语言规范、IR、运行时 ABI、原生 ABI、标准库、工具链与发布清单分离治理，禁止用单一版本号混同所有兼容性边界。下表由 `tools/release-manifest` 从源码与锁文件自动生成：

<!-- release-manifest:freeze-versions:start -->
| 契约维度 | 当前实测标识 / 版本（由 `docs/release-manifest.json` 同步） | 兼容性与治理说明 | 自动化守卫 |
| --- | --- | --- | --- |
| Compiler | `tynel 0.1.0`（Stage 23，SHA `96a4179`） | 精确版本与基线提交纳入统一 Release Manifest | `tools/release-manifest --check` |
| Language Spec | `tynel-lang/0.1`（`typescript-go` `typescript/v7.0.2` 基线） | 语法与语义由 Grammar Inventory（`351` `ast.Kind` / `112` `GrammarForm`）与 `compiler/sema` 守护 | `tools/grammar-inventory --check`、`compiler/sema` |
| NIR Contract | `SchemaVersion = 7`（`tynel-nir/7`，演进中（Stage 23，ADR 0010）） | 无损读取迁移 Schema `1..7`；严格拒绝未知字段与旧版静默降级 | `compiler/nir`、`internal/backend/nircheck` |
| Runtime ABI | 最新 `tynel-runtime-abi/3`（`gofork`: `tynel-runtime-abi/1`，`c99`: `tynel-runtime-abi/3`） | 退出码 `0..8` 固定；v3 在 v2 基础上增量扩展 `TynelClassMeta` / `TynelConstructor` | `compiler/abi`、`tests/native` |
| Native ABI | `tynel-native-abi/1`（`333` 项绑定，摘要 `89aa7a199ee3`） | 原生绑定以稳定 `NativeID` 与类型模式签名寻址，与宿主实现解耦 | `compiler/natives` |
| Standard Library | `tynel-stdlib/1`（`17` 个 `@tynel/*` 模块，摘要 `e7d8ddda93bd`） | 仅允许向后兼容增补导出；公共 `.d.ts` 零 Go 内部类型泄漏 | `compiler/stdlib/governance_audit_test.go` |
| Toolchain | `tynel-toolchain/1`（`go1.27.3`，补丁集 `462004ead5de`，运行时 `4475daf19669`） | 零 `src/runtime` 补丁；补丁集与运行时摘要纳入构建身份与密封发行校验 | `internal/toolchain`、`internal/release` |
| Release Manifest | `docs/release-manifest.json`（`schemaVersion = 1`）+ 发行包 `release.json`（`schemaVersion = 3`） | 统一仓库文档真源与密封发行包 SHA-256 供应链校验 | `tools/release-manifest`、`internal/release` |
<!-- release-manifest:freeze-versions:end -->

## 2. 发布退出码契约（冻结）

| 退出码 | 类别 | 语义 |
| --- | --- | --- |
| `0` | 成功 | 编译、检查或原生程序正常退出 |
| `1` | 源码/语义错误 | 语法错误、类型错误、语义校验失败 |
| `2` | 用法错误 | CLI 参数或子命令非法 |
| `3` | 能力限制 | 超出当前语言子集或后端能力矩阵 |
| `4` | 环境/供应链错误 | 缺少工具链、锁文件漂移、密封发行校验失败 |
| `5` | 内部故障 | 编译器内部不变量违背 |
| `6` | 运行时数据错误 | 数组越界、联合解包标签不符 |
| `7` | 测试断言失败 | `@tynel/test` 断言失败 |
| `8` | 未捕获异常 | 未被 `try`/`catch` 捕获的语言级 `Error` |
