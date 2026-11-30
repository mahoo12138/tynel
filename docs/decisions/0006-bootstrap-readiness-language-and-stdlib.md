# 0006 自举前置：语言完备化与工程级标准库边界

> 状态：已采纳（2026-11-30，Stage 6B 基线决策已确认，按 `S6B.1`–`S6B.13` 推进）
> 关联：[ROADMAP.md](../../ROADMAP.md) 阶段 6B、[LANGUAGE.md](../../LANGUAGE.md)、[Stage 6B 实施计划](../plans/stage-6b.md)、[ADR 0002](0002-language-and-compatibility-policy.md)、[ADR 0003](0003-stage-2-value-model.md)、[ADR 0004](0004-go-toolchain-fork-boundary.md)、[ADR 0005](0005-developer-tooling-and-package-boundary.md)

## 背景

截至 `64d12a9`（2026-11-28），Tynel 已按 [ROADMAP.md](../../ROADMAP.md) 完成 Stage 0 至 Stage 6 的既定主线：建立语言宪章与独立 NIR（schema `3`），落地核心值模型、9 个 `@tynel/*` 标准库模块（`tynel-stdlib/1`、`tynel-native-abi/1` 共 `111` 项原生绑定）、可从锁定上游 Go `go1.27.3` 源码与零 `src/runtime` 补丁构建的 `tynel-toolchain/1` 基础设施，以及 `init`、`pkg`、`fmt`、`test`、`doc`、`lsp`、`debug`、`profile` 与四目标分层交叉构建工具链。

按照路线图排序，下一项大里程碑是阶段 7（编译器自举）。但对当前代码库做一次针对性自举可行性审计后，结论非常明确：以当前语言子集与标准库能力直接启动阶段 7 无法落地。现有纯 Go 编译器核心包 `compiler/`（不含 `*_test.go`、`internal/` 与 `cmd/`）共约 `18,727` 行代码，分布在 `18` 个包中（其中 `compiler/lower` `3,866` 行、`compiler/nir` `2,864` 行、`compiler/capability` `2,409` 行、`compiler/docgen` `2,108` 行、`compiler/manifest` `1,844` 行、`compiler/frontend` `1,442` 行），编写哪怕一个中等规模的前端/IR/验证器子系统都会触发以下两类硬阻断：

### 一、语言能力层实测阻断（7 处关键缺失）

1. **不支持递归对象与递归接口类型**：`compiler/capability/capability.go` 在第 `1857` 行与第 `1899` 行通过 `depth > 16` 预算拒绝自引用或互递归类型；`compiler/frontend/facts.go` 当前把 `Type` 作为内联树序列化进 `Facts` JSON；Go Fork 后端 `toolchain/go/overlay/cmd/compile/internal/tynel/types.go` 第 `227`、`320`、`372`、`403`、`443` 行的 `s.building[int(id)]` 也直接拒绝环状结构体（而 `compiler/nir/types.go` 的 ID 引用式 `TypeDef` 表在设计上早已允许图结构）。没有递归类型，编译器无法建模最基本的 AST、Type 或 CFG 节点。
2. **不支持字面量类型、多成员与判别联合**：`compiler/capability/capability.go` 第 `1976-1989` 行的 `unionProblem` 把联合死锁在恰好两成员的 `T | null` 或 `T | undefined`；尽管 Go Fork `types.go` 第 `430-478` 行的 `unionInfo` 在结构上已经具备 `tag int32` 与多槽位 GC 可见载荷字段的基础，上层尚未开放字面量类型（如 `"bin" | "call"`）与按鉴别标签缩窄的多成员判别联合。
3. **不支持对象字段写入与数组元素写入**：`compiler/capability/capability.go` 第 `888` 行的 `cap.assign-target` 要求赋值目标必须是直接局部 `let` 标识符，导致 `state.pos = state.pos + 1`、`node.resolved = true` 或 `slots[i] = val` 一律被编译期拒绝。
4. **不支持函数内读取模块级 `const`**：`compiler/capability/capability.go` 第 `1167` 行以 `cap.module-const-in-function` 拒绝函数体读取同模块顶层 `const`（跨模块边界也受限于缺乏模块全局可读槽位），致使任何常量查找表、版本魔数、诊断码表或默认哨兵对象都无法跨函数复用。
5. **缺少 `switch`、变量取负 `-x`、取余 `%` 与位运算**：`compiler/capability/capability.go` 第 `601` 行明确拒绝 `SwitchStatement`；第 `550` 行（`cap.bad-unary`）拒绝除数字字面量 `-1` 之外的一元取负；第 `525` 与 `541` 行（`cap.bad-operator`）拒绝 `%` 以及 `&` `|` `^` `~` `<<` `>>` `>>>`，无法实现哈希、位标志位、对齐、浮点格式化/解析校验和状态机分派。
6. **缺少模板字符串插值、用户泛型接口/别名、默认/剩余参数与模块组装语法**：`compiler/capability/capability.go` 第 `593` 行拒绝 `TemplateExpression`；第 `59` 行拒绝泛型类型别名与泛型接口（无法定义可复用的 `Result<T, E>`、`Node<T>`）；第 `197` 行拒绝默认参数；剩余参数（`...args: T[]`）、基础对象/元组解构、再导出 `export ... from` 与命名空间导入 `import * as`（第 `287` 行）均未开放。
7. **不支持 `void` 匿名函数与词法闭包捕获**：`compiler/capability/capability.go` 第 `2055` 行（`cap.closure`）拒绝捕获任何外层变量的箭头函数或匿名函数表达式，也尚未支持无返回值的 `void` 匿名回调，无法在树遍历、集合排序/过滤和编译器 Pass 组合中携带上下文状态。

