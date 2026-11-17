# S4.2 `@tynel/text` 基础切片实施规格

> 状态：已实现并验证
> 依赖：S4.1 `@tynel/math` 与 Native ABI 基础（`51dc1eb`）、S2.1 字符串 UTF-16 表示（`docs/language/semantics/strings.md`）
> 目标小节：[Stage 4 实施计划](../../plans/stage-4.md) S4.2「`@tynel/text` 基础切片」

## 1. 目标

在已验证的 `@tynel/*` 虚拟模块与 `tynel-native-abi/1` 契约基础上，提供第二个标准库模块 `@tynel/text`，以纯函数、UTF-16 code unit 语义与显式定长参数覆盖常用文本切片、查找、判定、裁剪与码元构造操作：

```ts
import {
  slice,
  sliceFrom,
  indexOf,
  startsWith,
  endsWith,
  trim,
  charAt,
  charCodeAt,
  fromCharCode,
  repeat,
} from "@tynel/text";

const raw = "  hello, 世界😀  ";
const cleaned = trim(raw);
console.log(cleaned);
console.log(sliceFrom(cleaned, 7));
console.log(slice(cleaned, 0, 5));
console.log(indexOf(cleaned, "世界"));
console.log(startsWith(cleaned, "hello"));
console.log(endsWith(cleaned, "😀"));
console.log(charCodeAt(fromCharCode(0xd83d), 0));
console.log(repeat("ab", 3));
```

必须满足以下契约：

1. **命名空间与导入边界**：
   - 支持从 `"@tynel/text"` 进行命名导入与重命名导入（如 `import { trim as clean, slice } from "@tynel/text"`），可在模块顶层、普通函数、箭头函数、函数表达式与泛型函数中使用；
   - 支持单文件程序与多文件项目中跨模块组合使用（可与 `@tynel/math` 同时导入同一文件）；
   - 保持语言层原有拒绝边界：字符串下标 `s[0]`、方法调用 `s.slice(0, 1)`、`s.trim()`、模板字符串插值继续按能力检查拒绝，不因新增 `@tynel/text` 放开原型方法。
2. **公开导出清单（共 21 个固定签名纯函数，0 个常量）**：
   - **切片与子串（4 个）**：
     - `slice(s: string, start: number, end: number): string`
     - `sliceFrom(s: string, start: number): string`
     - `substring(s: string, start: number, end: number): string`
     - `substringFrom(s: string, start: number): string`
   - **子串查找与包含（6 个）**：
     - `indexOf(s: string, search: string): number`
     - `indexOfFrom(s: string, search: string, position: number): number`
     - `lastIndexOf(s: string, search: string): number`
     - `lastIndexOfFrom(s: string, search: string, position: number): number`
     - `includes(s: string, search: string): boolean`
     - `includesFrom(s: string, search: string, position: number): boolean`
   - **前后缀判定（4 个）**：
     - `startsWith(s: string, search: string): boolean`
     - `startsWithAt(s: string, search: string, position: number): boolean`
     - `endsWith(s: string, search: string): boolean`
     - `endsWithAt(s: string, search: string, endPosition: number): boolean`
   - **空白裁剪（3 个）**：
     - `trim(s: string): string`
     - `trimStart(s: string): string`
     - `trimEnd(s: string): string`
   - **UTF-16 码元访问、构造与重复（4 个）**：
     - `charAt(s: string, index: number): string`
     - `charCodeAt(s: string, index: number): number`
     - `fromCharCode(code: number): string`
     - `repeat(s: string, count: number): string`
