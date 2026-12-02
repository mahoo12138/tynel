# Stage 8 实施计划：并发模型与通用生态标准库

> 状态：已收口（2026-12-02）—— `S8.0`–`S8.7` 全部实现、验证并本地提交，详见 [Stage 8 综合验收报告](../validation/stage-8-concurrency-and-stdlib.md)
> 前置：Stage 7 已收口（`3a5540d`，`S7.0`–`S7.7` 全部实现并验证，详见 [Stage 7 综合验收报告](../validation/stage-7-errors-and-syntax.md)）
> 路线图：[ROADMAP.md](../../ROADMAP.md) 阶段 8（架构决策见 [ADR 0007](../decisions/0007-defer-bootstrap-and-language-completeness-roadmap.md)）
> 关联：[语言宪章](../../LANGUAGE.md)、[异步与并发语义 RFC](../language/semantics/async-concurrency.md)、[错误模型 RFC](../language/semantics/errors.md)、[兼容性矩阵](../language/compatibility.md)

## 1. 阶段目标与底线

Stage 8 的目标是确立 Tynel 自己的异步与用户态结构化并发语义，并将 `@tynel/*` 标准库从工程工具集扩展为可编写真实网络服务与通用应用的基础生态，同时严守五条底线：

- **Tynel 自有异步语义，绝不泄漏 Go 并发原语**：提供 `Promise<T>`、`async` / `await`、`Promise.resolve` / `reject` / `all` / `race` / `allSettled` 与受控结构化并发模块 `@tynel/async`；底层复用 Go 调度器，但公共语言面严禁暴露 goroutine、`chan` 或 `context.Context`；
- **异常与异步无缝联动**：`async` 函数体内的 `throw` 自动转为 rejected `Promise<T>`，`await` rejected `Promise<T>` 在调用点重新抛出原始 `Error`（保留 `.ts` 栈回溯），被 Stage 7 `try` / `catch` / `finally` 捕获；未捕获 rejected `Promise` 按退出码 `8` 终止；
- **通用生态标准库零破坏扩充**：在 `tynel-stdlib/1` 既有 12 个模块、196 项 `tynel-native-abi/1` 绑定保持 100% 向后兼容的前提下，向后兼容增补 `@tynel/async`、`@tynel/encoding`、`@tynel/regex` 与 `@tynel/net`（共 16 个内置模块）；
- **工具链同步就绪**：`tynel test` 原生支持 `export async function test_*(): Promise<void>`，`tynel doc` 覆盖 `async` 签名与新增标准库模块，`tynel debug` / `profile` 正确还原异步函数符号；
- **架构红线不退让**：零生成用户业务 `.go` 源码，零内置 JS 引擎，`typescript-go` 继续隔离于 `bridge/tsgo`，零上游 Go `src/runtime` / `cmd/link` / `cmd/asm` 补丁，零 `any` / `reflect` / `unsafe.Pointer`，全部运行时与异步任务保持 100% Go GC 可见（`GOGC=1` 压测通过）及四目标 `CGO_ENABLED=0` 交叉编译通过。

## 2. 当前基线（Stage 7 `3a5540d`）

- **IR 与编译器**：NIR schema `5`（支持 `OpThrow`/`OpTry`、`ClassTable`、`Globals`、`OpClosure`、`TypeTable`），`48` 个全绿 Go 测试包、`9` 项 Go Fork 单测全绿；
- **标准库与运行时**：`tynel-stdlib/1`（`12` 个模块，`196` 项 `tynel-native-abi/1` 绑定），`14` 个 `runtime/...` 包通过四目标 `CGO_ENABLED=0` 编译验证；
- **待解决的 Stage 8 缺口**：
  - `Promise<T>`、`async` 函数/方法/箭头函数与 `await` 表达式尚未开放；
  - 缺少异步定时器、取消令牌与结构化并发抽象（`@tynel/async`）；
  - 缺少通用生态标准库：`@tynel/encoding`、`@tynel/regex`、`@tynel/net`（DNS / TCP / TLS / HTTP Client & Server）。

## 3. 目标架构与版本协议演进

```text
TypeScript 源码（async/await、Promise<T>、@tynel/async、@tynel/encoding、@tynel/regex、@tynel/net）
        │
        ▼
bridge/tsgo/_adapter + compiler/frontend（Facts 扩展 Async 标记、KindPromise、AwaitExpression）
        │
        ▼
compiler/capability + compiler/lower
        ├── Wave A（并发核心）：NIR Schema 6（TypeKind="promise"、Function.Async、OpAwait、Promise 组合原语）
        └── Wave B（通用生态）：@tynel/async、@tynel/encoding、@tynel/regex、@tynel/net 原生绑定
        ▼
NIR Schema 6（保留 v1–v5 → v6 自动迁移 + 严格 Verify 不变量）
        │
        ▼
toolchain/go/overlay/cmd/compile/internal/tynel + runtime/{tynelrt,asyncrt,encoding,regex,net}
        （强类型 GC 可见 Promise<T> + 零 src/runtime 补丁 + 四目标 CGO_ENABLED=0）
```

