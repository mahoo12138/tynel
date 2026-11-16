# S3.8 验收：数组 `for...of`

> 验证日期：2026-11-16（本地实际运行时间，不是 Git 提交时间）
> 目标：darwin/arm64
> 关联：[Stage 3 计划](../plans/stage-3.md)、[能力检查](../reference/capability.md)、[降低器](../reference/lowering.md)

## 1. 范围

本轮实现覆盖：

- `for (const x of xs)` 与 `for (let x of xs)`，`xs` 是同质数组；
- 可迭代对象只求值一次；
- 循环变量类型与数组元素类型一致；`const` 只读，`let` 可在循环体内重新赋值；
- 空数组、字符串元素、对象元素、嵌套 `for...of`、`break` / `continue` / `return`；
- 与赋值、条件、函数调用和返回值组合。

不在本轮：字符串、元组、`var` 循环变量、解构模式、`for...in`、`for await` 和自定义迭代协议。NIR 不新增操作，适配层没有改动。

## 2. 事实表示

`ForOfStatement` 的语法骨架有三个子节点：循环变量声明列表、可迭代对象和循环体。循环变量由适配层登记成普通 `local` / `let` 声明，类型就是数组元素类型。

```zsh
# 导出事实，检查 for...of 的子节点和循环变量声明。
go run ./cmd/tynel dump facts tests/source/testdata/for-of.ts
```

`sum` 循环的节选：

```json
{"kind":"ForOfStatement","children":[
  {"kind":"VariableDeclarationList","children":[{"kind":"VariableDeclaration","decl":6}]},
  {"kind":"Identifier","name":"xs","target":2,"type":{"kind":"array","element":{"kind":"number"}}},
  {"kind":"Block","children":[]}
]}
```

对应声明 `{"id":6,"kind":"local","name":"x","type":{"kind":"number"}}`。能力检查用声明身份和数组元素类型核对循环变量。

## 3. NIR 形状

```zsh
# 导出通过验证的 NIR，检查隐藏下标与 continue 的递增顺序。
go run ./cmd/tynel dump nir tests/source/testdata/for-of.ts
```

`skip` 的 NIR 节选（省略位置字段）：

```json
{"op":"let","name":"_tmp_10","value":{"op":"param","name":"xs"}},
{"op":"let","name":"_tmp_11","value":{"op":"number","bits":"0x0000000000000000"},"mutable":true},
{"op":"while","id":4,
 "cond":{"op":"compare","operator":"<",
   "left":{"op":"local","name":"_tmp_11"},
   "right":{"op":"len","operand":{"op":"local","name":"_tmp_10"}}},
 "body":[
   {"op":"index","name":"_tmp_12","type":1,
     "value":{"op":"local","name":"_tmp_10"},"index":{"op":"local","name":"_tmp_11"}},
   {"op":"let","name":"x$for4","value":{"op":"local","name":"_tmp_12"}},
   {"op":"if","cond":{"op":"compare","operator":"===","left":{"op":"local","name":"x$for4"},"right":{"op":"number","bits":"0x4000000000000000"}},
    "then":[
      {"op":"set","name":"_tmp_11","value":{"op":"binary","operator":"+","left":{"op":"local","name":"_tmp_11"},"right":{"op":"number","bits":"0x3ff0000000000000"}}},
      {"op":"continue","target":4}
    ]},
   {"op":"if","cond":{"op":"compare","operator":"===","left":{"op":"local","name":"x$for4"},"right":{"op":"number","bits":"0x4010000000000000"}},
    "then":[{"op":"break","target":4}]},
   {"op":"set","name":"total","value":{"op":"binary","operator":"+","left":{"op":"local","name":"total"},"right":{"op":"local","name":"x$for4"}}},
   {"op":"set","name":"_tmp_11","value":{"op":"binary","operator":"+","left":{"op":"local","name":"_tmp_11"},"right":{"op":"number","bits":"0x3ff0000000000000"}}}
 ]}
```

可迭代对象只物化一次；`continue` 在跳转前先递增 `_tmp_11`，`break` 直接跳出，正常路径在循环体末尾递增。元素读取用只读的 `index` 临时值，循环变量另建普通 `let`，因此 `let x` 可以重新赋值。

## 4. 原生输出

```zsh
# 构建并运行正向用例。
go run ./cmd/tynel run tests/source/testdata/for-of.ts

# 源码回归；for-of 用例同时与 Node 22 的 shared 输出逐字节对照。
go test ./tests/source -run 'TestPrograms/for-of$|TestErrors/for-of-string$|TestErrors/for-of-tuple$|TestErrors/for-of-var$|TestNodeReference/for-of$' -v
```

实际输出：

```text
6
0
abc
x
y
5
4
90
7
7
5
```

覆盖：

- `sum([1,2,3])` 得到 6，空数组得到 0；
- `join` 拼接字符串数组得到 `abc`；
- `labels` 逐项打印 `x`、`y` 后得到总分 5；
- `skip` 在 2 处 `continue`、在 4 处 `break`，得到 4；
- `nested` 的两层 `for...of` 得到 90；
- `sum(source())` 只打印一次 7，证明可迭代对象只求值一次；
- `rebind` 用 `let x` 在循环体内重新赋值，得到 5。

`TestNodeReference/for-of` 通过，本机 Node 22 的输出与黄金输出逐字节一致。

## 5. 负向用例

```zsh
go run ./cmd/tynel check tests/source/testdata/errors/for-of-string.ts --diagnostics=json
go run ./cmd/tynel check tests/source/testdata/errors/for-of-tuple.ts --diagnostics=json
go run ./cmd/tynel check tests/source/testdata/errors/for-of-var.ts --diagnostics=json
```

实际结果：

| 用例 | 退出状态 | 诊断 |
| --- | --- | --- |
| `for-of-string.ts` | 3 | `cap.unsupported-syntax`：只支持数组，实际为 `string` |
| `for-of-tuple.ts` | 3 | `cap.unsupported-syntax`：只支持数组，实际为元组 |
| `for-of-var.ts` | 3 | `cap.unsupported-syntax`：循环变量必须是 `const` / `let` |

## 6. 全量检查

```zsh
gofmt -l compiler/capability compiler/lower
git diff --check
go test -p 1 -count=1 ./compiler/... ./cmd/... ./internal/... ./tests/...
./bridge/go/build
./bridge/go/check
./bridge/tsgo/check
```

结果：`gofmt` 无输出；`git diff --check` 无输出；全量 Go 测试串行通过；bridge 构建成功；`bridge/go/check` 16 项全部通过；`bridge/tsgo/check` 全部通过。适配层没有改动，不需要重新同步前端副本。

## 7. 实现边界

- 只支持同质数组；字符串、元组和自定义可迭代对象仍拒绝。
- 循环变量必须是单个 `const` 或 `let` 声明；`var`、解构和一次声明多个变量仍拒绝。
- 可迭代对象只求值一次；循环条件是 `index < len(array)`，元素读取沿用数组 `index` 的运行时检查。
- `continue` 在跳转前递增隐藏下标；`break` / `return` 跳过递增。
- `for...in`、`for await` 和带标签跳转留到后续切片。
