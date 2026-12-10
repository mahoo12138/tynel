# Tynel 长期发展路线图

<!-- release-manifest:roadmap-header:start -->
> 文档版本：1.1（接入统一 Release Manifest 自动同步）  
> 当前基线：**Stage 25**（全仓加固、RE2 正则字面量与 for-of 解构循环变量（冻结 NIR Schema 7 / Runtime ABI v4），`tynel 0.1.0`，基线提交 `96a4179`，NIR Schema 7 / `tynel-nir/7` / `tynel-runtime-abi/4`）；已建立覆盖上游 TypeScript 7.0.2 全部 **351** 个 `ast.Kind` 的机器可审计六层矩阵（[grammar-inventory-ts702.md](docs/language/grammar-inventory-ts702.md) / [JSON](docs/language/grammar-inventory-ts702.json)）与统一机器可读发布清单（[release-manifest.json](docs/release-manifest.json)）  
> 关联文档：[语言宪章](LANGUAGE.md) ｜ [兼容性与运行时能力矩阵](docs/language/compatibility.md) ｜ [最新 ADR](docs/decisions/0011-stage-24-language-and-abi-stabilization.md) ｜ [Stage 20 综合验收报告](docs/validation/stage-20-language-and-runtime-integration.md)  
> 文档性质：长期技术路线与阶段验收框架，不承诺具体发布日期
<!-- release-manifest:roadmap-header:end -->

## 1. 项目愿景与长期定位

Tynel 的长期目标是成为一门**以 TypeScript 语法为长期入口、基于 Go Runtime 底座构建并扩展 Tynel Runtime 能力、拥有独立语言规范与自有语义引擎、面向原生编译并支持编译器核心自举的编程语言**。

长期演进链路为：

```text
TypeScript 7.0.2 Syntax (.ts / .d.ts)
      │
      ▼
Controlled Frontend Adapter (bridge/tsgo/_adapter → frontend.Facts)
      │
      ▼
Tynel Semantic Layer (compiler/sema) + Capability Gate (compiler/capability)
      │
      ▼
Lowering (compiler/lower) → Tynel NIR (Schema 7, Frontend/Backend Decoupled)
      │
      ├──► Go Fork Production Backend (tynel-toolchain/1, Runtime ABI v4, Go GC)
      └──► C99 Differential Backend (Runtime ABI v4, Zero Go Runtime)
      │
      ▼
Native Executable & Self-Hosting Compiler Core
```

核心设计原则（详见[语言宪章](LANGUAGE.md)）：

1. **TypeScript 语法是长期承诺**：持续沿用 TypeScript 语法表达，不另造不兼容表层语法；未实现语法在能力层给出稳定诊断并在 Grammar Inventory 中登记。
2. **机器可审计替代人工清单**：所有语法覆盖与缺口均从上游 `microsoft/typescript-go`（`typescript/v7.0.2`）的 `ast.Kind` 定义出发，逐节点对照 Parser、SEMA、Capability、Lowering、NIR 与 Backend 自动生成并由 CI 守卫。
3. **自有语义与解耦 IR**：`compiler/sema` 独立裁决类型、控制流、效果与健全性；NIR Schema 7（无损迁移 Schema 1..6）不保存任何 `typescript-go` 或 Go 内部对象。
4. **Go 是基础设施底座，不是公共语言边界**：复用 Go 编译器、链接器、GC 与调度器，但绝不向用户源码暴露 `go`/`chan`/`defer` 或 Go 标准库内部类型；公共 API 统一由 `@tynel/*` 契约定义。
5. **严守静态安全红线**：永久拒绝 `any`、`as`、`<T>x`、`x!`、`==`/`!=`、`var`、`with`、`delete`、`eval` 与动态原型篡改。

---

## 2. 当前工程基线（由 Release Manifest 与 Grammar Inventory 自动同步）

经过 Stage 0–25 建设并完成 Stage 26（语言可靠性与跨平台一致性认证，冻结 NIR Schema 7 / Runtime ABI v4），Tynel 已建立统一的机器可读发布清单（[`docs/release-manifest.json`](docs/release-manifest.json)）驱动全仓文档同步：

