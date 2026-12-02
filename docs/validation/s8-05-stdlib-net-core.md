# 节点 S8.5 验证报告：`@tynel/net` 基础（异步 DNS、TCP 与 TLS）

## 1. 交付摘要

本节点完成第 16 个标准库模块 `@tynel/net` 的底层异步网络能力（DNS、TCP 与 TLS），新增 9 项异步原生绑定（Native ABI v1 总数由 235 增至 244），零生成业务 Go 源码，零 `any` / `reflect` / `unsafe.Pointer`，支持四目标 `CGO_ENABLED=0` 静态交叉编译与 `GOGC=1` GC 压测：

- **运行时包 `runtime/net`**：纯 Go 标准库实现（`net`、`crypto/tls`、`context`、`sync/atomic`），提供并发安全句柄表（`TcpListener`、`TcpConn`）与 9 项底层网络操作：`DnsLookup`、`TcpListen`、`TcpAccept`、`TcpListenerClose`、`TcpConnect`、`TlsConnect`（返回统一 `TcpConn` 句柄，直接复用 `TcpRead`/`TcpWrite`/`TcpClose`）、`TcpRead`（上限 16 MiB，显式区分 `eof` 与错误）、`TcpWrite`、`TcpClose`（幂等释放句柄）。
- **编译器契约与声明**：新增 `compiler/stdlib/declarations/net.d.ts`（导出 `TcpListener`、`TcpConn`、`NetResult<T>`、`NetStatus`、`NetReadResult` 与 9 个返回 `Promise<...>` 的异步函数，共 14 项导出），在 `compiler/natives` 注册 9 项 `tynel.net.*` 绑定，在 `compiler/stdlib` 注册第 16 个模块 `@tynel/net`，同步更新 `compiler/docgen` 并刷新 `native-abi-v1.json` 与 `stdlib-v1.json` 快照。
- **后端支持与 Go Fork**：在 `bridge/go/support/support.go` 新增 9 项 `tynelNet*` 转发函数；在 Go Fork 中新增 `toolchain/go/overlay/cmd/compile/internal/tynel/net.go`（`netAsyncSupportMap` + `netAsyncHelper`，通过 `tynelPromiseGo` 在异步任务闭包内驱动 Go netpoller 并构造强类型 NIR 结果对象），登记至 `toolchain/go/patches/manifest.json` 并刷新 `tools/toolchain/go.lock.json` 补丁集摘要，分派表计数更新为 `direct=124`、`object=56`、`collection=37`、`jsonFactory=6`、`async=12`、`net=9`（合计 244）。

## 2. 验证命令与结果

| 验证项 | 命令 | 结果 |
| --- | --- | --- |
| 运行时单测（loopback DNS/TCP/TLS） | `go test -v -count=1 ./runtime/net` | PASS（3/3 用例：`TestDnsLookupLocalhost`、`TestTcpLoopbackEcho`、`TestTlsLoopbackHandshake`） |
| 编译器单测与快照校验 | `go test -count=1 ./compiler/...` | PASS（19/19 包通过） |
| Go Fork 构建与单测 | `./bridge/go/build && ./tools/toolchain/build-fork --test-fork` | PASS（9/9 单测，244 项分派无重叠） |
| Go Bridge 回归 | `./bridge/go/check` | PASS（全部 25 项） |
| 端到端并发 TCP/TLS 与 `GOGC=1` 压测 | `go test -v -count=1 ./tests/source -run "TestS85\|TestGCVisibleJson"` | PASS（`TestS85StdlibNetCoreAsync`、`TestGCVisibleJson`） |
| 四目标静态交叉编译 | `CGO_ENABLED=0 go build ./runtime/...`（`darwin/arm64`、`darwin/amd64`、`linux/amd64`、`linux/arm64`） | PASS（4/4 目标通过） |

## 3. 边界与红线确认

- 同进程内通过 `Promise.all` 并发运行异步 TCP 服务端（`tcpListen` / `tcpAccept` / `tcpRead` / `tcpWrite` / `tcpClose`）与客户端（`tcpConnect` / `tcpWrite` / `tcpRead` / EOF 检测 / `tcpClose`），在 `GOGC=1 GOMAXPROCS=2` 激进 GC 下稳定无死锁、无悬垂指针。
- `tlsConnect` 成功完成本机自签名 ECDSA P-256 TLS 1.2+ 握手并复用 `tcpWrite`/`tcpRead`/`tcpClose` 完成加密往返通信。
- 零上游 Go `src/runtime` / `cmd/link` / `cmd/asm` 补丁，纯 `CGO_ENABLED=0` 静态交叉编译四目标全绿。
