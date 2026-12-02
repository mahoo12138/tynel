# S8.6 规格说明：`@tynel/net` HTTP Client 与异步 HTTP Server

## 1. 目标与边界

本节点在 `@tynel/net` 中补充异步 HTTP Client 与异步 HTTP Server 原语，使 Tynel 程序能够直接编写高并发的 HTTP 客户端与服务端应用。

- 新增 5 项 `tynel.net.http_*` 异步原生绑定（`tynel-native-abi/1` 总数由 244 增至 249，`@tynel/net` 总导出数增至 25）；
- HTTP Client（`httpFetch`、`httpGet`、`httpPost`）基于 Go `net/http.Client`，支持自定义方法、请求头、请求体与超时控制，返回有序响应头（按名称规范排序）与完整响应体（上限 64 MiB）；
- HTTP Server（`httpServe`、`httpServerClose`）基于 Go `net/http.Server`，对每个入站请求并发调度 TypeScript `async (req: HttpServerRequest) => Promise<HttpServerResponse>` 处理器；处理器未捕获异常由服务端安全兜底返回 `500 Internal Server Error`；
- 全量实现保持零 `any`、零 `reflect`、零 `unsafe.Pointer`，100% Go GC 可见，支持 `CGO_ENABLED=0` 四目标静态交叉编译。

## 2. 新增导出 API 契约

| 函数 | Native ID | 说明 |
| --- | --- | --- |
| `httpFetch(options)` | `tynel.net.http_fetch` | 异步发送自定义 HTTP 请求（方法、URL、请求头、请求体、超时） |
| `httpGet(url, timeoutMs)` | `tynel.net.http_get` | 异步发送 HTTP GET 请求 |
| `httpPost(url, contentType, body, timeoutMs)` | `tynel.net.http_post` | 异步发送 HTTP POST 请求 |
| `httpServe(addr, handler)` | `tynel.net.http_serve` | 启动异步 HTTP Server 并返回 `Promise<NetResult<HttpServer>>` |
| `httpServerClose(server)` | `tynel.net.http_server_close` | 异步优雅关闭 HTTP Server 并释放句柄 |