### 二、标准库与运行时能力实测缺口（5 处关键缺失）

1. **`@tynel/collections` 缺乏核心映射与排序结构**：当前仅有 `List<T>` 与 6 个数组复制函数，缺乏编译器符号表/类型表/去重集合必需的 `Map<K, V>`、`Set<T>`，也缺乏基于比较回调的 `listSort` / `arraySort` 以及 `listReverse` / `listSlice`。
2. **`@tynel/text` 缺乏数字文本转换、切分/替换、缓冲拼接与 UTF-8/UTF-16 换算**：当前 21 个纯文本函数覆盖切片、查找与码元读取，但缺少 `formatNumber` / `formatBool` / `parseNumber` / `parseIntRadix`、`split` / `join` / `replace` / 大小写转换、避免循环 `O(n²)` 拼接的 `StringBuilder`，以及连接编译器源码字节偏移与 UTF-16 字符串模型的 `utf8ByteLen` / `utf8OffsetToUtf16` / `utf16OffsetToUtf8`。
3. **缺乏原始二进制字节缓冲、文件二进制读写、临时目录与内容哈希**：缺乏 `@tynel/bytes`（`Bytes`）、`@tynel/fs` 的 `readBytesFile` / `writeBytesFile` / `realpath` / `makeTempDir`，以及构建身份和内容寻址必需的 `@tynel/crypto`（`sha256Hex` / `sha256Bytes`）。
4. **缺乏无反射结构化 JSON 解析与序列化**：编译器前端事实（`facts`）、中间表示（`nir`）、`tynel.json` / `tynel.lock` 与 `--diagnostics=json` 都以 JSON 为载体，当前没有不依赖 `any` 或运行时反射的 `@tynel/json` 模块。
5. **`@tynel/io` 与 `@tynel/process` 缺乏完整 CLI 与工具链驱动原语**：缺少 `readStdinAll` / `readStdinLine`、`args(): string[]`、环境变量读写（`getEnv` / `envKeys`）以及调用 Go 工具链、前端或测试子进程的受控 `exec`。

因此，在进入阶段 7 前必须先设立专门的自举前置阶段，同时明确划分哪些语言与标准库能力进入本阶段，哪些重型特性继续保持在子集之外。

## 选项

### 1. 路线图编排命名与历史连续性

