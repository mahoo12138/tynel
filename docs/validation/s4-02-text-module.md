# S4.2 验收：`@tynel/text` 基础切片

> 验证日期：2026-11-17（本地实际运行时间，不是 Git 提交时间）
> 目标：darwin/arm64
> 关联：[Stage 4 计划](../plans/stage-4.md)、[S4.2 实施规格](../specs/s4-02-text-module/spec.md)、[S4.2 任务清单](../specs/s4-02-text-module/tasks.md)、[字符串语义](../language/semantics/strings.md)、[兼容性矩阵](../language/compatibility.md)

## 1. 范围

本轮实现并验证：

- `compiler/natives`：保持 `tynel-native-abi/1` 与 22 项 `tynel.math.*` 绑定不变，新增 21 项 `"tynel.text.*"` 纯文本绑定（共 43 项），同步更新 `compiler/natives/testdata/native-abi-v1.json` 黄金快照；
- `compiler/stdlib`：新增嵌入式声明 `compiler/stdlib/declarations/text.d.ts` 与 `"@tynel/text"` 模块注册，在 `stdlib_test.go` 用统一双向校验函数同时核对 `@tynel/math` 与 `@tynel/text` 导出表、声明文本及 `natives` 签名对齐；
- `compiler/nir/verify_test.go`：补充 `OpNative` 对 `TypeString` 与 `TypeBool` 参数/返回类型的合法放行与错配拒绝用例；
- `bridge/go/support` 与 `bridge/go/gc`：实现 21 个 `tynelText*` 纯 Go 支持函数并接入 `nativeSupportMap`；全部按 UTF-16 `[]uint16` 操作并分配独立切片拷贝，保留孤立代理项与 ECMA-262 `lastIndexOf(..., NaN)` / 空白集 / `repeat` 规则；
- 正反向测试、Node 22 对照与多文件 CLI：新增 `tests/source/testdata/text.ts`、`4` 个 `errors/text-*.ts` 负向用例、Node 22 `"@tynel/text"` ESM hook、多文件 `@tynel/math + @tynel/text` 融合回归以及 `repeat` 负次数/无穷大运行时退出 `6` 测试。

## 2. Native ABI 与 NIR 形状

```zsh
# 查看 Native ABI 快照条目总数与文本绑定（期望 43 条绑定）。
go run ./cmd/tynel dump natives | grep -c '"id": "tynel\.'

# 导出 text.ts 经过验证的 NIR。
go run ./cmd/tynel dump nir tests/source/testdata/text.ts
```

`slice(sample, 1, 5)` 在 NIR 中的节选（省略具体工作区路径前缀）：

```json
{
  "op": "print",
  "value": {
    "op": "native",
    "function": "tynel.text.slice",
    "args": [
      { "op": "local", "name": "sample" },
      { "op": "number", "bits": "0x3ff0000000000000" },
      { "op": "number", "bits": "0x4014000000000000" }
    ],
    "type": 4
  }
}
```

## 3. 原生执行、Bridge 夹具与 Node 22 等价对照

```zsh
# 运行 text.ts 正向用例（UTF-16 切片、孤立代理项、空白集合、求值顺序与泛型/箭头组合）。
go run ./cmd/tynel run tests/source/testdata/text.ts

# 验证独立手工 NIR 原生夹具 native-text.nir.json。
./bridge/go/build && ./bridge/go/check

# 验证与 Node v22.14.0 的逐字节一致对照。
go test ./tests/source -run 'TestPrograms/text$|TestNodeReference/text$' -v
```

`tests/source/testdata/text.ts` 验证覆盖：

