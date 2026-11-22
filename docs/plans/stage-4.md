# Stage 4 实施计划：Tynel 标准库与模块生态

> 状态：S4.1–S4.6 全部实现并验证，详见 [Stage 4 综合验收报告](../validation/stage-4-stdlib.md)
> 前置：Stage 3 已提交（`7685698`，S3.1–S3.12 全部实现并验证）
> 路线图：[ROADMAP.md](../../ROADMAP.md) 阶段 4
> 关联：[语言宪章](../../LANGUAGE.md)、[兼容性矩阵](../language/compatibility.md)、[操作支持表](../reference/support.md)、[Runtime ABI v1](../reference/runtime-abi.md)

## 1. 阶段目标

Stage 4 建立由 Tynel 自己定义与维护的 `@tynel/*` 标准库体系及配套 Native ABI 契约，使用户程序能通过标准的 TypeScript 模块导入使用数学计算、文本处理、标准输入输出、文件系统与时钟等基础能力，同时保持两条底线：

- 公共契约始终以 TypeScript `.d.ts` / `.ts` 模块形态暴露给用户源码，不把 `math.Abs`、`io.Reader`、`os.File` 或 `context.Context` 等 Go 语言包与符号名暴露成 Tynel 公共 API；
- 运行时原生能力经由稳定 Native ID、显式签名与效果声明穿过 NIR 与 bridge，不破坏独立 NIR 边界、GC 可见指针契约与构建身份校验。

本阶段仍不追求完整 Node.js API 或 npm 生态兼容。每个标准库模块按最小可用切片推进，只有声明、前端解析、类型/能力规则、NIR、原生支持与运行回归全部通过后，状态才在兼容性矩阵中由 `planned` 变为 `supported`。

## 2. 当前基础与缺口

已经具备（Stages 0–3）：

- 标量（`number` binary64、`boolean`、`void`）、UTF-16 `string`、静态对象（含可选属性）、同质数组、定长元组、可空联合（`??` / `?.` / `?.[]` / `?.()`）、无捕获函数值与单态化泛型函数；
- 完整控制流（`if/else`、经典 `for`、`for...of`、`while`、`do...while`、循环标签与 `+=` / `++` 等语句级更新）；
- `project.Resolver` 抽象、显式相对 `.ts` 依赖图、模块符号表、深度优先初始化顺序与合并降低；
- NIR schema 3、Runtime ABI v1（`tynel dump abi`）与构建身份/事务机制。

仍然缺少：

- 编译器内置 `@tynel/*` 虚拟模块解析与声明加载路径：当前 `project.Root` 一律把非 `./` / `../` 导入当作裸模块拒绝，`tsgo` 适配层也没有内置标准库映射；
- 稳定的 **Native ABI** 契约与 NIR 原生调用表示：当前只有硬编码的全局 `console.log`，没有通用、可扩展、经验证器核对的 Native ID 机制；
- 数值计算、文本操作、进程/流、集合、路径/文件与时间等标准库模块，以及它们与 `dump` / 构建身份 / 发行清单的联动校验。

## 3. 标准库三层架构与 Native ABI 边界

按 [ROADMAP.md](../../ROADMAP.md) 阶段 4 设计，标准库划分为三层：

1. **公共 API 层（TypeScript 声明与模块接口）**：随编译器分发的 `@tynel/*` 声明（如 `@tynel/math`），由 `tsgo` 进行完整语法与类型检查；用户以具名导入 `import { sin, PI } from "@tynel/math"` 使用。
2. **Tynel 实现层（后续切片）**：对可移植的算法与高层辅助函数，使用已支持的 Tynel 语法子集实现并随标准库分发。
3. **Native Runtime 层（Native ABI）**：
   - 每个底层操作赋予稳定的逻辑 Native ID（如 `"tynel.math.sin"`），独立于后端具体 Go 包名与辅助函数名；
   - 由独立叶包 `compiler/natives` 登记绑定表（Native ID、参数与返回类型 ID、纯度/副作用标签、支持目标平台），作为唯一真实来源（single source of truth）；
   - NIR 验证器、能力检查、降低器与 `abi` 快照共同依赖该契约，防止「前端放行、NIR 未验证或 bridge 找不到实现」的不一致。

