# S6B.10 规格说明：`@tynel/bytes`、`@tynel/fs` 扩展与 `@tynel/crypto`

- 所属阶段：Stage 6B（自举前置——语言完备化与工程级标准库）
- 工作包：`S6B.10`
- 前置基线：`S6B.9`（`897df85`）
- 关联决策：[ADR 0006](../../decisions/0006-bootstrap-readiness-language-and-stdlib.md)、[Stage 6B 实施计划](../../plans/stage-6b.md)

## 1. 目标与边界

1. **新增第 10 个内置标准库模块 `@tynel/bytes`**（`18` 项导出：`2` 类型 + `16` 原生函数）：
   - `BytesResult<T>`：`{ readonly ok: boolean; readonly value: T; readonly error: string; }`，扁平结果返回，零语言异常。
   - `Bytes`：`TypeOnly` 私有 `unique symbol` 品牌接口，全链路作为独立单态指针类型（`*tynelBytes` = `*rtbytes.Buffer`，内部 `data []byte` 完全对 Go GC 可见）；支持 `===`/`!==` 引用身份比较，拒绝 `{}` 伪造（TS2741）、`console.log(b)`（`cap.bad-console-call`）与方法调用（TS2339）。
   - 16 项原生函数：
     - 构造与编解码（5）：`bytesNew(length)`、`bytesFromUtf8(s)`、`bytesToUtf8(b)`、`bytesFromHex(hex)`、`bytesToHex(b)`；
     - 访问、切片、拼接与相等（7）：`bytesLen(b)`、`bytesGet(b, index)`、`bytesSet(b, index, value)`、`bytesSlice(b, start, end)`、`bytesAppend(b, value)`、`bytesConcat(a, b)`、`bytesEqual(a, b)`；
     - 二进制无符号 32 位整数编解码（4）：`bytesReadU32LE(b, offset)`、`bytesWriteU32LE(b, offset, value)`、`bytesReadU32BE(b, offset)`、`bytesWriteU32BE(b, offset, value)`。
2. **零破坏扩展 `@tynel/fs`**（保留原有 `16` 项导出签名不变，新增 `5` 项函数至 `21` 项导出）：
   - `readBytesFile(path: string): FsResult<Bytes>`（沿用 64 MiB 安全上限，失败返回 `ok: false` 与空 `Bytes`）；
   - `writeBytesFile(path: string, data: Bytes): FsStatus`；
   - `realpath(path: string): FsResult<string>`（解析软链接并规范化绝对路径）；
   - `symlinkTarget(path: string): FsResult<string>`（读取符号链接原始目标）；
   - `makeTempDir(dir: string, prefix: string): FsResult<string>`（`dir` 为空串时使用系统默认临时目录，拒绝 NUL 字节）。
   - 注：`copyFile` 已在既有 `@tynel/fs` 契约中实现并保持兼容。
3. **新增第 11 个内置标准库模块 `@tynel/crypto`**（`3` 项原生函数，纯 Go `crypto/sha256`，零 CGO）：
   - `sha256Hex(data: Bytes): string`
   - `sha256StringHex(s: string): string`
   - `sha256Bytes(data: Bytes): Bytes`
4. **ABI 与架构守恒**：
   - `tynel-stdlib/1` 由 `9` 模块扩展至 `11` 模块；
   - `tynel-native-abi/1` 由 `155` 项绑定扩展至 `179` 项（`+16` bytes + `+5` fs + `+3` crypto；`direct=112, object=30, collection=37`）；
   - 零 `any`、零反射、零 `unsafe`、零 `src/runtime` 补丁、零业务 `.go` 源码生成；
   - `runtime/bytes`、`runtime/crypto`、`runtime/fs` 均须通过 `darwin/arm64`、`linux/arm64`、`linux/amd64`、`windows/amd64` 四目标 `CGO_ENABLED=0` 交叉编译。

## 2. 精确语义约定

- **容量与边界**：`MaxBytes = 64 << 20`（64 MiB）。`bytesNew`、`bytesGet`、`bytesSet`、`bytesAppend`、`bytesReadU32*`、`bytesWriteU32*` 对非整数、负数、越界、超出 `[0, 255]` 或 `[0, 0xFFFFFFFF]` 或超过 `MaxBytes` 的参数统一调用 `tynelrt.DataError`（退出状态 `6`）。
- **`bytesSlice(b, start, end)`**：按 ECMA-262 切片规则截断并钳位起止下标，返回独立复制的新 `Bytes`。
- **`bytesToUtf8(b)`**：使用 `utf8.Valid` 严格校验，非法 UTF-8 序列返回 `{ ok: false, value: "", error: "..." }`。
- **`bytesFromHex(hex)`**：仅接受偶数长度 `[0-9a-fA-F]` 字符，非法输入返回 `{ ok: false, value: emptyBytes, error: "..." }`。
- **`bytesEqual(a, b)`**：逐字节内容相等（`nil` 视为空缓冲），区别于 `a === b` 的引用身份相等。
- **`@tynel/fs` 错误处理**：路径为空或含 NUL 返回 `code: "EINVAL"`；不存在、权限、目录、非链接等系统错误均通过 `FsResult`/`FsStatus` 扁平返回，绝不崩溃或退出 `6`。