3. **ECMA-262 UTF-16 可观察语义**：
   - 全部位置索引与长度按 **UTF-16 code unit**（`[]uint16`）计算，绝不暴露 Go UTF-8 `len(string)` 或字节下标；
   - `ToIntegerOrInfinity(x)` 对 `NaN` / `±0` 取 `0`，保留 `±Infinity`，其余向零截断；
   - **切片与孤立代理项**：`slice` / `sliceFrom` 支持负下标（相对 `s.length`）并向 `[0, len]` 钳位，`start >= end` 返回 `""`；`substring` / `substringFrom` 将负值与 `NaN` 钳位为 `0`，`start > end` 时交换两端；返回新分配的独立 `[]uint16` 拷贝，不共享底层数组，且切分代理对（如 `slice("😀", 0, 1)`）保留孤立代理项（`length === 1`、`charCodeAt === 0xd83d`，与后半段用 `+` 拼接可还原完整 `"😀"`）；
   - **`lastIndexOfFrom` 的 `NaN` 规则**：遵循 ECMA-262，当 `position` 为 `NaN` 时视为 `+Infinity`（从字符串末尾向前搜索），`indexOfFrom` / `startsWithAt` / `endsWithAt` / `charAt` / `charCodeAt` 则把 `NaN` 视为 `0`；空串 `search` 对 `indexOfFrom("", pos)` 与 `lastIndexOfFrom("", pos)` 分别在 `[0, len]` 区间返回钳位位置；
   - **`trim` / `trimStart` / `trimEnd` 空白集合**：严格遵循 ECMA-262 *WhiteSpace* 与 *LineTerminator*（`\u0009`..`\u000D`、`\u0020`、`\u00A0`、`\u1680`、`\u2000`..`\u200A`、`\u2028`、`\u2029`、`\u202F`、`\u205F`、`\u3000`、`\uFEFF`）；明确**不裁剪** U+0085 NEL 与 U+180E（区别于 Go `unicode.IsSpace`）；
   - **`charAt` / `charCodeAt` / `fromCharCode`**：下标越界时 `charAt` 返回 `""`、`charCodeAt` 返回 `NaN`；`fromCharCode(code)` 按 ECMA-262 `ToUint16` 取低 16 位构造单 code unit 字符串（含 `\0` 与孤立代理项 `0xD800`..`0xDFFF`）；
   - **`repeat(s, count)`**：`NaN` 与 `(-1, 1)` 区间数值截断为 `0` 后返回 `""`；`count < 0` 或 `count === +Infinity` 或结果长度超出上限（如 `> 2^28` code units）在运行时按 Tynel 数据错误写入 stderr 并退出状态 `6`（不触发 Go panic）。

## 2. 非目标

- 不支持 `string.prototype` 方法调用（如 `"abc".slice(0, 1)`）、下标读取 `s[i]` 与模板字符串插值 `${x}`，继续由能力检查拒绝。
- 不支持可变参数或联合返回（如 `split(s, sep): string[]`、`match`、正则表达式）；复合返回留待后续集合与复合 Native ABI 切片。
- 不在本切片实现大小写转换（`toLowerCase` / `toUpperCase`）与 Unicode Normalization / Locale 比较。
- 不把 `@tynel/text` 函数直接作为一等函数值赋值、传参或返回（与 S4.1 一致报 `cap.unsupported-syntax`，如需回调包装可写成箭头函数）。
- 不修改 Runtime ABI v1 与 `tynelString { data *uint16, length int32 }` 内存布局，也不暴露 Go `string` 或 `unicode/utf8`。

## 3. Native ABI 与标准库注册契约

### 3.1 `compiler/natives`

