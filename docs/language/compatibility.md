# TypeScript 兼容性与运行时能力矩阵

<!-- release-manifest:compatibility-header:start -->
> 文档版本：2.1（接入统一 Release Manifest 与 Grammar Inventory 双真源自动同步）  
> 当前基线：**Stage 25**（全仓加固、RE2 正则字面量与 for-of 解构循环变量（冻结 NIR Schema 7 / Runtime ABI v4），`tynel 0.1.0`，基线提交 `96a4179`，NIR Schema 7 / `tynel-nir/7` / `tynel-runtime-abi/4`）  
> 统一发布清单：[release-manifest.json](../release-manifest.json) ｜ 语法覆盖唯一真源：[grammar-inventory-ts702.json](grammar-inventory-ts702.json) ｜ [逐节点六层覆盖矩阵（Markdown）](grammar-inventory-ts702.md)  
> 上游语法基线：`microsoft/typescript-go` 标签 `typescript/v7.0.2`，提交 `2bd066d87f5b`（共 **351** 个 `ast.Kind`）  
> 关联文档：[语言宪章](../../LANGUAGE.md)、[长期路线图](../../ROADMAP.md)、[版本冻结与契约规范](../reference/release-v1-freeze.md)、[操作支持表](../reference/support.md)、[语义索引](semantics/README.md)
<!-- release-manifest:compatibility-header:end -->

## 1. 审计机制与六层覆盖模型

自 Stage 21 收口起，Tynel **不再依赖人工维护的语法功能清单**。所有 TypeScript 7.0.2 语法覆盖结论均由 `tools/grammar-inventory` 从上游 `kind_generated.go` 与 Tynel 六层源码、双后端 `FeatureMatrix` 实时交叉审计生成，并由 `go test ./tools/grammar-inventory/...` 与 `go run ./tools/grammar-inventory --check` 防止漂移：

| 编译流水线层 | 审计数据源 | 核心问题 |
| --- | --- | --- |
| 1. Parser / Adapter | `.work/frontend/typescript-go/internal/ast/kind_generated.go` + `bridge/tsgo/_adapter/*.go` | 上游 `typescript/v7.0.2` 能否解析；适配层是提取、擦除、透传还是忽略 |
| 2. SEMA | `compiler/sema/*.go` | Tynel 独立语义层是否对该节点执行类型/控制流/效果检查 |
| 3. Capability | `compiler/capability/*.go` | 能力层是放行、按条件放行还是按稳定错误码拒绝 |
| 4. Lowering | `compiler/lower/*.go` | 是否降低为 NIR、编译期擦除还是拒绝 |
| 5. NIR | `compiler/nir/*.go`（Schema 7） | 映射到哪些 NIR 语句/表达式操作码与复合类型 |
| 6. Backend | `internal/backend/gofork/gofork.go` + `internal/backend/c99/c99.go`（`FeatureMatrix`） | Go Fork 生产后端与 C99 差分后端的实际支持/显式拒绝状态 |

统一状态词汇沿用[语言宪章](../../LANGUAGE.md)：`supported`、`planned`、`rejected`、`deferred`、`not-targeted`、`erased`、`lexical`、`internal`。

## 2. 工程与版本基线（实测）

<!-- release-manifest:compatibility-baseline-table:start -->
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
<!-- release-manifest:compatibility-baseline-table:end -->

---

## 3. TypeScript 7.0.2 Grammar Inventory 实测汇总

完整 351 项逐节点六层表见 [grammar-inventory-ts702.md](grammar-inventory-ts702.md) 与机器可读 [grammar-inventory-ts702.json](grammar-inventory-ts702.json)。以下为实测统计与分类摘要：

### 3.1 全量上游 `ast.Kind` 盘点（351 项）

