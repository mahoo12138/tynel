# S6B.9 规格：`@tynel/text` 工程化与 UTF-8 桥接

- 状态：实施中（2026-11-30）
- 依据：[ADR 0006](../../decisions/0006-bootstrap-readiness-language-and-stdlib.md)、[Stage 6B 实施计划](../../plans/stage-6b.md)

## 1. 目标与非破坏原则

在保持既有 `@tynel/text` 21 个定长切片/查找函数签名与行为零破坏的前提下，将 `@tynel/text` 扩充为可支撑编译器核心与工程文本处理的标准库模块（`tynel-stdlib/1`，`tynel-native-abi/1` 从 132 增至 155 项绑定）：

1. **数值/布尔与文本互转（4）**：`formatNumber`、`formatBool`、`parseNumber`、`parseIntRadix`。
2. **工程级字符串算法（9）**：`split`、`splitN`、`join`、`replace`、`replaceAll`、`toLowerCase`、`toUpperCase`、`padStart`、`padEnd`。
3. **不变品牌可变构造器 `StringBuilder`（7）**：`sbNew`、`sbWithCapacity`、`sbAppend`、`sbAppendChar`、`sbLen`、`sbClear`、`sbToString`。
4. **UTF-8 / UTF-16 码元桥接（3）**：`utf8ByteLen`、`utf8OffsetToUtf16`、`utf16OffsetToUtf8`。

## 2. 关键语义契约

### 2.1 `TextResult<T>` 与无异常错误处理
- `export interface TextResult<T> { readonly ok: boolean; readonly value: T; readonly error: string; }`
- `parseNumber`、`parseIntRadix`、`utf8OffsetToUtf16`、`utf16OffsetToUtf8` 对非法输入返回 `{ ok: false, value: 0, error: "..." }`，绝不抛出语言异常或崩溃。
- `sbWithCapacity` 收到负数/非整数/超限容量、`splitN` 收到负数/非整数 `limit` 按数据错误退出状态 `6`。

### 2.2 数值格式化与解析
- `formatNumber(n)` 遵循 ECMA-262 `Number::toString`（`-0` 输出 `"0"`，`NaN` 输出 `"NaN"`，`±Infinity` 输出 `"Infinity"`/`"-Infinity"`，复用 `tynelrt.NumberToString`）。
- `formatBool(b)` 返回 `"true"` 或 `"false"`。
- `parseNumber(s)` 先按 ECMA-262 空白裁剪；空串失败；支持有限十进制数（含科学计数法、`+`/`-`）与 `Infinity`/`+Infinity`/`-Infinity`；拒绝 `NaN`、十六进制、下划线或尾随垃圾字符。
- `parseIntRadix(s, radix)` 要求 `radix` 为 `[2, 36]` 整数；先按 ECMA-262 空白裁剪；支持可选 `+`/`-` 号（`radix === 16` 时允许可选 `0x`/`0X` 前缀）；拒绝任何非法字符或尾随垃圾；结果溢出 IEEE 754 安全整数范围或无法表示时返回 `ok: false`。

### 2.3 字符串算法
- `split(s, sep)` / `splitN(s, sep, limit)`：当 `sep === ""` 时按 UTF-16 code unit 逐个拆分（空串拆为 `[]`）；否则按字面子串非重叠拆分；`splitN` 限制最多返回 `limit` 段（`limit === 0` 返回 `[]`）。
- `join(parts, sep)`：按 UTF-16 code unit 精确拼接。
- `replace(s, search, replacement)` / `replaceAll(s, search, replacement)`：纯字面替换（不解释 `$&` / `$1` 等正则替换模式）；`search === ""` 时 `replace` 在开头插入，`replaceAll` 在每个 code unit 间隙与首尾插入。
- `toLowerCase` / `toUpperCase`：完整 Unicode 大小写映射，保持孤立 UTF-16 代理项不变。
- `padStart` / `padEnd`：严格按 ECMA-262 UTF-16 code unit 长度补齐。

### 2.4 `StringBuilder` 与 GC 可见性
- `StringBuilder` 为 `TypeOnly` 不变名义品牌类型（`unique symbol`），用户不可用 `{}` 伪造（TS2741），不可直接 `console.log(sb)`（`cap.bad-console-call`），不可使用成员方法语法（TS2339），支持 `===` / `!==` 引用身份比较。
- 运行时对应 `runtime/text.Builder`（内部 `units []uint16`），以普通 Go 指针 `*tynelStringBuilder` 传递，完全对 Go GC 可见，零 `any`、零反射、零 `unsafe`；`sbToString` 返回独立拷贝。

### 2.5 UTF-8 / UTF-16 偏移互转
- `utf8ByteLen(s)` 返回将 `s` 按 UTF-8 编码（合法代理对 4 字节、孤立代理项按 U+FFFD 计 3 字节）的精确字节数。
- `utf8OffsetToUtf16(s, byteOffset)` 与 `utf16OffsetToUtf8(s, utf16Offset)` 验证偏移为非负整数且落在有效码点边界（禁止切分多字节 UTF-8 序列或 UTF-16 代理对），非法偏移返回 `ok: false`。

## 3. 验收标准
- `compiler/`、`internal/`、`runtime/`、`cmd/`、`tests/` 全量测试通过。
- `runtime/text` 四目标 `CGO_ENABLED=0` 交叉编译通过。
- Go Fork 重编及 `--test-fork` 全绿（155 项绑定分派校验通过）。
- 新增端到端正用例 `text-engineering.ts`、`GOGC=1 GOMAXPROCS=1` 压测 `gc-visible-text-engineering.ts` 及负向用例（伪造 `StringBuilder`、打印 `StringBuilder`、方法调用 `s.split()`）。
