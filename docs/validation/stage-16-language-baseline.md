# Stage 16 综合审计报告：Language Baseline（语言与运行时能力基线重建）

> 审计日期：2026-12-04
> 规划基线：`7c303eaf04d38d483d0307e11c04ed731dc386c9`（Stage 15 收口）
> 实际代码基线：`490f5f7e84ae6c5b281a95399ce8cfbcd7f617f0`（含 Stage 15 收口后提交 `10652de`–`490f5f7`）
> 实施计划：[Stage 16 实施计划](../plans/stage-16.md)
> 产出矩阵：[TypeScript 兼容性与运行时能力矩阵](../language/compatibility.md)
> 验证环境：`darwin/arm64`，Go `go1.27.3`（`.work/toolchain/go1.27.3-bootstrap-darwin-arm64/bin/go`）

## 1. 审计结论总览

本次审计以当前源码、自动化测试与 `./bin/tynel dump` 实时导出为唯一事实来源，完成了 `S16.1`–`S16.4` 全部盘点，核心发现如下：

1. **旧文档严重滞后于真实实现**：`docs/language/compatibility.md`、`docs/reference/support.md` 与 `docs/language/semantics/README.md` 此前仍停留在 Stage 7（NIR schema 5、9–12 个模块）状态，未反映 Stage 8–15 以及 `7c303eaf` 之后新增的 10 个提交。本次已全部对齐至 `490f5f7`。
2. **Stage 17/18 部分高价值能力已提前落地**：在 `7c303eaf` 之后的提交中，仓库已实现并测试验证了条件类型 / `infer` / 映射类型 / Key Remapping / 模板字面量类型 / 递归类型（`ed6c2b0`）、泛型类与方法 / 协议约束 / 可变参数元组（`3ce2728`）、对象/数组/元组 `...rest` 解构与断言函数（`a2ead89`）、类 `get`/`set` 访问器与泛型基类继承（`934e328`）、静态 `[Symbol.iterator]()` 协议与同步生成器 `function*`/`yield`/`yield*`（`490f5f7`）。
3. **Go Runtime 能力暴露缺口清晰**：底层 Go Runtime 已提供 GC、goroutine 调度、channel、`select`、`sync` 同步原语、`sync/atomic`、`time.Timer`/`Ticker`、netpoller 等基础，但 Tynel 公共 API 目前仅覆盖 `Promise`/`async`/`await`、`@tynel/async`（18 项）、`@tynel/net`（25 项）与同步 `@tynel/time`（16 项），尚未系统化暴露 `Task`/`TaskGroup`、`Channel`、`Select`、`Mutex`/`RWMutex`/`WaitGroup`/`Once`/`Semaphore`/`Cond`、`Atomic` 及可取消 `Timer`/`Ticker`。

## 2. 实测基线数据

### 2.1 CLI 与版本契约导出

执行 `./bin/tynel version`、`./bin/tynel dump stdlib`、`./bin/tynel dump natives` 与 `./bin/tynel dump targets` 实测结果：

- **前端基线**：`microsoft/typescript-go` `typescript/v7.0.2`（提交 `2bd066d87f5b`）
- **工具链**：`tynel-toolchain/1`（上游 `go1.27.3`，overlay 模式，零 `src/runtime` 补丁）
- **NIR 契约**：Schema 6（`tynel-nir/6`）
- **标准库**：`tynel-stdlib/1`，共 **16 个 `@tynel/*` 模块**（`async: 18`、`bytes: 18`、`collections: 41`、`crypto: 3`、`encoding: 16`、`fs: 21`、`io: 8`、`json: 17`、`math: 30`、`net: 25`、`path: 15`、`process: 11`、`regex: 13`、`test: 10`、`text: 46`、`time: 16`）
- **Native ABI**：`tynel-native-abi/1`，共 **249 项原生绑定**
- **诊断码体系**：`compiler/capability` 共 **36 个**稳定 `cap.*` 诊断码；`compiler/sema` 共 **24 个**稳定 `sema.*` 诊断码
- **目标平台**：`darwin/arm64`（Tier 1 实机运行验证）；`linux/arm64`、`linux/amd64`、`windows/amd64`（Tier 2 纯 Go `CGO_ENABLED=0` 交叉编译验证）

