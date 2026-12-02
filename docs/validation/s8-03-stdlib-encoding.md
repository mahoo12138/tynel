# 节点 S8.3 验证报告：`@tynel/encoding` 编解码标准库

## 1. 交付摘要

本节点完成第 14 个标准库模块 `@tynel/encoding` 的全链路实现与验证，新增 14 项原生绑定（Native ABI v1 总数由 211 增至 225），零生成业务 Go 源码，零 `any` / `reflect` / `unsafe.Pointer`，全部结果对象与切片对 Go GC 100% 可见：

- **运行时包 `runtime/encoding`**：纯 Go 标准库实现，覆盖 RFC 4648 标准 Base64（`Base64Encode` / `Base64Decode`）、RFC 4648 URL-safe Base64（`Base64UrlEncode` / `Base64UrlDecode`，编码无填充、解码兼容有/无填充）、十六进制（`HexEncode` / `HexDecode`）、UTF-8（`Utf8Encode` / `Utf8Decode`）、RFC 3986 Percent 编解码（`UrlEncodeComponent` / `UrlDecodeComponent`）、`application/x-www-form-urlencoded` 编解码（`UrlEncodeQuery` / `UrlDecodeQuery`）以及保序支持重名键的查询串解析与序列化（`QueryParse` / `QueryStringify`）。
- **编译器契约与声明**：新增 `compiler/stdlib/declarations/encoding.d.ts`（导出 `EncodingResult<T>`、`QueryEntry` 与 14 个函数），在 `compiler/natives` 注册 14 项 `tynel.encoding.*` 绑定，在 `compiler/stdlib` 注册第 14 个模块 `@tynel/encoding`（16 项导出），同步更新 `compiler/docgen` 并刷新 `native-abi-v1.json` 与 `stdlib-v1.json` 快照。
- **后端支持与 Go Fork**：在 `bridge/go/support/support.go` 新增 14 项 `tynelEncoding*` 转发函数；在 Go Fork（`toolchain/go/overlay/cmd/compile/internal/tynel/{natives.go,lower.go,tynel_test.go}`）中新增 6 项直连分派与 8 项对象结果/参数包装器（包含 `query_parse` 的 `EncodingResult<QueryEntry[]>` 构造与 `query_stringify` 的 `QueryEntry[]` 拆解），分派表计数更新为 `direct=123`、`object=47`、`collection=37`、`jsonFactory=6`、`async=12`（合计 225）。

## 2. 验证命令与结果

| 验证项 | 命令 | 结果 |
| --- | --- | --- |
| 运行时单测 | `go test -v -count=1 ./runtime/encoding` | PASS（3/3 用例） |
| 编译器与运行时回归 | `go test -count=1 ./runtime/... ./compiler/...` | PASS（全量通过） |
| Go Fork 构建与单测 | `./bridge/go/build && ./tools/toolchain/build-fork --test-fork` | PASS（9/9 单测，225 项分派无重叠） |
| Go Bridge 回归 | `./bridge/go/check` | PASS（全部 25 项） |
| 端到端与 `GOGC=1` 压测 | `go test -v -count=1 ./tests/source -run TestS83` | PASS（`TestS83StdlibEncodingFullAPI`、`TestS83GCVisibleEncodingStdlib`） |
| 前端桥检查 | `./bridge/tsgo/check` | PASS |
| 四目标静态交叉编译 | `CGO_ENABLED=0 go build ./runtime/...`（`darwin/arm64`、`darwin/amd64`、`linux/amd64`、`linux/arm64`） | PASS（4/4 目标通过） |

## 3. 边界与红线确认

- 非法 Base64（缺填充、含换行、非法字符、非规范尾比特）、非法 Hex（奇数长度、非法字符）、非法 UTF-8 字节序列、截断或非法 `%XX` 转义均返回 `ok: false` 与非空 `error`，不触发进程退出。
- `urlEncodeComponent` / `urlDecodeComponent` 严格遵循 RFC 3986（不将 `+` 视为空格），`urlEncodeQuery` / `urlDecodeQuery` 严格遵循 `application/x-www-form-urlencoded`（空格编码为 `+`）。
- `queryParse` 自动跳过单个前导 `?`，保留重复键与出现顺序；`queryStringify` 按数组顺序输出。
- `TestS83GCVisibleEncodingStdlib` 在 `GOGC=1 GOMAXPROCS=2` 下 40 轮编解码与查询串往返输出稳定为 `80`。
