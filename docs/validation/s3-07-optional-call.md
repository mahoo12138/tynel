# S3.7 验收：可选调用 `?.()`

> 验证日期：2026-11-16（本地实际运行时间，不是 Git 提交时间）
> 目标：darwin/arm64
> 关联：[Stage 3 计划](../plans/stage-3.md)、[联合与空值 RFC](../language/semantics/unions-null.md)、[降低器](../reference/lowering.md)

## 1. 范围

本轮实现覆盖：

- `fn?.(args)`，`fn` 是 `F | null` / `F | undefined`，`F` 是非 `void` 结果函数类型；
- 实参个数与函数类型完全匹配；
- 结果类型是 `R | undefined`，`R` 是函数返回类型；
- 被调用者只求值一次；左侧为空时实参不求值；
- 与 `??`、`const`、比较、调用表达式被调用者和返回值组合。

不在本轮：`void` 函数值、非联合左侧、嵌套可选链、多成员结果和函数类型里的可选参数。NIR 不新增操作。

## 2. 事实表示

可选调用与属性访问、元素访问共用 `QuestionDotToken` 的表示：`CallExpression` 的 `op` 是 `"?."`，子节点依次是被调用者和实参。被调用者的类型摘要保留存储的可空联合，降低器据此找到函数成员。

```zsh
# 导出事实，检查可选调用节点的 op、children 与类型摘要。
go run ./cmd/tynel dump facts tests/source/testdata/optional-call.ts
```

`pick` 调用点的节选：

```json
{"kind":"CallExpression","op":"?.","type":{"kind":"union","members":[{"kind":"undefined"},{"kind":"number"}]},
 "children":[
   {"kind":"Identifier","name":"fn","type":{"kind":"union","members":[{"kind":"undefined"},
     {"kind":"function","params":[{"name":"x","type":{"kind":"number"}}],"result":{"kind":"number"}}]}},
   {"kind":"CallExpression","type":{"kind":"number"},"children":[{"kind":"Identifier","name":"mark"},{"kind":"NumericLiteral"}]}
 ]}
```

可选调用不登记成普通直接调用：被调用者是联合类型，登记后事实校验会把它当成内部故障。能力检查和降低直接读语法结点。

## 3. NIR 形状

```zsh
# 导出通过验证的 NIR，检查实参是否只出现在非空分支。
go run ./cmd/tynel dump nir tests/source/testdata/optional-call.ts
```

`pick` 的 NIR 节选（省略位置字段）：

```json
{"op":"let","name":"_tmp_13","value":{"op":"param","name":"fn"}},
{"op":"select","name":"_tmp_18",
 "cond":{"op":"not","operand":{"op":"is","operand":{"op":"local","name":"_tmp_13"},"type":6}},
 "then":[
   {"op":"unwrap","name":"_tmp_14","value":{"op":"local","name":"_tmp_13"},"type":11},
   {"op":"let","name":"_tmp_15","value":{"op":"invoke",
     "callee":{"op":"local","name":"_tmp_14"},
     "args":[{"op":"call","function":"mark","args":[{"op":"number","bits":"0x401c000000000000"}]}],
     "type":1}},
   {"op":"wrap","name":"_tmp_16","value":{"op":"local","name":"_tmp_15"},"type":8}
 ],
 "else":[{"op":"wrap","name":"_tmp_17","value":{"op":"undefined"},"type":8}],
 "thenValue":{"op":"local","name":"_tmp_16"},
 "elseValue":{"op":"local","name":"_tmp_17"},
 "type":8}
```

实参 `mark(7)` 只出现在 then 块；else 块只有 `wrap undefined`。被调用者先物化成 `_tmp_13`，只求值一次；非空分支 `unwrap` 出函数值后生成 `invoke`。

## 4. 原生输出

```zsh
# 构建并运行正向用例。
go run ./cmd/tynel run tests/source/testdata/optional-call.ts

# 源码回归；optional-call 用例同时与 Node 22 的 shared 输出逐字节对照。
go test ./tests/source -run 'TestPrograms/optional-call$|TestErrors/optional-call|TestErrors/optional-chain-call$|TestNodeReference/optional-call$' -v
```

实际输出：

```text
0
-1
5
-1
7
8
-1
1
2
3
-1
9
0
8
-1
0
-1
true
false
```

覆盖：

- `apply(zero)` 得到 0，`apply(undefined)` 在 `?? -1` 后得到 -1；
- `applyArg(inc, 4)` 得到 5，`applyArg(undefined, 4)` 得到 -1；
- `pick(inc)` 先打印 7 再得到 8；`pick(undefined)` 不打印 7，直接得到 -1；
- `pair(sum)` 按顺序打印 1、2 再得到 3；`pair(undefined)` 两个实参都不执行；
- `make(true)?.()` 只打印一次 9 并得到 0，`make(false)?.()` 打印 8 后得到 -1，证明调用表达式被调用者只求值一次；
- `firstOrNull` 分别覆盖 `null` 左侧的 0 与 -1；
- `has` 把 `fn?.()` 的结果与 `undefined` 比较，得到 `true` / `false`。

`TestNodeReference/optional-call` 通过，本机 Node 22 的输出与黄金输出逐字节一致。

## 5. 负向用例

```zsh
go run ./cmd/tynel check tests/source/testdata/errors/optional-chain-call.ts --diagnostics=json
go run ./cmd/tynel check tests/source/testdata/errors/optional-call-nonnull.ts --diagnostics=json
go run ./cmd/tynel check tests/source/testdata/errors/optional-call-multi.ts --diagnostics=json
```

实际结果：

| 用例 | 退出状态 | 诊断 |
| --- | --- | --- |
| `optional-chain-call.ts` | 3 | `cap.unsupported-syntax`：`void` 函数值的可选调用 |
| `optional-call-nonnull.ts` | 3 | `cap.bad-type`：被调用者不是可空联合 |
| `optional-call-multi.ts` | 3 | `cap.bad-type`：函数的返回类型与可选调用结果都是多成员联合 |

## 6. 全量检查

```zsh
gofmt -l compiler/capability compiler/lower bridge/tsgo/_adapter
git diff --check
go test ./compiler/capability ./compiler/lower ./compiler/nir
go test -p 1 -count=1 ./compiler/... ./cmd/... ./internal/... ./tests/...
./bridge/go/build
./bridge/go/check
./bridge/tsgo/check
```

结果：`gofmt` 无输出；`git diff --check` 无输出；目标包通过；全量 Go 测试串行通过；bridge 构建成功；`bridge/go/check` 16 项全部通过；`bridge/tsgo/check` 全部通过。适配层注释有改动，检查前已运行 `./tools/toolchain/prep --frontend-only`。

## 7. 实现边界

- 被调用者必须按存储类型是可空联合；`const fn = zero; fn?.()` 这类非空左侧按 `cap.bad-type` 拒绝。
- 可执行成员必须是函数类型，且函数结果不能是 `void`；`void` 按 `cap.unsupported-syntax` 拒绝。
- 结果必须是两成员 `R | undefined`；函数本身返回可空联合会得到多成员结果，仍拒绝。
- 实参个数必须与函数类型参数表完全匹配；函数类型里的可选参数尚未开放。
- 实参只在非空分支求值，并保持从左到右的求值顺序。
- 嵌套可选链和可选属性留到后续切片。