<!-- grammar-inventory:compatibility-summary:start -->
| 分组 | 数量 | `supported` | `partial` | `planned` | `deferred` | `rejected` | `not-targeted` | `erased` / `lexical` / `internal` |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| 语法树 AST 节点（`parse-tree`） | 141 | 72 | 40 | 0 | 19 | 3 | 5 | 2（`internal`） |
| 具独立语义的 Token / 运算符 / 关键字 | 68 | 51 | 6 | 0 | 7 | 4 | 0 | 0 |
| 纯词法分隔符 / Trivia / 上下文关键字 | 99 | — | — | — | — | — | — | 99（`lexical`） |
| JSDoc 节点（`jsdoc`） | 36 | — | — | — | — | — | — | 36（`erased`） |
| 上游内部合成节点（`internal`） | 7 | — | — | — | — | — | — | 7（`internal`） |
| **合计** | **351** | **123** | **46** | **0** | **26** | **7** | **5** | **144** |

> 细粒度 Grammar Form（Schema v2）：已为 **46** 个多上下文 `ast.Kind` 拆出 **114** 条独立 `GrammarForm`（`63` 条 `supported`、`51` 条显式受限/拒绝/延期），全部 **114/114** 条 Form 均已绑定并经 AST 核验可执行测试证据（共 **152** 条绑定，覆盖 `30` 个测试文件 / `51` 个测试函数），详见 [grammar-inventory-ts702.md](grammar-inventory-ts702.md#3-多上下文-ast-kind-的-grammar-form-细粒度矩阵)。
<!-- grammar-inventory:compatibility-summary:end -->

### 3.2 Stage 22–25 `planned` 缺口清零与特性演进结论（0 项剩余）

Stage 22 Wave A–E 已将矩阵中 `planned` 缺口清零（`0` 项）；随后 **Stage 23** 落地一等类值与构造器模型（`ClassExpression`、`ConstructSignature`、`ConstructorType` 及构造器内 `MetaProperty` `new.target`，升级至 NIR Schema 7），**Stage 24** 经 [ADR 0011](../decisions/0011-stage-24-language-and-abi-stabilization.md) 正式冻结 NIR Schema 7 与跨后端 Runtime ABI v4，**Stage 25** 进一步在零 NIR/ABI 改动下落地线性时间 RE2 正则字面量（`RegularExpressionLiteral` 桥接 `@tynel/regex`）与 `for...of` / `for await...of` 解构循环变量。

### 3.3 已支持核心语言能力速览（112 项 `parse-tree` + 57 项语义 Token）

- **基础值与复合结构**：`number`（IEEE 754 binary64）、`boolean`、`string`（UTF-16 码元、模板插值与标签模板 `` tag`...${x}...` ``）、线性时间 RE2 正则字面量（`/pattern/flags`，支持无状态 `i`/`m`/`s` 标志、`.test()`、`.source` 与 `RegExp` 传递）、`null`/`undefined`/`void`/`never`、静态对象（读写、递归、可选属性、简写属性 `{ x, y }`、展开 `{...a}`）、同质数组（读写、越界退出码 `6`、展开 `[...xs]`）、定长/可变参数元组、确定性数字/字符串 `enum`。
- **声明、函数与一等类**：顶层函数、泛型函数/类/方法、函数与方法重载、可选/默认/剩余参数、箭头函数与函数表达式、词法闭包（可变 `let` 堆装箱）、解构与 `...rest`、`class` 与一等类值（`ClassExpression`、`new.target`、构造器类型 `new (...) => T` 与构造器签名、继承、抽象类、`super`、`instanceof`、`get`/`set` 访问器、`#private` 私有字段/方法/访问器、`static { ... }` 静态代码块、`Error` 子类）、`namespace`（确定性 `$ns$` 降级）、用户侧 `.d.ts` 类型消费。
- **表达式与控制流**：算术/取余/幂运算 `**`（复用 `tynel.math.pow` 原语）/32 位位运算、严格比较、短路逻辑、三元式、`??`、`?.`/`?.[]`/`?.()`、独立赋值与复合赋值（含幂赋值 `**=` 与短路逻辑赋值 `||=`/`&&=`/`??=`）/`++`/`--`、一元 `void expr`、`typeof`/`in`/`instanceof` 缩窄、`satisfies`、空语句 `;`、`if`/`else`、`while`/`do...while`/`for`/`for...of`/`for await...of`（含 Stage 25.3 解构循环变量）/`for...in`、`switch`（穷尽检查）、循环标签、`try`/`catch`/`finally`/`throw`、`async`/`await` 与 `Promise<T>`、`function*`/`async function*`/`yield`/`yield*`、块级 `using`/`await using`（严格 LIFO 与异常展开）。
- **模块与 Tynel 扩展**：相对 `.ts`/`.d.ts` ESM 导入导出（含 `export * as ns from ...` 聚合命名空间再导出）、`@tynel/*` 17 个内置标准库模块、本地包（`tynel.json`/`tynel.lock`）、不变品牌值类型（`List`/`Map`/`Set`/`Bytes`/`StringBuilder`）及 9 级进程退出码（`0`–`8`）。

### 3.4 永久拒绝与延期边界

- **永久 `rejected`（7 项）**：`AnyKeyword`（`cap.any`）、`AsExpression` / `TypeAssertionExpression` / `NonNullExpression`（`cap.type-escape`）、`EqualsEqualsToken` / `ExclamationEqualsToken`（`cap.bad-operator`）、`VarKeyword`（`cap.unsupported-syntax`）。
- **永久 `not-targeted`（5 项）**：`WithStatement`、`DeleteExpression`、`ImportEqualsDeclaration`、`ExternalModuleReference`、`NamespaceExportDeclaration`（以及 `eval`、动态 `Function`、CommonJS `require`、npm/Node 宿主兼容）。
- **`deferred` 待独立 RFC（26 项：19 项 `parse-tree` + 7 项语义 Token）**：JSX/TSX（14 项含文本 Token）、`Decorator`、`BigInt`（2 项：`BigIntLiteral`、`BigIntKeyword`）、`SymbolKeyword`、`AccessorKeyword`、`DeferKeyword`、`CallSignature`、`IndexSignature`、`ImportType`、`DebuggerStatement`、`ImportAttributes`（2 项）。（注：`ClassExpression`、`ConstructSignature`、`ConstructorType` 已在 Stage 23 晋升 `supported`；`MetaProperty` 与 `RegularExpressionLiteral` 已按上下文拆分为 `partial`，分别支持构造器内 `new.target` 与无状态 RE2 `i`/`m`/`s` 标志。）

---

## 4. TypeScript Type System 兼容性矩阵（`compiler/sema`）

> 审计范围：`compiler/sema/`（`types.go`、`type_eval.go`、`type_memo.go`、`generic_infer.go`、`check.go`、`flow.go`、`soundness.go`、`stdlib_check.go`），支持 `TYNEL_CHECKER=sema` 脱离 `tsgo` Checker 诊断独立运行。

### 4.1 类型能力与 SEMA 裁决状态

| 类型能力 | 状态 | 边界说明与证据 |
| --- | --- | --- |
| 标量、字面量类型、非递归与递归对象/接口、结构子类型 | `supported` | 协归纳结构子类型与递归类型等价，含 `compiler/sema/property_test.go` |
| 多成员联合、判别联合、交叉类型 `A & B`（对象合并） | `supported` | 冲突交叉属性报 `sema.intersection-conflict` |
| `keyof T`、索引访问 `T[K]`（对象/数组/元组/键联合） | `supported` | 编译期规范化求值 |
| 泛型函数/接口/别名/类/方法、约束 `extends`、默认类型参数、型变标注 | `supported` | 单态化至具体 NIR 实例；S21-C 补齐型变感知 `infer` 交集合并 |
| 条件类型 `T extends U ? X : Y`、`infer` 模式匹配、联合分布求值 | `supported` | 含 7 维度条件类型差分测试 `conditional_distribution_test.go` |
| 映射类型 `{ [K in keyof T]: ... }`、`±readonly`/`±?`、Key Remapping `as` | `supported` | 同态修饰符保留与 `never` 键过滤 |
| 模板字面量类型与内置字符串变换（`Uppercase`/`Lowercase`/`Capitalize`/`Uncapitalize`） | `supported` | 笛卡尔积上限 `128`，超限退化为 `string` |
| 标准工具类型（`Partial`/`Required`/`Readonly`/`Pick`/`Omit`/`Record`/`Exclude`/`Extract`/`NonNullable`/`ReturnType`/`Parameters`/`Awaited`） | `supported` | 全部由 SEMA 编译期求值 |
| 控制流缩窄、必然赋值、静态效果分析、用户类型守卫 `x is T`、断言函数 `asserts x` / `asserts x is T` | `supported` | 含 `cfg_soundness_test.go` 与 `flow_effect_test.go` |
| `unknown` 与 `satisfies` | `supported` | `unknown` 在类型空间与 `satisfies` 完整支持；无界运行时槽位报 `cap.unknown-runtime` |
| 高级泛型上下文推导（回调/可选属性/可空联合/交叉模式/BCT） | `supported` | `generic_infer.go` 多轮推导；展开实参与无上下文仅返回值类型参数报 `sema.unsupported-generic` |
| `TypeQuery` / `OptionalType` / `NamedTupleMember` / `ThisType` | `supported` | Stage 22 S22.3 已在 `typeFromNode`、SEMA 与元组补齐中完整支持 |
| `any`、`as`、`<T>x`、`x!` | `rejected` | `cap.any` / `cap.type-escape` |

### 4.2 类型计算预算与终止性约束

| 约束维度 | 当前阈值 | 位置 |
| --- | --- | --- |
| 类型摘要验证深度 / 节点数 | `maxTypeDepth = 32`、`maxTypeNodes = 4096` | `compiler/frontend/type.go` |
| SEMA 类型求值递归深度 | `maxEvalDepth = 64`（超限报 `sema.type-complexity`） | `compiler/sema/types.go`、`type_eval.go` |
| 模板字面量笛卡尔展开上限 | `maxTemplateExpansion = 128`（超限退化为 `string`） | `compiler/sema/type_eval.go` |
| 类型实例化缓存与总步数预算 | `maxMemoEntries = 4096`、`defaultMaxEvalSteps = 10_000` | `compiler/sema/type_memo.go`、`type_eval.go` |

---

## 5. Go Runtime / Tynel Runtime 能力矩阵

> 审计范围：`runtime/*`（18 个包）与 `compiler/stdlib/declarations/*.d.ts`（17 个模块，**333 项** `tynel-native-abi/1` 绑定）。所有公共 API 经 `compiler/stdlib/governance_audit_test.go` 守卫零 Go 内部类型泄漏。

| Go Runtime 能力域 | Go 底层能力 | Tynel 公共契约 | 状态 | 说明 |
| --- | --- | --- | --- | --- |
| GC、对象分配与生命周期 | Go 三色并发 GC、写屏障 | 跨后端统一 Runtime ABI v4（`tynel-runtime-abi/4`，兼容 `v1..v4`）GC 可见对象/数组/闭包/容器句柄布局、`using`/`await using` 接入 `ResourceScope` | `supported` | `GOGC=1` 高频 GC 压测、S21-B 句柄销毁回收与 C99 ASan+UBSan 压测通过 |
| 异步结果与任务调度 | goroutine 调度器 | `Promise<T>`、`async`/`await`、`@tynel/async`（46 项：`Task<T>`、`TaskGroup`、`Deferred`、`Timer`、`Ticker`、`RuntimeStats`） | `supported` | 严格禁止泄漏 goroutine；含取消/超时与竞态加固 |
| 通道与多路选择 | Go `chan`、`select` | `@tynel/sync`（`Channel<T>`、`SelectCase`、零 `reflect` 异构 `Select`） | `supported` | 含 `selectRecv`/`selectSend`/`selectTimeout`/`selectWait`/`selectTry` |
| 同步原语 | `sync.Mutex`/`RWMutex`/`WaitGroup`/`Once`/`Cond`/信号量 | `@tynel/sync`（6 类原语，连同通道/原子共 72 项导出） | `supported` | 零额外协程泄漏、受控 `Error` 校验与显式销毁生命周期 |
| 原子操作与内存模型 | `sync/atomic`、Go Memory Model | `@tynel/sync`（`AtomicInt`/`AtomicBool` 顺序一致原语） | `supported` | `AtomicInt` 严格限制在 `±(2^53-1)` 安全整数范围，溢出抛 `RangeError` |
| 定时器与周期触发 | `time.Timer`、`time.Ticker` | `@tynel/time`（16）+ `@tynel/async`（`Timer`、`Ticker`） | `supported` | 基于 `AfterFunc` 零额外协程泄漏 |
| 网络、文件、路径、进程与 I/O | netpoller、`net`/`crypto/tls`/`net/http`、`os`/`os/exec` | `@tynel/net`（25）、`@tynel/fs`（21）、`@tynel/path`（15）、`@tynel/process`（11）、`@tynel/io`（8） | `supported` | 覆盖 Windows `ReadDir` `ENOTDIR`、文件读写与路径规范化 |
| 文本、集合、字节、编码、正则、JSON、加密、数学、测试 | Go stdlib 与线性正则/UTF-16 实现 | `@tynel/text`（46）、`@tynel/collections`（41）、`@tynel/math`（30）、`@tynel/bytes`（18）、`@tynel/json`（17）、`@tynel/encoding`（16）、`@tynel/regex`（13，Stage 25.2 正则字面量桥接）、`@tynel/test`（10）、`@tynel/crypto`（3） | `supported` | 全部通过零 Go 类型泄漏审计 |
| 运行时观测与诊断 | `runtime.MemStats`、`pprof`、DWARF | `tynel debug`/`profile`、`@tynel/async` `runtimeStats()` 与 `runtimeGc()` | `supported` | 明确 `activeTasks` 空闲归零契约 |

---

## 6. 工具链、后端与平台矩阵

| 能力 | 状态 | 说明 |
| --- | --- | --- |
| CLI 核心（`version`/`check`/`build`/`run`/`build-ir`/`dump`/`toolchain`） | `supported` | 退出码 `0`–`8` 与 `--diagnostics=json` 稳定；`run`/`build` 默认目标自动匹配当前宿主平台 |
| 开发工具链（`init`/`pkg`/`fmt`/`test`/`doc`/`lsp`/`debug`/`profile`） | `supported` | 已完成 Stage 17–25 语法与 17 个标准库模块全量回归适配（含 Windows 大小写不敏感 LSP VFS） |
| `gofork` 生产后端 | `supported` | 遵循冻结的 `tynel-runtime-abi/4` 与 `tynel-nir/7`，FeatureMatrix `Types 13/13`（`+1` 编译期擦除 `intersection`）、`Stmts 28/28`、`Exprs 32/32`、`Features 15/15`（含 `gc`/`first-class-classes`/`dynamic-class-gc`），覆盖全部 17 个 `@tynel/*` 模块 |
| `c99` 差分后端 | `supported` | 遵循统一冻结的 `tynel-runtime-abi/4` 与 `tynel-nir/7`，FeatureMatrix `Types 13/13`（`+1` 编译期擦除 `intersection`）、`Stmts 28/28`、`Exprs 32/32`、`Features 16/16`（在共享 15 项基础上含 `arena-short-lived`）；与 `gofork` 在全部 NIR 运行时类型、操作码及共享特性上保持 100% 对齐（由 `TestStage26BackendCapabilityMatrixParityAndStaticSeparation` 守卫） |

> **静态类型能力 vs. 后端运行时能力边界**：条件类型、映射类型、`infer`、模板字面量类型、交叉类型（`A & B`，标记为 `SupportErased`）、`keyof`/索引访问、`satisfies`、泛型单态化与流敏感缩窄均由前端 `compiler/sema` 与 `compiler/lower` 在编译期完全求值并擦除/展平，不作为独立运行时类型进入 NIR；后端 `FeatureMatrix` 仅度量进入 NIR Schema 7 后的运行时类型（13 种）、语句操作码（28 种）、表达式操作码（32 种）及宿主运行时特性。
| `darwin/arm64` | `supported` | Tier 1（本地与 CI 实机编译运行全量验证） |
| `linux/amd64`、`linux/arm64`、`windows/amd64` | `supported`（CI 实机） | Tier 2（已接入 `tier1-matrix.yml` 多平台实机原生测试、C99 差分与自举 CI 门禁） |
| `darwin/amd64` | `planned` | 纯 Go `CGO_ENABLED=0` 交叉编译通过，晋升 Tier 1/2 需补齐持续实机运行门禁 |

---

## 7. TypeScript 基线升级与矩阵防漂移流程

升级 `bridge/tsgo` 锁定的 `typescript-go` 版本或修改任一语法节点实现时，必须按以下顺序执行：

1. **机器审计前置**：运行 `go run ./tools/grammar-inventory --check`；若上游 `kind_generated.go` 新增/变更 `ast.Kind` 或后端 `FeatureMatrix` 变化，必须先更新 `tools/grammar-inventory/spec.go` 并重新生成 `grammar-inventory-ts702.json` / `.md`。
2. **语法与语义回归**：运行 `go test ./tools/grammar-inventory/... ./compiler/frontend/... ./compiler/capability/... ./compiler/sema/... ./tests/source/...`，核对默认模式与 `TYNEL_CHECKER=sema` 均无漂移。
3. **工具链与双后端回归**：运行 `compiler/format`、`compiler/docgen`、`internal/lsp` 与 `internal/backend/...` 测试，确认无崩溃与差分回归。
4. **文档同步**：同步更新本文件、`ROADMAP.md` 与 `docs/validation/` 实测记录后方可合入。

## 8. 并发内存模型与 Happens-Before 契约（Stage 24 冻结，见 [ADR 0011](../decisions/0011-stage-24-language-and-abi-stabilization.md)）

Tynel 采用 DRF-SC 并发内存模型（完整 15 条规则见 [并发内存模型规范](semantics/memory-model.md)），全部公开同步与原子原语提供如下跨任务 **happens-before** 保证（无同步原语保护的并发读写构成数据竞争，属于未定义行为）：

1. **任务派发与汇合（`@tynel/async`）**：`taskSpawn` / `taskGroupSpawn` happens-before 子任务体开始执行；子任务落定 happens-before 对应 `taskAwait` / `taskGroupWait` 返回。
2. **通道与多路选择（`@tynel/sync`）**：向 `Channel<T>` 发送值（含 `selectSend`）happens-before 对应 `channelRecv` / `channelTryRecv` / `selectRecv` 返回；`channelClose` happens-before 观察到 `closed === true` 的接收返回。
3. **锁、信号量、等待组与单次执行（`@tynel/sync`）**：`mutexUnlock` / `rwMutexUnlock` / `rwMutexRUnlock`、`waitGroupDone`、`semaphoreRelease`、`onceDo` 首次回调完成均 happens-before 对应的后续获取或等待返回；`condWait` 原子释放并重新持有绑定 `Mutex`。
4. **顺序一致原子操作（`AtomicInt` / `AtomicBool`）**：全部读写与 RMW 操作按顺序一致全序执行；被另一任务观察到的写操作 happens-before 该读/RMW 操作。`AtomicInt` 严格限制在 `[-9007199254740991, 9007199254740991]` 内，越界或非整数抛出受控 `RangeError` 且不产生部分写入。
