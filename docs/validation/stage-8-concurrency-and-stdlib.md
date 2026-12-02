# Stage 8 综合验收报告：并发模型与通用生态标准库

> 验收日期：2026-12-02
> 覆盖范围：`S8.0`–`S8.7`（全部 8 个工作包）
> 前置基线：Stage 7（`3a5540d`，NIR schema `5`，12 个内置标准库模块，196 项 Native ABI 绑定）
> 当前基线：NIR schema **`6`**，`tynel-stdlib/1` **16 个内置标准库模块**，`tynel-native-abi/1` **249 项原生绑定**（全部既有 196 项 100% 向后兼容）

## 1. 节点完成总览

| 节点 | 提交 | 核心交付 | 独立验收报告 |
| --- | --- | --- | --- |
| `S8.0` | `9f1a3fd` | Stage 8 实施计划、异步与并发语义 RFC 与 `S8.1` 规格 | — |
| `S8.1` | `eaebfbd` | NIR Schema 6、`Promise<T>`、`async`/`await`（含顶层 `await`、闭包与 `class` 异步方法）、`Promise.{resolve,reject,all,race,allSettled}` 与异常传播（退出码 `8`） | [s8-01-promise-async-await.md](s8-01-promise-async-await.md) |
| `S8.2` | `52547a4` | `@tynel/async` 第 13 标准库模块（15 项原生绑定，合计 211）：`sleep`、`sleepCancellable`、`yieldNow`、`withTimeout`、`CancellationSource`/`CancellationToken`、`Deferred<T>`、`mapConcurrent` | [s8-02-stdlib-async.md](s8-02-stdlib-async.md) |
| `S8.3` | `8c3e869` | `@tynel/encoding` 第 14 标准库模块（14 项原生绑定，合计 225）：Base64（标准/URL-safe）、Hex、UTF-8、RFC 3986 Percent、`x-www-form-urlencoded` Query 与保序 QueryString 解析/序列化 | [s8-03-stdlib-encoding.md](s8-03-stdlib-encoding.md) |
| `S8.4` | `c86e92f` | `@tynel/regex` 第 15 标准库模块（10 项原生绑定，合计 235）：基于 RE2 的线性时间正则引擎（零 ReDoS）、UTF-16 码元偏移映射、捕获组展开替换与有界编译缓存 | [s8-04-stdlib-regex.md](s8-04-stdlib-regex.md) |
| `S8.5` | `ae5b8ba` | `@tynel/net` 第 16 标准库模块基础（9 项异步绑定，合计 244）：`dnsLookup`、`tcpListen`/`tcpAccept`/`tcpListenerClose`、`tcpConnect`、`tlsConnect`、`tcpRead`/`tcpWrite`/`tcpClose` | [s8-05-stdlib-net-core.md](s8-05-stdlib-net-core.md) |
| `S8.6` | `86af0a7` | `@tynel/net` HTTP 扩展（+5 项异步绑定，合计 249，`@tynel/net` 共 25 项导出）：`httpFetch`、`httpGet`、`httpPost`、`httpServe`（异步回调桥接 + 异常 500 兜底）、`httpServerClose` | [s8-06-stdlib-net-http.md](s8-06-stdlib-net-http.md) |
| `S8.7` | 本次提交 | 工具链异步适配（`tynel test` 支持 `export async function test_*(): Promise<void>`、`tynel doc` 支持 `async` 签名与 `Promise<T>`/`Error` 格式化）、文档与综合验收 | 本报告 |

## 2. 架构红线核查

| 红线项 | 核查结果 |
| --- | --- |
| 零生成用户业务 `.go` 源码 | 通过（全部直接降低为 NIR → Go Fork IR） |
| 零内置 JS 引擎 | 通过 |
| `typescript-go` 严格隔离于 `bridge/tsgo` | 通过（`./bridge/tsgo/check` 全绿） |
| 零上游 Go `src/runtime` / `cmd/link` / `cmd/asm` 补丁 | 通过（仅 1 条 `cmd/compile/internal/gc/main.go` 注入补丁 + `cmd/compile/internal/tynel` overlay） |
| 公共语言面不暴露 goroutine / Go channel / `context.Context` | 通过 |
| 零 `any`（运行时业务逻辑）、零 `reflect`、零 `unsafe.Pointer` | 通过 |
| 100% Go GC 可见性（`GOGC=1` 激进压测） | 通过（`S8.1`–`S8.6` 全部包含 `GOGC=1 GOMAXPROCS=2` 压测并通过） |
| 四目标 `CGO_ENABLED=0` 静态交叉编译 `./runtime/...` | 通过（`darwin/arm64`、`darwin/amd64`、`linux/amd64`、`linux/arm64` 4/4 全绿） |

## 3. 全量验证矩阵（S8.7 收口回归）

- **编译器与工具包**：`go test -count=1 ./compiler/... ./internal/...` — PASS
- **Go Fork 单测与 Bridge 回归**：`./tools/toolchain/build-fork --test-fork`（9/9 单测，249 项 Native ABI 分派表无重叠：`direct=124`、`object=56`、`collection=37`、`jsonFactory=6`、`async=12`、`net=14`）与 `./bridge/go/check`（全部 25 项） — PASS
- **前端桥检查**：`./bridge/tsgo/check` — PASS
- **异步工具链回归**：`go test -v -count=1 ./cmd/tynel -run TestNativeTestRunnerAsyncCases`（同步/异步测试混合、异步断言失败退出 7、异步未捕获拒绝退出 8 与故障隔离） — PASS
- **原生与自举试金石回归**：`go test -count=1 ./tests/native ./tests/bootstrap` — PASS
- **端到端标准库实机测试**：`TestS81*`、`TestS82*`、`TestS83*`、`TestS84*`、`TestS85StdlibNetCoreAsync`（本机 loopback DNS/TCP/TLS）、`TestS86StdlibHttpClientAndServer`（本机 loopback 异步 HTTP Server + 6 路并发客户端） — 全部 PASS
- **四目标静态交叉编译**：`GOOS={darwin,linux} GOARCH={arm64,amd64} CGO_ENABLED=0 go build ./runtime/...` — 4/4 PASS

## 4. 下一步建议（Stage 9）

Stage 8 已圆满收口。下一阶段为 **Stage 9：类型系统独立化与 NIR 契约冻结**（建立 Tynel 自有 Semantic Layer 与 Type Checker，将 `bridge/tsgo` 收缩为纯 Parser 与语法诊断提供方，开放高级类型并冻结长期稳定 NIR Schema）。