| 维度 | 当前实测基线 |
| --- | --- |
| 语法基线与覆盖率 | <!-- grammar-inventory:roadmap-stats:start -->`microsoft/typescript-go` `typescript/v7.0.2`（`2bd066d87f5b`），全量 **351** 个 `ast.Kind` 已按 Schema v2 机器盘点：`parse-tree` 141 项中 **72** 项 `supported`、**40** 项 `partial`（已拆分为细粒度 `GrammarForm`）、**0** 项 `planned`、**19** 项 `deferred`、**3** 项 `rejected`、**5** 项 `not-targeted`、**2** 项 `internal`；语义 Token 中 **51** 项 `supported`、**6** 项 `partial`、**0** 项 `planned`、**7** 项 `deferred`、**4** 项 `rejected`；多上下文节点共拆出 **114** 条 `GrammarForm`（63 `supported` / 51 受限）<!-- grammar-inventory:roadmap-stats:end -->（Stage 22 Wave A–E 已全部完成，`planned` 缺口清零） |
<!-- release-manifest:roadmap-baseline-table:start -->
| 编译器与阶段 | `tynel 0.1.0`（**Stage 25**：全仓加固、RE2 正则字面量与 for-of 解构循环变量（冻结 NIR Schema 7 / Runtime ABI v4），基线提交 `96a4179`） |
| 语言规范与语义引擎 | `tynel-lang/1.0`；`compiler/sema` 支持 `default (tsgo + sema)` / `sema (TYNEL_CHECKER=sema)`（结构子类型、递归/条件/映射/模板字面量类型、一等构造器类型与求值预算） |
| 中间表示与 ABI | NIR Schema 7（`tynel-nir/7`，兼容迁移 Schema `1..7`，Go + 自举 Tynel 双验证器）；Runtime ABI 最新 `tynel-runtime-abi/4`（`gofork`=`tynel-runtime-abi/4` / `c99`=`tynel-runtime-abi/4`） |
| 标准库与运行时 | `tynel-stdlib/1`（**17 个 `@tynel/*` 模块**，摘要 `e7d8ddda93bd`；`tynel-native-abi/1` **333 项**原生绑定），覆盖并发原语、网络/文件/正则/JSON/加密/测试 |
| 工具链、双后端与平台 | `tynel-toolchain/1`（上游 `go1.27.3`，补丁集 `462004ead5de`，运行时 `4475daf19669`）；`c99`（differential，`tynel-runtime-abi/4`，Types 13/13（+1 编译期擦除）、Stmts 28/28、Exprs 32/32）；`gofork`（production，`tynel-runtime-abi/4`，Types 13/13（+1 编译期擦除）、Stmts 28/28、Exprs 32/32）；CI 实机矩阵：`darwin/arm64`、`linux/amd64`、`linux/arm64`、`windows/amd64` |
| 开发者工具链与验证 | `version`/`init`/`pkg`/`fmt`/`check`/`test`/`doc`/`lsp`/`build`/`run`/`debug`/`profile`/`dump`/`build-ir`/`toolchain` 全命令可用；`131` 份验收报告、`11` 份 ADR（最新 `docs/decisions/0011-stage-24-language-and-abi-stabilization.md`）与统一 Release Manifest 防漂移门禁 |
<!-- release-manifest:roadmap-baseline-table:end -->

---

## 3. 已完成阶段里程碑台账（Stage 0–21）