1. **跳过补齐，直接在 Stage 7 内部边写自举边补编译器特性**：把语言语义设计与多阶段编译器自身代码揉在一起演进，一旦底层 IR、对象模型或标准库返工，Tynel 版编译器代码必须同步大改，重蹈 [ROADMAP.md](../../ROADMAP.md) 第 10.5 节明令禁止的「过早自举」覆辙。
2. **将已有 Stage 7 顺延重编号为 Stage 8，新增 Stage 7 为语言完备化**：会破坏全仓长期引用「阶段 7 = 编译器自举」的路线图共识，且使已有 `S6.*` / Stage 7 交叉引用失焦。
3. **在 Stage 6 与 Stage 7 之间设立 Stage 6B，使用独立工作包编号 `S6B.0`–`S6B.13`（推荐）**：不改变 Stage 0–7 的已有阶段含义，不与已收口的 `S6.5`（LSP）编号冲突，先完成语言完备化与工程级标准库，再用独立的试金石门禁把关是否具备进入 Stage 7 的工程条件。

### 2. 中间表示（NIR）协议演进

1. **强行把所有新增运算与写入塞进 NIR schema `3`**：会把字段写入、数组元素写入、模块可变初始化槽位与闭包环境伪装成不清晰的伪函数调用，破坏 `nir.Verify` 对操作数、副作用与类型的静态核查，也无法清晰兼容既有 `mvp/*` 与 Stage 2–6 黄金回放测试。
2. **演进到 NIR schema `4`，保留 `compiler/nir/legacy.go` 显式升级迁移（推荐）**：为字段写入（`OpSetField`）、元素写入（`OpSetIndex`）、变量一元操作（`OpUnary`：取负 `-`、按位取反 `~`）、取余与 32 位位运算、模块只读全局表（`Globals` + `OpGlobal`/`OpSetGlobal` 在 `__init$N` 写入）及词法闭包构造（`OpClosure`）定义清晰独立的高层节点；同时保留 v1/v2/v3 → v4 升级路径，确保 `nir.Verify` 与 `nir` 测试继续严密且零 Go 内部类型泄漏。

### 3. 递归类型、判别联合与闭包运行时模型（零 `any`、零反射、零 `src/runtime` 补丁）

1. **通过 `any` / `interface{}` / `reflect` 或修改 Go `src/runtime` 实现对象与联合**：违反 [ADR 0003](0003-stage-2-value-model.md) 与 [ADR 0004](0004-go-toolchain-fork-boundary.md) 确立的静态强类型布局与零 `src/runtime` 补丁红线，还会把动态派发成本带入每个基本操作。
2. **沿用并扩展纯静态 GC 可见布局与 Go Fork 受控适配层（推荐）**：
   - **递归对象**：在 `frontend.Facts` 引入顶层 `TypeTable` 并通过引用 ID 序列化消除 JSON 树无限递归；在 `capability` 做有界环校验并保留合法互递归结构；在 Go Fork `toolchain/go/overlay/cmd/compile/internal/tynel/goir_adapter.go` 中通过两阶段具名定义类型构造自引用指针结构体（`types.NewNamed` / `SetUnderlying`），所有指针字段对 Go GC 原生可见；
   - **字面量类型与判别联合**：直接复用并泛化 Go Fork 既有的 `unionInfo`（`tag int32` + 各可执行成员固定类型字段），由前端基于判别标签字段和 `typeof` 给出合法缩窄，降低器显式检查标签后安全拆箱；
   - **词法闭包**：对只读捕获按值嵌入闭包环境，对可变捕获 `let` 做单字段堆指针单元装箱，降低为 `OpClosure` 并在 Go Fork 中统一生成 Go 闭合函数值，函数签名对调用方完全透明。

### 4. 标准库演进契约与错误模型

1. **改写现有标准库为抛出语言级异常的新签名，或允许 Go 类型泄漏进公共 `.d.ts`**：破坏已验收的 `tynel-stdlib/1`（9 模块、`111` 项绑定）向后兼容承诺，并违背 [ROADMAP.md](../../ROADMAP.md) 第 2.5 节。
2. **保持 `tynel-stdlib/1` 与 `tynel-native-abi/1` 向后兼容纯增补，延续不变品牌与扁平 `*Result<T>` 契约（推荐）**：
   - 已有 9 个模块及 `111` 项绑定的符号名、类型签名与语义保持完全兼容，新增 `Map<K, V>`、`Set<T>`、`StringBuilder`、`Bytes` 延续 `@tynel/collections` 的 `TypeOnly` 不变品牌规范（支持 `===`/`!==` 引用身份）；
   - 不提前引入语言级 `try`/`catch`/`throw`，外部 I/O、文本解析、JSON 解析与子进程调用失败继续通过扁平 `{ ok: boolean, value: T, ... }` 结果结构显式返回，而下标越界与非法容量继续按数据错误退出状态 `6`；
   - 新增运行时实现全部落在独立纯 Go 的 `runtime/...` 包中，并全部纳入四目标 `CGO_ENABLED=0` 交叉编译门禁。

