# 路线图与质量体系

Tynel 已完成从 MVP（Stage 01–06）到 **Stage 26（语言可靠性与跨平台一致性认证）** 的全部阶段建设，统一版本真源由仓库内的 `docs/release-manifest.json` 与 `docs/language/grammar-inventory-ts702.json` 驱动并由 CI 守卫零漂移。

## 阶段里程碑台账

| 阶段 | 主题 | 核心交付 | 状态 |
| --- | --- | --- | --- |
| MVP / Stage 0–1 | 语言宪章与首版编译器 | 隔离工具链、`frontend.Facts` 边界、首版 NIR 与原生二进制验收 | 已完成 |
| Stage 2–3 | 核心值模型与控制流 | UTF-16 字符串、对象、数组/元组、可空联合、函数值、泛型、可选链与循环标签 | 已完成 |
| Stage 4–6 | 标准库、Go Fork 与工具链 | 首批 `@tynel/*` 模块、overlay Go Fork、`pkg`/`fmt`/`test`/`doc`/`lsp`/`debug`/`profile` 与跨平台交叉构建 | 已完成 |
| Stage 6B–10 | 完备化、独立 SEMA 与 C99 | 闭包、判别联合、`try/catch`、`class`、`async/await`、独立 `compiler/sema` 与 C99 差分后端 | 已完成 |
| Stage 11–15 | 工程成熟体系与自举 | 六类质量验证体系、SEMA 健全性、运行时资源安全与 Stage 0/1/2 核心自举 | 已完成 |
| Stage 16–21 | TS 超集、并发原语与多平台 CI | `unknown`/`satisfies`、`#private`/`using`/`for await`、17 个标准库（`Channel`/`Select`/`TaskGroup`/`Timer`）与四平台 CI 加固 | 已完成 |
| Stage 22 | TS 7.0.2 Grammar Inventory | 351 个上游 `ast.Kind` 机器盘点，Wave A–E 清零全部 16 项 `planned` 缺口 | 已完成 |
| Stage 23–25 | 一等类、ABI v4 与字面量扩展 | NIR Schema 7、Runtime ABI v4、一等构造器、`Release Manifest`、RE2 正则字面量与 `for...of` 解构 | 已完成 |
| Stage 26 | 可靠性与跨平台认证 | 2×2 全链路确定性求值、C99 Windows Runtime 完备化、异步/异常 7 项不变量、12 类差分 Fuzz 语料库与语言冻结 | 已完成 |

## 七类自动化质量体系

| 验证类型 | 目标 |
| --- | --- |
| Grammar Inventory Audit | 核对 TS 7.0.2 全部 351 个 `ast.Kind` 与双后端 `FeatureMatrix` 零漂移 |
| Conformance Test | 语言规范、NIR Schema 7 契约与实现一致性 |
| Differential Test | `sema` vs `tsgo`、原生 vs Node.js、`gofork` vs `c99` 2×2 差分 |
| Property-based Test | 随机类型生成，验证结构子类型与缩窄健全性 |
| Fuzz Test | 持续模糊测试前端适配、SEMA、NIR 解码与 12 类复合语义差分 |
| Metamorphic Test | 等价源码变换与优化前后的语义一致性 |
| Stress & Race Test | `GOGC=1`、`-race`、ASan/UBSan 压测与资源零泄漏验证 |

## 长期 RFC 轨道

以下方向处于 `deferred` 状态，须先通过独立 RFC 与 ADR 评估后再决定是否推进：

1. **装饰器与编译期元编程**：评估无运行时反射前提下的静态 Stage 3 Decorators。
2. **扩展标量类型**：`bigint` 与通用 `symbol`。
3. **JSX / TSX**：静态 JSX 转换协议评估。
4. **多后端演进与独立 GC**：评估非 Go 后端向可选生产后端演进。