| 阶段 | 名称 | 核心交付 | 状态与证据 |
| --- | --- | --- | --- |
| MVP / Stage 0–1 | 语言宪章与前后端解耦 | 首版编译器 MVP、Language Charter、前端 Facts 隔离与 NIR 边界 | 已完成（[SPEC.md](SPEC.md)、[ADR 0002](docs/decisions/0002-language-and-compatibility-policy.md)） |
| Stage 2–3 | 基础值模型与核心语法 | `string`（UTF-16）、静态对象、数组、元组、可空联合、函数值、泛型、控制流与可选链 | 已完成（[ADR 0003](docs/decisions/0003-stage-2-value-model.md)、[Stage 2](docs/plans/stage-2.md)、[Stage 3](docs/plans/stage-3.md)） |
| Stage 4–6 | 标准库、Go Fork 与工具链 | `@tynel/*` 首批标准库、overlay Go Fork（零 `src/runtime` 补丁）、`pkg`/`fmt`/`test`/`doc`/`lsp`/`debug`/`profile` | 已完成（[ADR 0004](docs/decisions/0004-go-toolchain-fork-boundary.md)、[ADR 0005](docs/decisions/0005-developer-tooling-and-package-boundary.md)、[Stage 6](docs/validation/stage-6-tooling.md)） |
| Stage 6B | 自举前置语言完备化 | NIR Schema 4、字段/索引写、位运算、模块全局、递归/泛型接口、判别联合、`switch`、闭包与 `Map`/`Set`/`json` | 已完成（[ADR 0006](docs/decisions/0006-bootstrap-readiness-language-and-stdlib.md)、[Stage 6B](docs/validation/stage-6b-bootstrap-readiness.md)） |
| Stage 7–10 | 异常、类、异步、SEMA 与多后端 | `try`/`catch`/`finally`/`throw`、`class` 继承与 `instanceof`、`async`/`await`、`@tynel/net`/`regex`/`encoding`、独立 SEMA 与 C99 差分后端 | 已完成（[ADR 0007](docs/decisions/0007-defer-bootstrap-and-language-completeness-roadmap.md)、[Stage 7](docs/validation/stage-7-errors-and-syntax.md)–[Stage 10](docs/validation/stage-10-multiplatform-and-backend-decoupling.md)） |
| Stage 11–15 | 工程成熟体系与编译器核心自举 | 六类编译器质量体系（Property/Fuzz/Metamorphic/Stress/Differential/Conformance）、SEMA 健全性、运行时资源安全、生产工具链与 Stage 0/1/2 自举 | 已完成（[ADR 0008](docs/decisions/0008-engineering-maturity-stages-and-quality-system.md)、[Stage 11](docs/validation/stage-11-semantic-independence.md)–[Stage 15](docs/validation/stage-15-production-release-and-bootstrap.md)） |
| Stage 16–20 | TypeScript 超集与 Go Runtime 能力演进 | `unknown`/`satisfies`、类型求值预算与泛型上下文推导、`#private`/`.d.ts`/`namespace`/`for await...of`/`using`/`for...in`、`@tynel/sync`（`Channel`/`Select`/6 类同步原语/原子操作）、`TaskGroup`/`Timer`/`Ticker` 与双后端集成验收 | 已完成（[Stage 16](docs/validation/stage-16-language-baseline.md)、[Stage 20](docs/validation/stage-20-language-and-runtime-integration.md)） |
| Stage 21 | 稳定化与多平台 CI 加固 | 同步句柄销毁与资源回收加固（S21-B）、型变感知 `infer` 与 7 维度条件类型差分（S21-C）、Linux ELF 与 Windows 全量测试/C99/LSP/自举 CI 适配（`16d31c4`） | 已完成（2026-12-07） |

---

## 4. 阶段主线：Stage 22 — TypeScript 7.0.2 Grammar Inventory 与系统性缺口收敛（已完成）

Stage 21 收口后，本阶段**以上游 TypeScript 7.0.2 机器可审计覆盖矩阵（[grammar-inventory-ts702.json](docs/language/grammar-inventory-ts702.json)）为驱动**，已完成全部 **16 项 `planned` 缺口**（15 项支持落地 + 1 项 `ClassExpression` RFC 0009 延期）与 **1 项静默忽略隐患（`ImportAttributes`）**的系统性收敛，全程保持 NIR Schema 6（`tynel-nir/6`）零扩展与零 `runtime` 改动，当前 `planned` 缺口为 **0**。

### Wave A（`S22.0`，已完成）：Grammar Inventory 机器审计基础设施与静默忽略清零

- 已建立 `tools/grammar-inventory` 工具与 `TestGrammarInventoryCompleteness` / `TestGrammarInventoryNoDrift` 自动化测试，覆盖全部 351 个上游 `ast.Kind` 并实时交叉验证 `gofork` / `c99` 双后端 `FeatureMatrix`；
- 已将 `go run ./tools/grammar-inventory --check` 与 `./tools/grammar-inventory/...` 接入 `./tools/test` 和 `.github/workflows/tier1-matrix.yml` CI 必过门禁；
- 已为 `ImportAttributes` / `ImportAttribute`（ES2025 `with { ... }` / `assert { ... }`）补齐适配层透传与能力层显式拒绝（`cap.unsupported-syntax`），消除静默忽略风险。

### Wave B（`S22.1`，已完成）：高频轻度语法与模块缺口收敛（3 项，零 NIR 扩展）