- 保持 `Name = "tynel-native-abi"`、`Version = 1`、`VersionString() = "tynel-native-abi/1"`，不改动已有 22 个 `tynel.math.*` 绑定签名；
- 按统一 ID 命名风格新增 21 个 `"tynel.text.*"` 绑定（`Effect: EffectPure`、`Targets: ["darwin/arm64"]`，类型仅使用 `TypeNumber = 1`、`TypeBool = 2`、`TypeString = 4`）：
  - `tynel.text.slice` (`string, number, number -> string`)
  - `tynel.text.slice_from` (`string, number -> string`)
  - `tynel.text.substring` (`string, number, number -> string`)
  - `tynel.text.substring_from` (`string, number -> string`)
  - `tynel.text.index_of` (`string, string -> number`)
  - `tynel.text.index_of_from` (`string, string, number -> number`)
  - `tynel.text.last_index_of` (`string, string -> number`)
  - `tynel.text.last_index_of_from` (`string, string, number -> number`)
  - `tynel.text.includes` (`string, string -> bool`)
  - `tynel.text.includes_from` (`string, string, number -> bool`)
  - `tynel.text.starts_with` (`string, string -> bool`)
  - `tynel.text.starts_with_at` (`string, string, number -> bool`)
  - `tynel.text.ends_with` (`string, string -> bool`)
  - `tynel.text.ends_with_at` (`string, string, number -> bool`)
  - `tynel.text.trim` (`string -> string`)
  - `tynel.text.trim_start` (`string -> string`)
  - `tynel.text.trim_end` (`string -> string`)
  - `tynel.text.char_at` (`string, number -> string`)
  - `tynel.text.char_code_at` (`string, number -> number`)
  - `tynel.text.from_char_code` (`number -> string`)
  - `tynel.text.repeat` (`string, number -> string`)
- 同步更新 `compiler/natives/testdata/native-abi-v1.json` 黄金快照（总计 `43` 条按 ID 升序排列的绑定）与 `natives_test.go`。

### 3.2 `compiler/stdlib`

- 新增嵌入式声明文件 `compiler/stdlib/declarations/text.d.ts`（`//go:embed`）；
- 在 `compiler/stdlib/stdlib.go` 注册 `"@tynel/text"` 模块：
  - `Specifier`: `"@tynel/text"`
  - `VirtualPath`: `"/__tynel__/stdlib/text.d.ts"`
  - `Exports`: 上述 21 个 `ExportNative` 项，全部关联对应 `"tynel.text.*"` Native ID；
- 重构 `compiler/stdlib/stdlib_test.go` 共享校验辅助函数，对 `@tynel/math` 与 `@tynel/text` 统一核对 `.d.ts` 声明文本、导出清单、`natives` 存在性与类型签名零漂移。

## 4. 编译器前后端联动检查

1. **`bridge/tsgo` 与 `internal/host`**：
   - `consumer` 已按 `stdlib.Modules()` 注入全部注册模块，`internal/host` 已对 `compiler/` 下非测试 `.d.ts` 计算哈希，加入 `text.d.ts` 后会自动触发前端适配器测试与宿主重建。
2. **`compiler/graph`、`modules`、`merge`、`capability`、`lower`、`nir`、`internal/build`**：
   - 均已按注册表通用处理 `TypeNumber` / `TypeBool` / `TypeString`，补充跨模块同时导入 `@tynel/math` 与 `@tynel/text`、以及类型错误 / 非法实参的单元与 CLI 集成测试（不重复分叉逻辑）。
3. **Runtime 支持与 Go Bridge（`bridge/go`）**：
   - 在 `bridge/go/support/support.go` 实现 21 个 `tynelText*` 纯 Go 支持函数，直接操作 `tynelString.units()`（`[]uint16`）并复用 `tynelStringFromUnits`、`tynelDataError` 助手；
   - 在 `bridge/go/gc/tynel_bridge.go` 的 `nativeSupportMap` 中注册全部 21 个 `"tynel.text.*"` 映射（`case "native"` 与 `exprType` 已支持 `typeString` 与 `typeBool`），重编并校验 `./bridge/go/build` 与 `./bridge/go/check`。

## 5. 测试与验收计划

1. **单元测试**：
   - `compiler/natives/natives_test.go`：校验 43 条绑定唯一性、与 `nir.Type*` 对齐及黄金快照一致性；
   - `compiler/stdlib/stdlib_test.go`：校验 `@tynel/math` 与 `@tynel/text` 声明与导出表、Native ID 双向对齐；
   - `compiler/nir/verify_test.go`：覆盖 `OpNative` 对 `TypeString` / `TypeBool` / `TypeNumber` 参数与返回类型的正确放行及错配拒绝（`nir.arg-type`、`nir.result-type`）。
