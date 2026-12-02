# S8.5 规格说明：`@tynel/net` 基础（异步 DNS、TCP 与 TLS）

## 1. 目标与边界

本节点新增第 16 个内置标准库模块 `@tynel/net` 的底层异步网络原语（DNS、TCP 与 TLS），为 S8.6 的 HTTP Client 与 HTTP Server 奠定基础。

- 新增 9 项 `tynel.net.*` 异步原生绑定（`tynel-native-abi/1` 总数由 235 增至 244）；
- 所有网络 I/O 函数均返回 `Promise<...>`，底层运行于 Go netpoller，在 TypeScript 侧通过 `async`/`await` 与 `Promise.all` 实现真正的非阻塞并发；
- 全部句柄（`TcpListener`、`TcpConn`）通过不可变对象封装安全整数 ID 与地址元数据，关闭后立即从运行时并发安全句柄表中移除以释放文件描述符，100% Go GC 可见，零 `unsafe.Pointer`；
- 全部运行时实现使用纯 Go 标准库，支持 `CGO_ENABLED=0` 四目标（`darwin/arm64`、`darwin/amd64`、`linux/amd64`、`linux/arm64`）静态交叉编译。

## 2. 导出 API 契约

| 函数 | Native ID | 说明 |
| --- | --- | --- |
| `dnsLookup(host)` | `tynel.net.dns_lookup` | 异步解析主机名为 IP 地址数组，返回 `Promise<NetResult<string[]>>` |
| `tcpListen(addr)` | `tynel.net.tcp_listen` | 异步监听 TCP 地址（支持 `:0` 随机端口），返回 `Promise<NetResult<TcpListener>>` |
| `tcpAccept(listener)` | `tynel.net.tcp_accept` | 异步接受入站 TCP 连接，返回 `Promise<NetResult<TcpConn>>` |
| `tcpListenerClose(listener)` | `tynel.net.tcp_listener_close` | 异步关闭 TCP 监听器并释放句柄，返回 `Promise<NetStatus>` |
| `tcpConnect(addr, timeoutMs)` | `tynel.net.tcp_connect` | 异步建立 TCP 出站连接（带超时），返回 `Promise<NetResult<TcpConn>>` |
| `tlsConnect(addr, serverName, insecureSkipVerify, timeoutMs)` | `tynel.net.tls_connect` | 异步建立 TLS 连接并返回统一 `TcpConn` 句柄 |
| `tcpRead(conn, maxBytes)` | `tynel.net.tcp_read` | 异步读取最多 `maxBytes` 字节（区分 EOF 与错误），返回 `Promise<NetReadResult>` |
| `tcpWrite(conn, data)` | `tynel.net.tcp_write` | 异步写入 `Bytes` 全部字节并返回写入长度 `Promise<NetResult<number>>` |
| `tcpClose(conn)` | `tynel.net.tcp_close` | 异步幂等关闭连接并释放句柄，返回 `Promise<NetStatus>` |