| 切片 | 目标 AST 节点 | 状态与核心交付 |
| --- | --- | --- |
| `S22.1a` | `ShorthandPropertyAssignment`（`{ x, y }`） | **已完成**：适配层绑定值符号，能力层与 Lowering（含对象展开与判别联合）全链路支持，双后端 + `TYNEL_CHECKER=sema` 验证通过 |
| `S22.1b` | `EmptyStatement`（`;`） | **已完成**：顶层、块内及循环体中的空语句在能力层放行、Lowering 阶段安全擦除，双后端 + `TYNEL_CHECKER=sema` 验证通过 |
| `S22.1c` | `NamespaceExport`（`export * as ns from "./m.ts"`） | **已完成**：适配层、`compiler/modules`、`compiler/merge` 与能力层支持用户模块及 `@tynel/*` 聚合命名空间再导出与 `import * as barrel` 链式访问 |

### Wave C（`S22.2`，已完成）：运算符与逻辑/幂复合赋值收敛（5 项，零 NIR 扩展）

| 切片 | 目标 Token | 状态与核心交付 |
| --- | --- | --- |
| `S22.2a` | `BarBarEqualsToken`（`\|\|=`）、`AmpersandAmpersandEqualsToken`（`&&=`）、`QuestionQuestionEqualsToken`（`??=`） | **已完成**：SEMA、Capability 与 Lowering 按 ECMA-262 短路语义降级为现有 `OpIf`/`OpIs`/`OpShort`/`OpSet*`（零 NIR 扩展），覆盖局部/闭包/字段/数组/静态字段/访问器，双后端 + `TYNEL_CHECKER=sema` 通过 |
| `S22.2b` | `AsteriskAsteriskToken`（`**`）、`AsteriskAsteriskEqualsToken`（`**=`） | **已完成**：复用内置 ECMA-262 原语 `tynel.math.pow`（`nir.OpNative`，零 NIR Schema 6 扩展、零 runtime 修改），覆盖右结合性、`NaN`/`±0`/`±Inf` 边界及 `**=` 全左值形态，GoFork + `TYNEL_CHECKER=sema` 通过，C99 构建前按 `OpNative` 显式拒绝 |

### Wave D（`S22.3`，已完成）：独立 SEMA 类型节点完备化（4 项，纯类型层零 NIR 扩展）

- `NamedTupleMember`（`[x: number, y: string]`）：**已完成**，`typeFromNode` 显式解包具名/可选/定长展开标签；
- `OptionalType`（`[number, string?]`）：**已完成**，在适配层、SEMA、能力层与 Lowering 中建模为尾部可选 `T | undefined` 并自动补齐省略尾部槽位（零 NIR 扩展）；
- `TypeQuery`（`typeof x` 类型查询）：**已完成**，`typeFromNode` 显式解析值/函数/跨模块导出常量及 `keyof`/`ReturnType` 组合类型；
- `ThisType`（多态 `this` 类型）：**已完成**，支持类/接口多态 `this` 返回注解、继承链与链式方法调用（双后端 + `TYNEL_CHECKER=sema` 通过）。

### Wave E（`S22.4`，已完成）：类与表达式缺口收敛及一等类值 RFC（4 项，零 NIR 扩展）

- `VoidExpression`（`void expr`）：**已完成**，求值副作用表达式并丢弃结果，产生 `undefined`（支持联合、typeof 与 `void` 函数 `return void expr`，零 NIR 扩展）；
- `ClassStaticBlockDeclaration`（`static { ... }`）：**已完成**，按源码声明顺序并入类静态初始化链，支持 `#private` 静态成员与局部控制流（零 NIR 扩展）；
- `TaggedTemplateExpression`（`` tag`...${x}...` ``）：**已完成**，按静态 `TemplateStringsArray` 字符串数组与插值实参降低为函数/方法/泛型标签调用（零 NIR 扩展）；
- `ClassExpression`（`const C = class {}`）：**已完成 RFC 评估**，详见 [0009-first-class-classes-rfc.md](docs/decisions/0009-first-class-classes-rfc.md)，转入 `deferred`（保持 `cap.unsupported-syntax` 拒绝，待 Stage 23+ / NIR Schema 7 统筹）。

### Stage 22 完成标准

1. `docs/language/grammar-inventory-ts702.json` 中 `planned` 缺口按 Wave B–E 逐项清零或转为带 ADR 的明确结论；
2. 每项新支持节点均通过默认模式 + `TYNEL_CHECKER=sema` + Node.js / 双后端差分 + `fmt`/`doc`/`lsp` 回归；
3. `go run ./tools/grammar-inventory --check` 与全平台 CI（`darwin/arm64`、`linux/amd64`、`windows/amd64`）全绿。

