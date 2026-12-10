# Tynel 语言宪章

<!-- release-manifest:language-header:start -->
> 文档版本：1.2（接入统一 Release Manifest 自动同步）  
> 状态：Stage 25（全仓加固、RE2 正则字面量与 for-of 解构循环变量（冻结 NIR Schema 7 / Runtime ABI v4）），以 [Release Manifest](docs/release-manifest.json) 与 [Grammar Inventory](docs/language/grammar-inventory-ts702.json) 为机器可读唯一真源  
> 适用基线：`tynel 0.1.0`（NIR Schema 7 / `tynel-nir/7` / `tynel-runtime-abi/4` / `tynel-lang/1.0`，基线提交 `96a4179`）  
> 长期路线：[ROADMAP.md](ROADMAP.md)
<!-- release-manifest:language-header:end -->

## 1. 目的

本文规定 Tynel 作为一门语言长期要做什么、不做什么，以及语法、类型、运行时和后端/平台兼容性如何分层判定与机器审计。它回答方向与治理问题，不替代逐项语言行为规范；具体能力与语义以[TypeScript 7.0.2 机器可审计覆盖矩阵](docs/language/grammar-inventory-ts702.md)（真源 [JSON](docs/language/grammar-inventory-ts702.json)）、[兼容性与运行时能力矩阵](docs/language/compatibility.md)、[语义索引](docs/language/semantics/README.md)、[v1 版本冻结规范](docs/reference/release-v1-freeze.md)及自动化测试为准。

## 2. 语言定位

Tynel 的长期定位是：**以 TypeScript 语法为长期入口（TypeScript Syntax Superset），基于 Go Runtime 构建并扩展 Tynel Runtime 能力，拥有独立语言规范与自有语义引擎，面向原生编译并支持编译器核心自举。**

长期链路为：

```text
TypeScript 语法
      │
      ▼
Tynel 独立语义层（SEMA）与能力层（Capability）
      │
      ▼
Tynel NIR（Schema 7，与前端/后端解耦）
      │
      ▼
Tynel 维护的工具链（Go Fork 生产后端 / C99 差分后端）
      │
      ▼
原生可执行文件 → 编译器核心自举
```

Tynel 不是 TypeScript 子集的临时转译器，也不是 Go 编译器的语法适配层。Go 提供成熟的编译、链接、GC、并发调度与跨平台基础设施；这些能力可以被长期复用，但不能反过来决定 Tynel 的公共语言设计。

## 3. 长期承诺

### 3.1 TypeScript 语法是长期入口

Tynel 持续以 TypeScript 语法作为开发者编写程序的主要方式。新增语言能力时优先沿用 TypeScript 已有语法表达，不为了后端实现方便另造不兼容的表层语法。

对尚未实现的语法或语言特性，编译器必须在能力层或语义层给出稳定诊断，并在机器可审计的 Grammar Inventory 中显式登记状态；不得静默改变源码含义，也不得把当前未支持误写成永久不支持。

### 3.2 兼容性必须按层分开管理

「兼容 TypeScript」不是单一承诺。Tynel 分别管理四个独立维度，并通过六层流水线（Parser、SEMA、Capability、Lowering、NIR、Backend）逐节点审计：

| 兼容层次 | 含义 | 长期目标 |
| --- | --- | --- |
| 语法兼容 | 识别锁定 TypeScript 版本（当前 `7.0.2`）的词法、AST 语法树与类型语法 | 以机器可审计的 Grammar Inventory 盘点全部 351 个上游 `ast.Kind`，系统性收敛缺口 |
| 类型系统兼容 | 在 `compiler/sema` 中对结构类型、泛型、联合/交叉、条件/映射/模板字面量类型与控制流缩窄给出健全检查 | 以 Tynel 语言规范与健全性测试为准，不复刻 TypeScript Checker 全部内部启发式规则 |
| 运行时语义兼容 | 数值（binary64）、UTF-16 字符串、对象引用、异常、异步与并发内存模型行为 | 逐项定义明确的 Tynel 运行时契约，明确与 JavaScript 一致和有意不同的行为 |
| 后端与平台兼容 | NIR Schema 7（兼容迁移 Schema 1..6）在 Go Fork 生产后端、C99 差分后端及多目标平台上的支持边界 | 由后端 `FeatureMatrix`、统一 Release Manifest 与多平台 CI 门禁实时校验 |

