# 节点 S8.6 验证报告：`@tynel/net` HTTP Client 与异步 HTTP Server

## 1. 交付摘要

本节点在 `@tynel/net` 中补齐异步 HTTP Client 与异步 HTTP Server 能力，新增 5 项异步原生绑定（Native ABI v1 总数由 244 增至 249，`@tynel/net` 总导出数增至 25），零生成业务 Go 源码，零 `any` / `reflect` / `unsafe.Pointer`，支持四目标 `CGO_ENABLED=0` 静态交叉编译与 `GOGC=1` 激进 GC 压测：

- **运行时包 `runtime/net/http.go`**：纯 Go 标准库 `net/http` 实现，提供 `HttpFetch`、`HttpGet`、`HttpPost`（支持自定义方法、请求头、正文、超时及 64 MiB 响应体保护上限，响应头按名称规范排序返回）以及 `HttpServe`、`HttpServerClose`（基于 `net/http.Server` 并发调度强类型异步处理器回调，带 `recover()` 异常安全兜底返回 `500 Internal Server Error` 与优雅 `Shutdown`）。
- **编译器契约与声明**：扩展 `compiler/stdlib/declarations/net.d.ts`（新增 `HttpHeader`、`HttpRequestOptions`、`HttpResponse`、`HttpServerRequest`、`HttpServerResponse`、`HttpServer` 与 5 个异步函数），在 `compiler/natives` 注册 5 项 `tynel.net.http_*` 绑定，在 `compiler/stdlib` 将 `@tynel/net` 导出增至 25 项，同步更新 `compiler/docgen` 并刷新 `native-abi-v1.json` 与 `stdlib-v1.json` 快照。
- **后端支持与 Go Fork**：在 `bridge/go/support/support.go` 新增 5 项 `tynelNetHttp*` 转发函数；在 Go Fork `toolchain/go/overlay/cmd/compile/internal/tynel/{net.go,lower.go,tynel_test.go}` 中扩展 `netAsyncSupportMap` 与 `netAsyncHelper`，为 `http_serve` 生成嵌套强类型回调闭包（构造 `HttpServerRequest`、调用用户 `async handler`、`tynelPromiseAwait` 解包 `HttpServerResponse` 并展平头部），分派表计数更新为 `direct=124`、`object=56`、`collection=37`、`jsonFactory=6`、`async=12`、`net=14`（合计 249）。

## 2. 验证命令与结果

| 验证项 | 命令 | 结果 |
| --- | --- | --- |
| 运行时单测（DNS/TCP/TLS/HTTP） | `go test -v -count=1 ./runtime/net` | PASS（4/4 用例，含 `TestHttpServeAndClientConcurrent` 8 路并发） |
| 编译器单测与快照校验 | `go test -count=1 ./compiler/...` | PASS（19/19 包通过） |
| Go Fork 构建与单测 | `./bridge/go/build && ./tools/toolchain/build-fork --test-fork` | PASS（9/9 单测，249 项分派无重叠） |
| Go Bridge 回归 | `./bridge/go/check` | PASS（全部 25 项） |
| 端到端异步 HTTP 与 `GOGC=1` 压测 | `go test -v -count=1 ./tests/source -run TestS86` | PASS（`TestS86StdlibHttpClientAndServer`） |
| 四目标静态交叉编译 | `CGO_ENABLED=0 go build ./runtime/...`（`darwin/arm64`、`darwin/amd64`、`linux/amd64`、`linux/arm64`） | PASS（4/4 目标通过） |

## 3. 边界与红线确认

- 本机 loopback 上由 TypeScript `httpServe` 启动异步 HTTP Server，服务端 `async handleRequest` 内调用 `await sleep(5)`、解析路径/查询串/正文、返回自定义响应头，客户端通过 `httpGet`、`httpPost`、`httpFetch(PUT)` 与 6 路并发 `Promise.all` 请求全部准确通过。
- 处理器内主动 `throw new Error("handler-boom")` 被服务端安全兜底返回 HTTP `500`，进程与服务器保持健康并正常完成 `httpServerClose` 优雅关闭。
- 全程在 `GOGC=1 GOMAXPROCS=2` 激进 GC 压力下通过，零崩溃、零句柄泄漏。