### 5. 语言范围裁剪（Stage 6B 纳入 vs 明确延后）

1. **一次性覆盖所有 TypeScript/JavaScript 高级语法（含 `class`、继承、异常、`async`/`await`、条件类型、映射类型、JSX）**：大幅拉长周期并引入运行时调度、异常处理栈展开与重型面向对象派发复杂度，而编写静态强类型编译器核心并不依赖这些特性。
2. **精准聚焦编译器工程与系统程序刚需子集（推荐）**：Stage 6B 只补齐结构化数据建模（字段/数组写入、递归对象、泛型接口与别名、字面量与判别联合）、控制流与运算（`-x`、`%`、位运算、`switch`、模块级 `const` 读取、模板插值、默认/剩余参数、基础解构、再导出/命名空间导入）以及 `void` 匿名函数与词法闭包；明确将 `class`、`try`/`catch`/`throw`、`async`/`await`/Promise、`any`/`unknown`、条件/映射类型、`eval`、`bigint` 与 npm/Node 生态保留在 Stage 6B 之外。

### 6. 进入 Stage 7 的实证验收门禁

1. **各语法特性和标准库单元测试各自通过即宣布可以自举**：单体玩具测试容易掩盖递归树节点 + 判别联合 + `switch` + 闭包 + `Map` + `@tynel/json` + `@tynel/fs` 组合时的内存、GC、单态化与模块链接缺陷。
2. **以纯 Tynel 编写并原生编译运行「自举试金石（Bootstrap Readiness Canary）」作为 Stage 6B 收口硬门禁（推荐）**：使用纯 Tynel 编写一个真实的编译器核心子系统（如 NIR schema `4` 解码/校验器与迷你前端/静态检查器），编译为原生二进制后在仓库真实 `.ts` 与 NIR 夹具上与现有 Go 实现逐条差分，并与全量四目标编译、`./tools/clean-build` 及 `./tools/independent-run` 一并验收通过，方具备开启 Stage 7 的条件。

## 决定

对以上六项议题均采用推荐方案，确立以下 Stage 6B 基线规则：

1. **阶段架构**：在 Stage 6 与 Stage 7 之间设置 **Stage 6B（`S6B.0`–`S6B.13`）**，分 Wave A（语言完备化 `S6B.1`–`S6B.7`）、Wave B（工程级标准库 `S6B.8`–`S6B.12`）与 Wave C（自举试金石与综合收口 `S6B.13`）推进，不重排原有阶段 0–7 编号。
2. **IR 与迁移**：演进至 **NIR schema `4`**，扩展字段/数组写入、一元取负与按位取反、取余与 32 位位运算、模块可读 `Globals` 表及闭包构造节点，并在 `compiler/nir` 保留显式旧版本迁移与严格不变量校验。
3. **无反射运行时表示**：递归对象采用前端 `TypeTable` + Go Fork `goir_adapter.go` 两阶段具名自引用指针结构体；多成员与判别联合复用 `unionInfo` 标签结构体；词法闭包通过堆单元装箱可变捕获 `let` 并降低为标准 Go `func` 值；继续严守零 `any`、零运行时反射与 [ADR 0004](0004-go-toolchain-fork-boundary.md) 零 `src/runtime` 补丁红线。
4. **标准库向后兼容扩展**：维持 `tynel-stdlib/1` 主版本，在不破坏已有 9 模块 `111` 项绑定的前提下，补齐 `Map<K, V>`、`Set<T>`、`listSort`/`arraySort`、`StringBuilder`、文本数字互转与 UTF-8/UTF-16 换算、`@tynel/bytes`、`@tynel/fs` 二进制/临时目录接口、`@tynel/crypto` SHA-256、`@tynel/json`（基于判别联合的严格 JSON 解析与序列化）、`@tynel/io` stdin 读取与 `@tynel/process` 环境变量/受控 `exec`，全部遵循无异常扁平结果返回或数据错误退出 `6`。
5. **诚实的语言裁剪**：明确将 `class`、`try`/`catch`/`throw`、`async`/`await`、`any`/`unknown`、条件/映射类型、`eval`、`bigint` 与 npm/Node 兼容性留在 Stage 6B 之外；继续要求所有特性走通语法、前端、能力、降低、NIR、Go Fork 与原生运行时（含 `-0`/NaN/UTF-16/SameValueZero/Node 差分验证）。
6. **硬性自举门禁**：`S6B.13` 必须交付可原生编译执行的纯 Tynel 编译器子系统试金石并与 Go 参考实现差分一致，才能打开阶段 7 大门。