### 3.3 Tynel 拥有自己的语言语义

上游 `microsoft/typescript-go` 仅作为受控的语法解析器与前端事实提供方，不能成为 Tynel 语义的最终裁判。Tynel 通过自有 `compiler/sema`（支持 `TYNEL_CHECKER=sema` 独立模式）明确规定：

- 结构子类型、型变、泛型推导、类型计算预算与终止性边界；
- 表达式求值顺序、短路行为、控制流缩窄、必然赋值与效果分析；
- `number`、`string`、`boolean`、数组、元组、静态对象、类、枚举与判别联合的表示和行为；
- 闭包捕获、模块初始化顺序、`Error` 栈展开、`using`/`await using` 释放与并发 happens-before 规则；
- 堆分配、对象身份、Go GC 指针可见性及跨后端 Runtime ABI 边界。

上游对象严格限制在 `bridge/tsgo/_adapter` 会话内；NIR 及后续阶段只消费 Tynel 自有纯数据，不保存 Go `ir.Node`、Go 类型对象或 `typescript-go` 句柄。

### 3.4 Go 是基础设施来源，不是语言边界

Tynel 维护受控的 Go Toolchain Fork（`tynel-toolchain/1`，overlay 模式，零 `src/runtime` / `cmd/link` / `cmd/asm` 补丁），但绝不把 Go 公共语言 API 或语法（`go`、`chan`、`defer`、`io.Reader`、`context.Context`）暴露为 Tynel 语言 API。底层能力统一通过 `@tynel/*` 公共 `.d.ts` 契约封装，并受 `compiler/stdlib/governance_audit_test.go` 守卫。

### 3.5 标准库由 Tynel 定义

标准库公共 API 由 Tynel 的 TypeScript 声明与语义定义，实现由可移植 Tynel 代码与受控 Native ABI（`tynel-native-abi/1`）分层承载。用户程序只依赖 `@tynel/*` 模块契约，不感知底层实现语言。

### 3.6 自举分层推进

自举分为编译器核心自举和完整工具链自举两个层次。是否自举成功以 Stage 0 / Stage 1 / Stage 2 连续编译、测试一致性与干净环境重建为判据，不以底层汇编器或链接器是否重写为前提。

## 4. 文档体系与效力

| 文档 | 职责 | 性质 |
| --- | --- | --- |
| [release-manifest.json](docs/release-manifest.json) | 编译器、语言规范、前端、NIR、Runtime ABI、标准库、工具链、后端 FeatureMatrix 与验证记录的统一清单 | **版本与工程基线唯一真源**（由 `tools/release-manifest` 自动生成并驱动受管文档同步） |
| [grammar-inventory-ts702.json](docs/language/grammar-inventory-ts702.json) 与 [Markdown 视图](docs/language/grammar-inventory-ts702.md) | 上游 TS 7.0.2 全部 351 个 `ast.Kind` 的六层机器可审计覆盖矩阵 | **语法覆盖唯一真源**（由 `tools/grammar-inventory` 自动生成与防漂移测试守护） |
| [兼容性与运行时能力矩阵](docs/language/compatibility.md) | 语法汇总、类型系统、Go/Tynel Runtime 能力、后端与并发内存模型总览 | 状态索引（语法部分引用 Grammar Inventory） |
| [ROADMAP.md](ROADMAP.md) | 历史里程碑、当前基线与下一阶段系统性推进框架 | 规划，不承诺日期 |
| `LANGUAGE.md` | 语言定位、兼容政策、审计门禁与决策流程 | 宪章与政策 |
| [语义索引](docs/language/semantics/README.md) | 各领域语言语义规范入口 | 规范入口 |
| [决策记录](docs/decisions/) | 影响语言、IR、ABI 或兼容性的 ADR | 决策依据 |
| [参考文档](docs/reference/) | 版本冻结规范、操作支持表、ABI 与错误码 | 描述性参考 |
| [验证记录](docs/validation/) | 实际执行的命令、结果与时间戳 | 证据 |

