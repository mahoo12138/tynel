# S8.3 规格：`@tynel/encoding` 编解码标准库

> 阶段：Stage 8（`S8.3`）
> 依赖：`S8.2`（`52547a4`）

## 1. 目标

在 `tynel-stdlib/1` 下向后兼容增补第 14 个内置标准库模块 `@tynel/encoding`，提供纯 Go、零 CGO、显式结果编码的 Base64（标准/URL-safe）、Hex、UTF-8、URL/Percent（RFC 3986 与 `x-www-form-urlencoded`）以及 QueryString 编解码原语。

## 2. 公共 TypeScript API（`@tynel/encoding`）

- **类型导出（2 项）**：
  - `EncodingResult<T>`：`{ readonly ok: boolean; readonly value: T; readonly error: string }`；
  - `QueryEntry`：`{ readonly key: string; readonly value: string }`。
- **函数导出（14 项 Native ABI 绑定）**：
  1. `base64Encode(data: Bytes): string`：RFC 4648 标准 Base64 编码（含 `=` 填充）；
  2. `base64Decode(text: string): EncodingResult<Bytes>`：严格标准 Base64 解码；
  3. `base64UrlEncode(data: Bytes): string`：RFC 4648 URL-safe 无填充 Base64 编码；
  4. `base64UrlDecode(text: string): EncodingResult<Bytes>`：严格 URL-safe Base64 解码（兼容有无 `=` 填充）；
  5. `hexEncode(data: Bytes): string`：小写十六进制编码；
  6. `hexDecode(text: string): EncodingResult<Bytes>`：严格偶数长度十六进制解码；
  7. `utf8Encode(text: string): Bytes`：将 UTF-16 字符串编码为 UTF-8 `Bytes`；
  8. `utf8Decode(data: Bytes): EncodingResult<string>`：严格 UTF-8 解码为字符串（非法字节序列返回 `ok=false`）；
  9. `urlEncodeComponent(text: string): string`：按 RFC 3986 保留 unreserved 字符（`A-Za-z0-9-_.~`），其余按 UTF-8 字节编码为大写 `%XX`；
  10. `urlDecodeComponent(text: string): EncodingResult<string>`：严格解码 `%XX`（不将 `+` 视为空格，非法转义或非法 UTF-8 返回 `ok=false`）；
  11. `urlEncodeQuery(text: string): string`：按 `application/x-www-form-urlencoded` 编码查询参数分量；
  12. `urlDecodeQuery(text: string): EncodingResult<string>`：按 `application/x-www-form-urlencoded` 严格解码（`+` 解为空格）；
  13. `queryParse(query: string): EncodingResult<QueryEntry[]>`：解析查询字符串（自动跳过可选前导 `?`，按出现顺序保留全部键值对含重复键）；
  14. `queryStringify(entries: QueryEntry[]): string`：按出现顺序将 `QueryEntry[]` 编码为 `application/x-www-form-urlencoded` 查询串。

## 3. 验收标准

1. `runtime/encoding` 单元测试覆盖全部 14 项原语（含多字节 Unicode / Emoji、空输入、非法填充/非法字符/非法 UTF-8 与重复键保序）；
2. `compiler/natives`（225 项）、`compiler/stdlib`（14 模块）与 `compiler/docgen` 单测通过且契约快照同步；
3. Go Fork 单测、`./bridge/go/check` 与 `./bridge/tsgo/check` 全绿；
4. `tests/source/stdlib_encoding_test.go` 覆盖全部 14 项 API 与 `GOGC=1` 压测，四目标 `CGO_ENABLED=0` 编译通过。