### 2.2 核心套件回归实测

执行 `.work/toolchain/go1.27.3-bootstrap-darwin-arm64/bin/go test ./compiler/... ./internal/...`：

- 全部 **19 个 `compiler/*` 包**与 **13 个 `internal/*` 包**（含 `compiler/sema`、`compiler/capability`、`compiler/stdlib`、`internal/archtest`、`internal/backend/gofork`、`internal/backend/c99`、`internal/backend/nircheck`、`internal/lsp`、`internal/release`）均 **PASS**（退出码 `0`）。

## 3. 面向 Stage 17–20 的真实缺口清单

基于本次实码审计，下一阶段应直接聚焦真实剩余缺口，避免重复建设已实现能力：

| 后续阶段 | 已提前落地（无需重做，仅需纳入回归与规范收口） | 真实剩余缺口（下一步核心工作） |
| --- | --- | --- |
| **Stage 17**（Type System） | 条件类型 / `infer` / 联合分布、映射类型与 Key Remapping、模板字面量类型与内置字符串变换、递归类型、可变参数元组 | `S17.1` 独立 `KindUnknown` 与 `satisfies`（纯编译期校验）；`S17.2` 类型实例化 memo 缓存与总计算步数预算（替换静默回退）；`S17.5` 复杂泛型回调/重载上下文推导补齐 |
| **Stage 18**（Language） | 泛型类/方法/泛型基类、`get`/`set` 访问器、`...rest` 解构、断言函数、静态 `[Symbol.iterator]()` 与同步生成器 `function*`/`yield`/`yield*` | `S18.1` 私有字段 `#field`；`S18.2` 用户侧 `.d.ts` 与 `declare`；`S18.3` `namespace` 与模块增强；`S18.5` `AsyncIterable`/`for await...of`/`async function*`；`S18.6` `using`/`await using` 接入 `tynelrt.ResourceScope`；`S18.7` `for...in` 与装饰器评估 |
| **Stage 19**（Go Runtime） | `Promise<T>`、`async`/`await`、`@tynel/async` 基础（`sleep`/`withTimeout`/`CancellationSource`/`Deferred`/`mapConcurrent`）、`@tynel/net`、`tynelrt.ResourceScope` | `S19.1` `Task<T>` 与结构化 `TaskGroup`；`S19.2` `Channel<T>`；`S19.3` `Select`；`S19.4` `@tynel/sync`（`Mutex`/`RWMutex`/`WaitGroup`/`Once`/`Semaphore`/`Cond`）；`S19.5` `Atomic` 与 happens-before 内存模型规范；`S19.6` `Timer`/`Ticker` 与运行时统计诊断 API |
| **Stage 20**（Integration） | Go Fork vs C99 `FeatureMatrix` 门禁、Stage 14 工具链基础 | 跨特性组合 Conformance、SEMA/NIR/Runtime 契约终审、Formatter/LSP/Docgen/Debugger/Profiler 对 Stage 17–19 新语法与 API 的全量适配、下一版 Language Specification 冻结 |

## 4. 交付物对齐清单

- 新增 [Stage 16 实施计划](../plans/stage-16.md)
- 重写 [TypeScript 兼容性与运行时能力矩阵](../language/compatibility.md)（v1.0，四维矩阵 + Grammar / Type System / Go Runtime 三大盘点表 + TypeScript 升级回归流程）
- 更新 [LANGUAGE.md](../../LANGUAGE.md)、[ROADMAP.md](../../ROADMAP.md)、[操作支持表](../reference/support.md)、[语义索引](../language/semantics/README.md)
- 产出本审计报告 `docs/validation/stage-16-language-baseline.md`