发生冲突时，按以下优先级裁决：

1. 当前可执行行为以源码、自动化测试、后端 `FeatureMatrix` 与 `tools/grammar-inventory --check` 实测结果为准；
2. 长期方向与红线以本文和路线图为准；
3. 实现细节、后端内部布局和上游未定义行为不自动成为语言语义；
4. 未经记录的语义视为未定义，必须先通过 RFC 或 ADR 明确，再修改实现。

## 5. 兼容性政策与机器审计门禁

### 5.1 版本基线（实测）

<!-- release-manifest:language-baseline-table:start -->
| 项目 | 当前基线（由 `docs/release-manifest.json` 生成） |
| --- | --- |
| 编译器版本 | `tynel 0.1.0`（Stage 25，基线提交 `96a4179`） |
| 语言规范版本 | `tynel-lang/1.0`（独立语义检查器 `compiler/sema`，支持 `default (tsgo + sema)` / `sema (TYNEL_CHECKER=sema)`） |
| TypeScript 语法前端 | `microsoft/typescript-go` `typescript/v7.0.2`（提交 `2bd066d87f5b`，Apache-2.0，351 个 `ast.Kind`） |
| 中间表示（NIR） | NIR Schema 7（`tynel-nir/7`，冻结；无损迁移 Schema `1..7`；compiler/nir (Go) + internal/backend/nircheck (Self-hosted Tynel)） |
| Runtime & Native ABI | Runtime ABI 最新 `tynel-runtime-abi/4`（支持 `tynel-runtime-abi/1` / `tynel-runtime-abi/2` / `tynel-runtime-abi/3` / `tynel-runtime-abi/4`）；Native ABI `tynel-native-abi/1`（**333 项**原生绑定，摘要 `89aa7a199ee3`） |
| Go 工具链 | `tynel-toolchain/1`（上游 `go1.27.3`，提交 `2aae1000ea1d`，补丁集 `462004ead5de`，运行时 `4475daf19669`） |
| 标准库 | `tynel-stdlib/1`（**17 个 `@tynel/*` 模块**，摘要 `e7d8ddda93bd`） |
| 后端与 FeatureMatrix | `c99`（differential，`tynel-runtime-abi/4`，Types 13/13（+1 编译期擦除）、Stmts 28/28、Exprs 32/32）；`gofork`（production，`tynel-runtime-abi/4`，Types 13/13（+1 编译期擦除）、Stmts 28/28、Exprs 32/32） |
| CI 验证目标矩阵 | `darwin/arm64`、`linux/amd64`、`linux/arm64`、`windows/amd64`（共 `131` 份验收报告，最新 ADR `docs/decisions/0011-stage-24-language-and-abi-stabilization.md`） |
<!-- release-manifest:language-baseline-table:end -->

`typescript/v7.0.2` 是语法与 AST 盘点的参考基线，不等于承诺 TypeScript 7.0 全部类型启发式规则或完整 JavaScript 运行时行为。升级上游版本时，必须先运行 `go run ./tools/grammar-inventory --check` 捕获全部新增/变更 `ast.Kind`，逐项完成六层登记与回归测试后再合入。

### 5.2 状态词汇

全仓文档与 Grammar Inventory 统一使用以下状态词汇，禁止使用含糊的「部分支持」掩盖阻塞层：