---

## 5. Stage 23–25 进展与长期 RFC 轨道

### 5.1 Stage 23（已完成）：一等类值、NIR Schema 7、Runtime ABI v3 与生产增强

- **ADR 0010 锁定与核心落地**：已完成 [ADR 0010](docs/decisions/0010-nir-schema-7-and-runtime-abi-v3.md)、NIR Schema 7（`tynel-nir/7`，`TypeKindConstructor`、`OpClass`/`OpConstruct`/`OpInstanceOf`）、Runtime ABI v3（`TynelClassMeta`/`TynelConstructor`）、SEMA 一等构造器类型检查、Bridge/Capability/Lowering 与 GoFork/C99 双后端代码生成；
- **生产增强 P0（语言规范与实现一致性）**：建立统一机器可读 [`docs/release-manifest.json`](docs/release-manifest.json) 与 `tools/release-manifest` 文档同步器，接入 CI 防漂移门禁，彻底消除跨文档版本基线错位。

### 5.2 Stage 24（已完成）：核心语言语义冻结与 ABI 稳定化

- **一等类与组合语义冻结（24.1–24.2）**：冻结一等类值与构造器模型（`new.target`、`ClassExpression`、`extends` 链与动态唯一类 ID），明确泛型、类、闭包与 `async`/`await` 组合语义；
- **并发内存模型与 ABI 稳定（24.3–24.4）**：正式化 happens-before 并发内存模型，冻结 NIR Schema 7（`tynel-nir/7`）与 Runtime ABI v4（`tynel-runtime-abi/4`，GoFork 与 C99 双后端对齐）；
- **版本政策与标准库契约（24.5–24.6）**：确立 [`docs/language/versioning-policy.md`](docs/language/versioning-policy.md) 与 17 个 `@tynel/*` 模块的公共 API 契约（`tynel-lang/1.0`，见 [ADR 0011](docs/decisions/0011-stage-24-language-and-abi-stabilization.md)）。

### 5.3 Stage 25（已完成）：全仓加固与兼容字面量扩展

- **25.1（已完成）**：清零全仓历史测试与工具链 golden snapshot 漂移，对齐 C99 全能力矩阵；
- **25.2（已完成）**：在冻结的 `tynel-nir/7` 与 `tynel-runtime-abi/4` 上零 ABI 改动实现 `RegularExpressionLiteral`（`/pattern/flags`，RE2 线性时间语法 + 无状态 `i`/`m`/`s` 标志），完整桥接 `@tynel/regex` 并通过 GoFork/C99 双后端与 `default`/`sema` 双检查器一致性验收；
- **25.3（已完成）**：在零 NIR/ABI 改动下落地 `for-of.destructured-target`（同步 `for (const/let [k, v] / { a, b } of ...)` 与异步 `for await...of` 解构循环变量，覆盖嵌套、默认值、rest、闭包捕获、`Generator`、`AsyncGenerator` 及自定义 `[Symbol.iterator]`/`[Symbol.asyncIterator]`），GoFork/C99 双后端与 `default`/`sema` 全通过；
- **25.4（已完成）**：完成全仓终验门禁（`grammar-inventory --check`、`release-manifest --check`、`bin/tynel` 重建及全量单测与一致性套件零回归）。

### 5.4 Stage 26（已完成）：语言可靠性与跨平台一致性认证

在不引入新表层语法、不升级 NIR Schema 7 与 Runtime ABI v4 的前提下，围绕 2×2（`default`/`sema` × `gofork`/`c99`）全链路语义一致性与四平台可靠性完成六项认证工作包（详见 [Stage 26 验收报告](docs/validation/stage-26-reliability-certification.md)）：