2. **源码到原生与 Node 22 等价对照**：
   - 新增 `tests/source/testdata/text.ts`，覆盖：
     - ASCII、中文、`😀` 组合串的 `slice` / `sliceFrom` / `substring` / `substringFrom`（含负索引、乱序 `start > end`、越界钳位、`NaN`、`±Infinity`）；
     - 切分 `"😀"` 后保留孤立代理项的 `length === 1`、`charCodeAt === 0xd83d` 与前后半段拼接还原 `"😀"`；
     - `fromCharCode` 构造 `\0`、`\u0085`、`\u180e`、孤立代理项与 `ToUint16` 取模；
     - `indexOf` / `indexOfFrom` / `lastIndexOf` / `lastIndexOfFrom`（含 `NaN` 语义差异与空串规则）/ `includes` / `includesFrom`；
     - `startsWith` / `startsWithAt` / `endsWith` / `endsWithAt`（正反向、空串、越界起点/终点）；
     - `trim` / `trimStart` / `trimEnd`（ECMA-262 空白字符 vs 不裁剪 `\u0085` / `\u180e` / 孤立代理项）；
     - `charAt` / `charCodeAt` 边界（负下标、`NaN`、越界）与 `repeat` 合法边界（`0`、空串、`NaN`、`-0.5`）；
     - 实参从左到右副作用求值顺序、重命名导入、同名局部遮蔽、泛型函数与箭头函数包装调用。
   - 更新 `tests/source/source_test.go` 与 `tests/source/reference.json`，在 `runNodeWithStdlib` 中同步挂载 `"@tynel/text"` 的 Node 22 loader 映射，验证逐行数值与文本完全一致。
3. **负向、运行时数据错误与多文件 CLI 用例**：
   - `tests/source/testdata/errors/`：
     - `text-unknown-export.ts`：`import { nope } from "@tynel/text"` → `TS2305`（退出 1）；
     - `text-bad-arg.ts`：`import { slice } from "@tynel/text"; slice(123, 0, 1);` → `TS2345`（退出 1）；
     - `text-function-value.ts`：`import { trim } from "@tynel/text"; const f = trim;` → `cap.unsupported-syntax`（退出 3）；
     - `text-method.ts`：`console.log("abc".slice(0, 1));` → `cap.unknown-callee`（退出 3，方法语法继续拒绝）。
   - `bridge/go/testdata/native-text.nir.json` 纳入 `./bridge/go/check`；
   - `tests/native/native_test.go` / `cmd/tynel/stdlib_test.go`：验证多文件同时导入 `@tynel/text` 与 `@tynel/math` 构建运行、合并重映射，以及 `repeat("x", -1)` / `repeat("x", 1 / 0)` 运行时以退出状态 `6` 退出（不 panic）。

## 6. 验收命令与文档同步

```zsh
# 检查代码格式与空白字符。
gofmt -l compiler internal cmd bridge/go/support bridge/go/gc bridge/tsgo/_adapter bridge/tsgo/consumer tests
git diff --check

# 重建并验证修改版 Go 编译器桥接与前端适配消费者。
./bridge/go/build && ./bridge/go/check
./tools/toolchain/prep --frontend-only && ./bridge/tsgo/check

# 全量串行回归（含单元测试、架构边界检查、原生产物与 Node 对照）。
go test -p 1 -count=1 ./compiler/... ./cmd/... ./internal/... ./tests/...
```

全部通过后再同步更新 [stage-4.md](../../plans/stage-4.md)、[support.md](../../reference/support.md)、[compatibility.md](../../language/compatibility.md)、[capability.md](../../reference/capability.md)、[lowering.md](../../reference/lowering.md)、[strings.md](../../language/semantics/strings.md)、[semantics/README.md](../../language/semantics/README.md)、[README.md](../../../README.md) 及新增 `docs/validation/s4-02-text-module.md`。