| 状态 | 含义 |
| --- | --- |
| `supported` | Parser、SEMA、Capability、Lowering、NIR 与 Go Fork 后端完整打通并通过正/负/边界/组合测试，无未拆分上下文限制 |
| `partial` | 多上下文 AST Kind：已在 Grammar Inventory v2 中拆分为独立 `GrammarForm`，同时包含 `supported` 形式与显式 `rejected`/`deferred`/`not-targeted` 形式（严禁不拆分而含糊标注） |
| `planned` | 已确认的真实语言/语法缺口，纳入路线图待系统性收敛，当前有明确阻塞层记录 |
| `rejected` | 属于明确的语言安全或静态性红线，当前与长期均稳定拒绝并给出固定错误码（如 `any`、`as`、`<T>x`、`x!`、`==`、`!=`、`var`） |
| `deferred` | 技术方向或运行时模型待独立 RFC 评估（如 JSX、Decorators、`bigint`、正则字面量、构造器类型、动态索引签名） |
| `not-targeted` | 明确永久不纳入语言目标的历史或动态特性（如 `with`、`delete`、`eval`、CommonJS `import = require`、UMD `export as namespace`） |
| `erased` | 纯编译期或注释层节点（如 JSDoc、纯类型语法），不产生运行时指令 |
| `lexical` / `internal` | 纯词法分隔符/Trivia/上下文关键字或上游内部合成节点，不构成独立语言语义节点 |

### 5.3 什么才算支持

仅 Parser 能解析，绝不算特性完成。任一语言特性从 `planned` / `deferred` 晋升为 `supported`，必须同时满足以下全部门禁：

1. 六层完整打通：Parser/Adapter、SEMA（含 `TYNEL_CHECKER=sema` 独立模式）、Capability、Lowering、NIR/Verify、Go Fork 与 C99（差分等价或构建前显式拒绝）；
2. 测试覆盖：正向、负向、边界与跨特性组合测试，以及必要的 Node.js / 双后端差分测试；
3. 工具链适配：受影响的 `fmt`、`doc`、`lsp`、`test`、`debug`、`profile` 无崩溃回归；
4. 审计同步：更新 `tools/grammar-inventory/spec.go` 并重新生成覆盖矩阵，通过 `go test ./tools/grammar-inventory/...` 与兼容性矩阵同步检查。

### 5.4 不静默改变语义

修复实现、升级前端或调整后端时，不得让同一段源码在不同版本下产生未记录的可观察行为变化。任何改变可观察语义、NIR Schema 或 Runtime ABI 的改动，必须先通过 ADR 或 RFC 记录，并同步更新 Grammar Inventory、语义索引与差分测试。已完成的历史阶段标签保持不可移动。

## 6. 版本模型

以下版本分别维护，不用单一版本号混用所有兼容承诺：

| 版本 | 职责 |
| --- | --- |
| Language Version | 语言语法、类型规则与运行时语义版本 |
| Compiler Version | 编译器实现与 CLI 版本 |
| NIR Schema Version | 中间表示协议版本（当前为 `tynel-nir/7`，无损迁移 Schema `1..6`） |
| Runtime ABI Version | 用户程序与 Runtime 契约版本（最新 `tynel-runtime-abi/4`，Go Fork 与 C99 统一冻结并兼容 `v1..v4`） |
| Standard Library Version | `@tynel/*` 公共 API 版本（当前 `tynel-stdlib/1`） |
| Toolchain Version | Go Fork、补丁清单与工具路由组合版本（当前 `tynel-toolchain/1`） |

## 7. 决策流程

### 7.1 需要 ADR 的情形

以下改动须先记录 ADR 再实施：

- 改变语言语义、类型系统健全性规则或永久拒绝红线；
- 升级或解冻 NIR Schema、改变 Runtime ABI 或内存模型；
- 升级 TypeScript（`typescript-go`）或 Go 工具链版本基线；
- 改变 `deferred` / `not-targeted` 特性的长期归属；
- 新增 `@tynel/*` 标准库公共模块或破坏性变更 Native ABI；
- 引入影响多子系统的工具链补丁。

### 7.2 需要 RFC 的情形

跨阶段、跨子系统、持续影响用户代码的设计使用 RFC 讨论，例如一等类值与构造器类型、装饰器语义、JSX/TSX、`bigint`/正则字面量、独立 GC 或新后端。RFC 达成结论后由 ADR 固化。