- **26.0 发布基线与 CI 门禁修复**：解除历史 Schema 6 断言阻塞，将冻结审计升级为历史 ABI 兼容 + 当前 Schema 7 / ABI v4 + Release Manifest 一致性校验，并将 `.github/workflows/tier1-matrix.yml` 拆分为 12 个独立测试阶段；
- **26.1 确定性求值语义**：在 NIR Lowering 与 C99 代码生成阶段统一强制从左到右副作用求值顺序，消除宿主 C 编译器未规定求值顺序差异；
- **26.2 C99 Windows Runtime 完备化**：补齐 Win32 线程/同步、Winsock2 网络、UTF-16 `@tynel/fs` 与 `@tynel/process` 及 UTF-8 控制台/参数边界，清零 Windows stub 并保证测试夹具跨平台可移植；
- **26.3 异步、异常与资源生命周期一致性**：建立 7 项核心运行时不变量的 2×2 差分测试，并修复 C99 任务计数与 Promise settle 之间的竞态窗口；
- **26.4 差分 Fuzz 与类型健全性升级**：扩展随机差分程序生成器至 12 类复合语义，建立 `tests/diffuzz/corpus/` 回归语料库与 SEMA 代数子类型属性测试；
- **26.5 语言冻结与生产验收**：完成路线图与发布清单同步、验收报告归档及全仓终验门禁。

### 5.5 长期 RFC 轨道

以下方向由 Grammar Inventory 标记为 `deferred` 或属于跨代架构演进，均须先通过独立 RFC 与 ADR 评估，再决定是否启动：

1. **装饰器与编译期元编程（RFC）**：评估 Stage 3 Decorators 如何在不引入运行时反射与动态原型的前提下提供静态编译期契约。
2. **扩展标量类型（RFC）**：`bigint`（`BigIntLiteral`/`BigIntKeyword`）与通用 `symbol`。
3. **JSX / TSX（RFC）**：视跨端/UI 应用定位决定是否引入静态 JSX 转换协议。
4. **多后端长期演进与独立 GC（RFC）**：评估跨平台 Tier-1 扩展以及非 Go 后端（如 C99/LLVM/Cranelift）向可选生产后端演进。

---

## 6. 质量体系与版本治理

### 6.1 独立版本维度

分别维护 Language Version（`tynel-lang/1.0`）、Compiler Version（`0.1.0`）、NIR Schema Version（`tynel-nir/7`）、Runtime ABI Version（最新 `tynel-runtime-abi/4`）、Native ABI Version（`tynel-native-abi/1`）、Standard Library Version（`tynel-stdlib/1`）与 Toolchain Version（`tynel-toolchain/1`），全部由 [`docs/release-manifest.json`](docs/release-manifest.json) 统一聚合与校验。

### 6.2 七类自动化验证体系

在 Stage 11–21 建立的六类编译器质量验证体系基础上，自 Stage 22 起增加 **Grammar Inventory 审计门禁** 作为第七类常驻防回归基础设施：

| 验证类型 | 核心目标 |
| --- | --- |
| Grammar Inventory Audit | 机器核对上游 TS 7.0.2 全部 351 个 `ast.Kind` 与六层流水线、双后端 `FeatureMatrix` 零漂移 |
| Conformance Test | 语言规范、NIR 契约与实现一致性验证 |
| Differential Test | `compiler/sema` vs `tsgo` Checker、原生运行 vs Node.js、Go Fork vs C99 双后端差分 |
| Property-based Test | 随机生成结构对象/联合/交叉/函数/递归类型，验证子类型与缩窄健全性 |
| Fuzz Test | 持续探测前端适配层、SEMA、NIR 解码/校验与运行时边界崩溃 |
| Metamorphic Test | 验证等价源码变换与优化前后的语义一致性 |
| Stress & Race Test | `GOGC=1`、`-race`、ASan/UBSan 长期压测与资源/协程零泄漏验证 |

---

## 7. 明确不推进的事项

1. **不追求 Node.js / npm 生态直接兼容**：不实现 CommonJS `require`、`node_modules` 动态解析或 Node 宿主全局 API。
2. **不放开不安全类型逃逸与动态 JS 语义**：永久拒绝 `any`、`as`、`<T>x`、`x!`、`==`/`!=`、`var`、`with`、`delete`、`eval`、`Proxy` 与动态原型链修改。
3. **不向用户语言面暴露 Go 语法或 Go 内部类型**：不引入 `go`/`chan`/`defer` 语法，不把 Go 包直接包装为 Tynel API。
4. **不过早重写 Go 生产后端或自研 GC**：在语言缺口与契约彻底稳定前，继续以 Go Fork 承担生产后端、C99 承担解耦与差分验证角色。
5. **不再依赖人工维护功能清单**：任何语言能力变更必须同步反映在 `tools/grammar-inventory` 与机器生成的覆盖矩阵中。
