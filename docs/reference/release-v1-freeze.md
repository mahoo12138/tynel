# Tynel 正式发布基线与七维版本冻结规范（v1 Freeze）

> 状态：已冻结（2026-12-03，Stage 15 `S15.1`）
> 关联：[ROADMAP.md](../../ROADMAP.md) 第 8.1 节与阶段 15、[ADR 0008](../decisions/0008-engineering-maturity-stages-and-quality-system.md)

## 1. 七维独立版本契约

按照 [ROADMAP.md](../../ROADMAP.md) 要求，Tynel 将语言、编译器、IR、运行时 ABI、原生 ABI、标准库与工具链版本分离治理，禁止用单一版本号混同所有兼容性边界：

| 契约维度 | 冻结标识 / 版本 | 兼容性承诺 | 自动化守卫 |
| --- | --- | --- | --- |
| Language Spec | TypeScript 语法入口（`typescript/v7.0.2` 基线）+ Tynel 自有语义 | 语法向后兼容；未支持构造给出确定性编译期诊断（退出 `3`） | `compiler/sema`、`tests/source/sema_*` |
| NIR Contract | `SchemaVersion = 6`（`tynel-nir/6`） | 不兼容变更必须递增 `SchemaVersion`；严格拒绝未知字段与旧版静默降级 | `compiler/nir`、`internal/backend/nircheck` |
| Runtime ABI | `tynel-runtime-abi/1`（Go Fork）与 `tynel-runtime-abi/2`（独立 C99 布局） | 退出码 `0..8` 固定；v2 严格扩展 v1 且零 Go 内部类型泄漏 | `compiler/abi`、`tests/native/platform_maturity_test.go` |
| Native ABI | `tynel-native-abi/1` | 原生绑定以稳定 `NativeID` 与类型模式签名寻址，与宿主实现解耦 | `compiler/natives` |
| Standard Library | `tynel-stdlib/1`（17 个 `@tynel/*` 模块；Stage 19/20 兼容增补 `@tynel/sync`） | 仅允许向后兼容增补导出；公共 `.d.ts` 零 Go 内部类型泄漏 | `compiler/stdlib/governance_audit_test.go` |
| Toolchain | `tynel-toolchain/1`（Go `go1.27.3` Fork，零 `src/runtime` 补丁） | 工具链补丁集与运行时摘要纳入构建身份与密封发行校验 | `internal/toolchain`、`internal/release` |
| Release Manifest | `release.json` `schemaVersion = 3` | 覆盖全部必需文件 SHA-256/权限、标准库摘要与工具链身份 | `internal/release/supply_chain_audit_test.go` |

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