### 7.3 最低记录与验收要求

沿用 [ADR 0001](docs/decisions/0001-target-darwin-arm64.md) 结构（背景、选项、决定、影响、代价与风险、复评条件）。落地后同步更新 `tools/grammar-inventory`、`docs/language/compatibility.md`、语义文档与 `docs/validation/` 实测证据。

## 8. 当前工程基线（由 Release Manifest 与 Grammar Inventory 联合守护）

当前工程基线以 [`docs/release-manifest.json`](docs/release-manifest.json) 与 [`docs/language/grammar-inventory-ts702.json`](docs/language/grammar-inventory-ts702.json) 为机器可读真源，已进入 **Stage 25**（全仓加固、RE2 正则字面量与 `for...of` 解构循环变量，冻结 NIR Schema 7 与 Runtime ABI v4），并覆盖上游 TypeScript 7.0.2 全部 **351 个 `ast.Kind`**：

- <!-- grammar-inventory:language-stats:start -->**语法树 AST 覆盖（141 项 `parse-tree` 节点，Schema v2）**：`72` 项 `supported`、`40` 项 `partial`（多上下文节点已拆分为独立 `GrammarForm`）、`0` 项 `planned` 缺口、`19` 项 `deferred`、`3` 项永久 `rejected`（类型逃逸红线）、`5` 项 `not-targeted`、`2` 项上游内部占位；具独立语义 Token 中 `51` 项 `supported`、`6` 项 `partial`、`0` 项 `planned`、`7` 项 `deferred`、`4` 项 `rejected`；共拆出 `114` 条 `GrammarForm`（`63` `supported` / `51` 受限）<!-- grammar-inventory:language-stats:end -->；
- **独立语义与类型系统**：`compiler/sema` 支持结构子类型、递归类型、判别联合、交叉类型、`keyof`、索引访问、条件类型/`infer`（含 S21-C 型变感知交集合并）、映射类型、模板字面量类型、可变参数元组、`unknown`、`satisfies`、泛型上下文推导、一等构造器类型、类型求值缓存与步数预算；
- **运行时与标准库**：17 个 `@tynel/*` 模块、333 项 Native ABI 绑定，覆盖任务/通道/多路选择/同步原语/顺序一致原子操作/定时器/网络/文件/正则（含 Stage 25.2 正则字面量桥接）/JSON/加密/测试，含句柄销毁与资源回收加固；
- **双后端与多平台**：Go Fork 生产后端与 C99 差分后端统一冻结在 `tynel-runtime-abi/4` 与 `tynel-nir/7`，配套 `init`/`pkg`/`fmt`/`check`/`test`/`doc`/`lsp`/`build`/`run`/`debug`/`profile`/`toolchain` 完整工具链、四平台实机 CI 矩阵与编译器核心自举闭环。

## 9. 明确不承诺的事项

- 不承诺无边界兼容全部 TypeScript 类型启发式规则或完整 JavaScript 动态运行时（`eval`、`with`、`Proxy`、动态原型链、`delete`）；
- 不承诺 `any`、`as`、`<T>x`、`x!` 等不安全类型逃逸口或宽松相等 `==`/`!=`；
- 不承诺 Node.js 宿主 API、CommonJS `require` 或 npm 生态包直接运行；
- 不承诺向用户源码直接暴露 Go 语法（`go`/`chan`/`defer`）或任意 Go 包 API；
- 不承诺引入 Rust 式借用检查、通用 C 原始指针或新宏系统。

## 10. 复评条件

出现以下任一情况时重新评估本文：

- 升级上游 `typescript-go`（超过 `typescript/v7.0.2`）或 Go 工具链基线（超过 `go1.27.3`）；
- 冻结或升级 NIR Schema 7（至 Schema 8）或重构 Runtime ABI；
- 某项 `deferred` 特性（如装饰器、JSX、一等类构造器、`bigint`）启动正式 RFC；
- 新增非 Go 生产后端或调整 C99 后端的差分定位；
- 自动化审计发现实现细节正在未经记录地决定用户可见语义。