| 维度 | Stage 7 基线（`3a5540d`） | Stage 8 变更（计划中） |
| --- | --- | --- |
| NIR Schema Version | schema `5` | 演进至 schema **`6`**（`compiler/nir/legacy.go` 支持 v1–v5 → v6 自动迁移） |
| Runtime ABI Version | `tynel-runtime-abi/1` | 保持主版本 `1`，增补 `Promise<T>` 引用布局记录 |
| Standard Library Version | `tynel-stdlib/1`（12 模块） | 保持主版本 `1` 向后兼容增补至 **16 模块**（新增 `async`/`encoding`/`regex`/`net`） |
| Native ABI Version | `tynel-native-abi/1`（196 项） | 保持既有 `196` 项零破坏，向后兼容增补新标准库原生绑定 |
| Toolchain Version | `tynel-toolchain/1` | 保持 `1`，扩展 Go Fork `Promise<T>` 与 `async`/`await` 降低，继续保持 `0` 条 `src/runtime` 补丁 |

## 4. 完整工作包分解（`S8.0`–`S8.7`）

| ID | 波次 | 工作包名称 | 直接依赖 | 核心交付物 |
| --- | --- | --- | --- | --- |
| `S8.0` | 准备 | Stage 8 实施计划、异步与并发 RFC 及 `S8.1` 规格 | Stage 7（`3a5540d`） | 本计划、[异步与并发 RFC](../language/semantics/async-concurrency.md)、[S8.1 规格](../specs/s8-01-promise-async-await/spec.md) |
| `S8.1` | Wave A | NIR Schema 6、`Promise<T>`、`async` 函数与 `await` | `S8.0` | NIR v6（`promise` 类型、`Function.Async`、`OpAwait`）、`runtime/tynelrt` `Promise`、`async`/`await`、`Promise.resolve`/`reject`/`all`/`race`/`allSettled` |
| `S8.2` | Wave A | `@tynel/async` 结构化并发与异步定时/取消 | `S8.1` | `@tynel/async` 模块（`sleep`、`withTimeout`、`CancellationSource`/`CancellationToken`、`yieldNow`、`allLimited`）、任务取消与 `GOGC=1` 压测 |
| `S8.3` | Wave B | `@tynel/encoding` 编解码标准库 | `S8.1` | Base64（标准/URL-safe）、Hex、URL/Percent 编解码、QueryString 与 UTF-8 编解码 |
| `S8.4` | Wave B | `@tynel/regex` 线性时间正则引擎 | `S8.1` | 不变品牌 `Regex`、`regexCompile`/`Test`/`Find`/`FindAll`/`Captures`/`Replace`/`ReplaceAll`/`Split`（零 ReDoS） |
| `S8.5` | Wave B | `@tynel/net` 基础：异步 DNS、TCP 与 TLS | `S8.2` | 异步 `dnsLookup`、`tcpConnect`/`tcpListen`/`tcpAccept`/`tcpRead`/`tcpWrite`/`tcpClose` 与 `tlsConnect`（`CGO_ENABLED=0` 四目标编译） |
| `S8.6` | Wave B | `@tynel/net` HTTP Client 与异步 HTTP Server | `S8.5` | `httpFetch`/`httpGet`/`httpPost` 与异步 `httpListen`/`httpServe`（本机 loopback 并发请求实测） |
| `S8.7` | 综合收口 | 工具链异步适配与 Stage 8 综合验收 | `S8.1`–`S8.6` | `tynel test` 异步用例、`doc`/`debug`/`profile` 适配、文档与黄金快照刷新、`docs/validation/stage-8-concurrency-and-stdlib.md` |

## 5. 明确不在本阶段

- 不脱离 `typescript-go` Checker（自有 Semantic Layer 与 Type Checker 归属 Stage 9）；
- 不实现 `for await...of`、异步生成器（`async function*`）或通用 `Symbol.asyncIterator`（留待后续评估）；
- 不实现原始 `new Promise((resolve, reject) => ...)` 回调构造器中无类型擦除的动态 `thenable` 链（优先使用 `async`/`await`、`Promise.resolve`/`reject`/`all`/`race`/`allSettled` 与 `@tynel/async`）；
- 不将 Tier 2 目标在无实机运行证据时标为 `supported`（实机验证晋升 Tier 1 归属 Stage 10）；
- 不修改上游 Go `src/runtime`、`cmd/link` 或 `cmd/asm`；
- 本阶段**不启动编译器自举**（自举暂缓至 Stage 11）。