模块解析与构建身份隔离规则：

- **用户文件 vs 标准库**：`project.Root` 继续严格把用户项目源码限制在 `--root` 许可根内的显式相对 `.ts` 文件，不开放 `node_modules` 搜索；`@tynel/*` 仅指向编译器内置的白名单模块，未注册的 `@tynel/*` 仍按源码错误拒绝。
- **构建身份**：虚拟标准库模块不写入磁盘项目文件哈希清单（避免 `verifyFiles` 在用户项目根寻找不存在的 `@tynel/math` 文件），而是以绑定表与内置声明摘要进入编译器及工具链构建身份。

## 4. 工作包

| ID | 工作包 | 依赖 | 交付物 | 主要验收 |
| --- | --- | --- | --- | --- |
| S4.1 | `@tynel/math` 与 Native ABI 基础 | Stage 3；Runtime ABI v1 | `compiler/natives`、`compiler/stdlib`、`@tynel/math` 声明与 Resolve、NIR `OpNative`、IEEE 754 unary/binary 数学原语 | 正向数学与边界用例、Node 数值等价对照、多文件导出 `@tynel/math`、未知模块/类型错误与函数值拒绝用例 |
| S4.2 | `@tynel/text` 基础切片 | S4.1；S2.1 | UTF-16 `slice`、`indexOf`、前缀/后缀判定、空白裁剪等字符串工具 | ASCII / 中文 / emoji / 孤立代理项边界与越界规则验证 |
| S4.3 | `@tynel/process` 与 `@tynel/io` | S4.1–S4.2 | 命令行参数读取、受控退出状态、标准输出/标准错误写入 | 参数读取、退出码传递、I/O 副作用顺序验证 |
| S4.4 | `@tynel/collections` 基础切片 | S4.1–S4.2；数组/泛型演进 | 基于 Tynel 值模型的动态 `List<T>` 与复制语义 `T[]` 集合接口、多态 `OpNative` / `NoInfer<T>` | 分配、扩容、ECMA-262 切片、`GOGC=1` 可见指针压力、Node 22 对照、退出 `6` 边界与类型/能力限制用例 |
| S4.5 | `@tynel/path` 与 `@tynel/fs` | S4.2–S4.3 | POSIX 词法 `@tynel/path`（`15` 项导出）与无异常 `@tynel/fs`（`16` 项导出，扁平 `FsResult<T>` / `FsStatus` 显式错误模型） | POSIX / Node 22 对照、真实目录读写与 `ENOENT`/`EACCES`/`EISDIR`/`ENOTDIR`/`EINVAL` 边界、`GOGC=1` 与 `module.type-import` |
| S4.6 | `@tynel/time` 与标准库发行验收 | S4.1–S4.5 | `@tynel/time`（`5` 常量、`2` 接口、`9` 函数，`EffectClock`）、`tynel-stdlib/1` 与 `tynel dump stdlib`、`release.json` v2 标准库摘要校验与 `examples/stdlib/` | 本地发行/搬移/篡改验证、累计回归，以及提交后干净 worktree 发行包构建与 Stage 4 验收报告 |

工作包顺序是建议，不是承诺；每个工作包须先确定具体规格与验收标准，再开始实现。

## 5. 已落地的 Stage 4 切片

### S4.1：`@tynel/math` 与 Native ABI 基础

> 状态：已实现并验证，详见 [S4.1 实施规格](../specs/s4-01-math-module/spec.md)、[任务清单](../specs/s4-01-math-module/tasks.md) 与 [S4.1 验收记录](../validation/s4-01-math-module.md)。

### S4.2：`@tynel/text` 基础切片

> 状态：已实现并验证，详见 [S4.2 实施规格](../specs/s4-02-text-module/spec.md)、[任务清单](../specs/s4-02-text-module/tasks.md) 与 [S4.2 验收记录](../validation/s4-02-text-module.md)。

### S4.3：`@tynel/process` 与 `@tynel/io`

> 状态：已实现并验证，详见 [S4.3 实施规格](../specs/s4-03-process-io-modules/spec.md)、[任务清单](../specs/s4-03-process-io-modules/tasks.md) 与 [S4.3 验收记录](../validation/s4-03-process-io-modules.md)。