## 影响

- `compiler/frontend`、`bridge/tsgo/_adapter` 与 `compiler/capability` 需要把 `Type` 从内联递归树切换为带引用 ID 的 `TypeTable` 表示，并在 `internal/host`、`compiler/docgen`、`internal/lsp` 与黄金 facts 快照中保持向后兼容消费。
- `compiler/nir` 将升级至 `SchemaVersion = 4` 并提供 `legacy.go` 迁移解码器；`compiler/lower`、`compiler/modules` 与 `compiler/merge` 需承接写入目标、`switch`、默认/剩余参数、解构、模块可读常量、闭包捕获提升及多成员联合降低。
- `toolchain/go/overlay/cmd/compile/internal/tynel` 仅在受控适配器内增加具名自引用指针结构体、扩展版多成员 `union` 与闭包环境构造，仍保持 `0` 条 `src/runtime`、`cmd/link`、`cmd/asm` 补丁。
- `compiler/stdlib` 将新增 `@tynel/bytes`、`@tynel/crypto` 与 `@tynel/json`（由 9 个模块增至 12 个内置模块），`compiler/natives` 与 `runtime/...` 新增并经四目标编译测试覆盖，既有黄金快照按阶段同步刷新；`tynel-runtime-abi/1` 与 `build.Identity` schema `4` 保持兼容并在需要时追加新布局字段。
- 既有已完成标签（`mvp/01-native-ir` 至 `mvp/06-compiler-mvp`）、Stage 4 收口（`4cbc205`）、Stage 5 收口（`1274c89`）及 Stage 6 收口（`64d12a9`）保持不可变。

## 代价与风险

- **前端 `TypeTable` 改造面较大**：同时影响 `bridge/tsgo`、序列化 JSON、`capability` 与单态化器；缓解策略是在 `S6B.4` 作为独立重构落地，确保现有全部非递归程序与历史快照零回归。
- **多成员判别联合的结构体膨胀**：若一个联合包含大量大成员分支，平铺 `v0..vn` 字段会增加栈/堆占用；缓解策略是在 Stage 6B 控制同时兼容成员类型，并把 GC 指针可见性与逃逸纳入 Go Fork 专项单测。
- **循环变量捕获与闭包装箱语义偏差**：经典 `for` / `for...of` 每次迭代产生新绑定还是共享外层绑定直接决定闭包回调行为；必须在 `S6B.7` 规格中对照现代 JS/TS 词法作用域明确规定并做 Node 差分验证。
- **标准库跨平台构建与子进程安全**：`@tynel/process` 的 `exec` 与 `@tynel/fs` 的 `realpath` / `symlinkTarget` / `makeTempDir` 在 `darwin/arm64` 与 Tier 2 `windows/amd64` 下可能出现路径与进程组差异；必须继续在每次交付后对全部 `runtime/...` 包执行四目标 `CGO_ENABLED=0` 编译门禁。

## 复评条件

出现以下任一情况时重新评估本决定：

- 递归 AST 与判别联合引入后，单文件编译的内存占用或类型表序列化体积成为实际瓶颈，需在 NIR/前端协议引入专门压缩或拆分；
- 无 `try`/`catch`/`throw` 的扁平 `*Result<T>` 传播在百行以上递归下降/IR 代码中经实测显著阻碍可读性，需评估是否优先引入受控错误传播语法糖；
- Go Fork 内置闭包环境构造或自引用结构体的内存逃逸给 Go GC 带来不可接受的开销；
- 在实施过程中发现自举还必须依赖某项未列入 `S6B.1`–`S6B.12` 的语法或标准库原语，应及时记录变更并在 `S6B.13` 试金石前补齐而非硬闯 Stage 7。