- `slice` / `sliceFrom`：`"a😀世界z"` 切片（`"😀世界"`、`"世界z"`、负下标 `"世界"`、交叉范围 `""`、`[-Inf, +Inf]` 全串、`NaN -> 0`）；
- 孤立代理项保留：切分 `"😀"` 得到 `hi`（`length === 1`、`charCodeAt === 55357`）与 `lo`（`length === 1`、`charCodeAt === 56832`），`hi + lo === "😀"` 为 `true`，单独打印孤立代理项与 Node 22 一致输出 Unicode 替换符 `\ufffd`；
- `substring` / `substringFrom`：负数与 `NaN` 钳位到 `0`，`start > end` 自动交换；
- `indexOf` / `indexOfFrom` / `lastIndexOf` / `lastIndexOfFrom` / `includes` / `includesFrom`：含 UTF-16 `indexOf("a😀b😀c", "b") === 3`、`lastIndexOfFrom("ababa", "a", NaN) === 4`、`lastIndexOfFrom("ab", "a", -5) === 0` 与 `lastIndexOfFrom("ba", "a", -5) === -1`；
- `startsWith` / `startsWithAt` / `endsWith` / `endsWithAt`：空串、`NaN` 起点/终点与代理对后缀；
- `trim` / `trimStart` / `trimEnd`：裁剪 `\t\r\n\v\f\u00a0\ufeff\u3000\u2028\u2029\u202f\u205f`，显式不裁剪 `\u0085`、`\u180e` 与孤立代理项；
- `charAt` / `charCodeAt` / `fromCharCode` / `repeat`：`fromCharCode(0xd83d) + fromCharCode(0xde00)` 拼回 `"😀"`、`repeat("ab", 3) -> "ababab"`、`repeat("ab", NaN) -> ""`、`repeat("ab", -0.5) -> ""`、`repeat("😀", 2).length -> 4`；
- 三参数从左到右求值顺序（先输出 `101`、`102`、`103` 再输出 `"bcd"`）、局部同名遮蔽、泛型与无捕获箭头函数包装调用。

`./bridge/go/check` 新增第 19 项 `PASS native 文本绑定输出与 UTF-16 语义` 通过，`TestNodeReference/text` 与 Node v22.14.0 逐字节一致。

## 4. 负向、运行时数据错误与多文件 CLI 用例

```zsh
# 检查全部 text-* 负向源码/能力用例。
go test ./tests/source -run 'TestErrors/text-' -v

# 验证多文件 @tynel/math + @tynel/text 联用与 repeat 非法次数退出 6。
go test ./cmd/tynel -run 'TestDumpNativesCommand|TestStdlibMathAndTextMultiFileCLI|TestTextRepeatDataErrorExits6' -v
```

实际结果：

| 用例 | 退出状态 | 阶段 / 来源 | 诊断或行为 |
| --- | --- | --- | --- |
| `errors/text-unknown-export.ts` | 1 | `frontend` | `TS2305`：`Module '"@tynel/text"' has no exported member 'nope'.` |
| `errors/text-bad-arg.ts` | 1 | `frontend` | `TS2345`：实参类型不匹配拒绝 |
| `errors/text-function-value.ts` | 3 | `capability` | `cap.unsupported-syntax`：原生函数不能直接作为一等函数值使用 |
| `errors/text-method.ts` | 3 | `capability` | `cap.unknown-callee`：字符串方法 `"abc".slice(...)` 继续拒绝 |
| `repeat("x", -1)` / `repeat("x", 1/0)` | 6 | `runtime` | 写 `"tynel: 数据错误：..."` 到 stderr 并以状态 `6` 退出，不触发 Go panic |

## 5. 全量验收命令与结果

```zsh
# 检查代码格式、空白字符与文档站内相对链接。
gofmt -l compiler internal cmd bridge/go/support bridge/go/gc bridge/tsgo/_adapter bridge/tsgo/consumer tests
git diff --check

# 严格串行重编并验证 bridge、前端适配消费者与全量 23 个 Go 包。
./bridge/go/build && ./bridge/go/check && ./tools/toolchain/prep --frontend-only && ./bridge/tsgo/check && go test -p 1 -count=1 ./compiler/... ./cmd/... ./internal/... ./tests/...
```

实际结果：

- `gofmt -l` 与 `git diff --check` 无输出，改动文档站内相对链接全部有效；
- `./bridge/go/check` 全部 19 项检查通过；
- `./tools/toolchain/prep --frontend-only && ./bridge/tsgo/check` 全部通过；
- 全量 Go 测试 23 个包全部通过（含 `compiler/natives`、`compiler/stdlib`、`compiler/nir`、`cmd/tynel`、`internal/archtest`、`tests/native`、`tests/source`）。

## 6. 本切片边界

- 仅暴露固定实参签名的纯函数（无可选参数与可变参数）；`split`（返回 `string[]`）、大小写转换、正则与字符串索引 `s[i]` / 方法调用 `s.slice(...)` 均未开放。
- 原生函数仍禁止直接作为一等函数值使用，需要回调封装时可使用无捕获箭头函数。
- 仅在 `darwin/arm64` 完成原生与 Node 22 对照验收；Runtime ABI v1 保持不变。