### S4.4：`@tynel/collections` 基础切片

> 状态：已实现并验证，详见 [S4.4 实施规格](../specs/s4-04-collections-module/spec.md)、[任务清单](../specs/s4-04-collections-module/tasks.md) 与 [S4.4 验收记录](../validation/s4-04-collections-module.md)。

### S4.5：`@tynel/path` 与 `@tynel/fs`

> 状态：已实现并验证，详见 [S4.5 实施规格](../specs/s4-05-path-fs-modules/spec.md)、[任务清单](../specs/s4-05-path-fs-modules/tasks.md) 与 [S4.5 验收记录](../validation/s4-05-path-fs-modules.md)。

### S4.6：`@tynel/time` 与标准库发行验收

> 状态：已实现并验证（含干净 worktree 发行构建 `out/clean/s4-06` 与空格/中文搬移验证），详见 [S4.6 实施规格](../specs/s4-06-time-stdlib-release/spec.md)、[任务清单](../specs/s4-06-time-stdlib-release/tasks.md)、[S4.6 验收记录](../validation/s4-06-time-stdlib-release.md) 与 [Stage 4 综合验收报告](../validation/stage-4-stdlib.md)。

选择 `@tynel/math` 作为 Stage 4 首刀的理由：

1. **零新增堆布局与 GC 复杂度**：`@tynel/math` 仅使用已经完整验证的 IEEE 754 binary64 `number`，直接落在既有 Runtime ABI v1 上，无需同时耦合数组扩容、错误返回值模型或 I/O 资源句柄。
2. **打通完整基础设施链路**：能够独立验证 `tsgo` 虚拟声明加载 → `graph` 依赖边过滤 → `modules` / `merge` 跨文件映射 → `capability` 标准库校验 → NIR `OpNative` 验证 → `bridge/go` 原生实现 → 构建身份汇总的全流程。
3. **显式固定 binary64 边界语义**：通过原生封装修正 Go `math` 与 ECMA-262 / JavaScript 数值规则的细微差异（如 `round(-2.5)`、`round(-0.5)`、`pow(1, NaN)`、`pow(±1, ±Infinity)`、`min(+0, -0)` 等）。

## 6. 明确不在本阶段

- npm 包查找、`package.json` 依赖解析与 `node_modules` 搜索；
- 任意 Go 标准库包或第三方 Go 包的直接导入；
- 暴露裸 C FFI 指针、`uintptr` 或绕过 GC 可见性的外部调用；
- 异常（`throw` / `try-catch`）、`async` / `await` 与基于事件循环的 `@tynel/net` 网络调度；
- 动态 `import()` 与模块热加载；
- 多平台交叉发行承诺（本阶段仍以 `darwin/arm64` 为唯一验证目标）。

## 7. 主要风险

- **JavaScript 与 Go 的浮点边界差异**：若把 `OpNative` 直接透传给 Go 标准库 `math.*`，`math.Round(-2.5) === -3` 与 `math.Pow(1, NaN) === 1` 会悄悄偏离 JavaScript binary64 规范；必须在 `bridge/go/support` 逐项核对并补齐包装。
- **单文件宿主与多文件合并双路径分裂**：`tests/source` 直接通过 `consumer` 降低单文件，而命令行对多文件走 `loadGraph` → `merge` → `LowerMerged`。必须确保两条路径对 `@tynel/*` 使用同一套 `stdlib` 与 `natives` 规则，且合并后的字节偏移不会在跨文件常量/调用重映射时发生碰撞。
- **常量与函数级作用域的现有边界冲突**：普通用户模块的顶层 `const` 目前禁止在函数体内部被直接引用（`cap.module-const-in-function`）；若不将 `@tynel/math` 中的纯数学常量（如 `PI`）明确区分为编译期无状态常量，函数体内部将无法使用 `PI`。
- **构建身份遗漏内置声明或宿主过期**：若修改 `.d.ts` 声明或绑定表后未触发前端宿主或编译产物重建，会导致诊断与代码生成不一致；需同步将声明文件纳入宿主源码哈希并将标准库摘要写入构建身份。
