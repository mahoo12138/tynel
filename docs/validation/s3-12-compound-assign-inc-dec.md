# S3.12 验收：复合赋值与自增自减

> 验证日期：2026-11-17（本地实际运行时间，不是 Git 提交时间）
> 目标：darwin/arm64
> 关联：[Stage 3 计划](../plans/stage-3.md)、[能力检查](../reference/capability.md)、[降低器](../reference/lowering.md)、[声明与可变存储](../reference/mutability.md)

## 1. 范围

本轮实现覆盖：

- 独立语句与经典 `for` 更新子句中的 `x += expr`、`x -= expr`、`x *= expr`、`x /= expr`；
- `+=` 支持两个 `number` 的加法或两个 `string` 的拼接；`-=`、`*=`、`/=` 支持两个 `number`；
- 独立语句与经典 `for` 更新子句中的 `x++`、`++x`、`x--`、`--x`（目标为 `number` 类型的可变局部 `let`）；
- 右侧表达式带副作用时先执行准备语句，再计算新值并写回目标 `let`；
- `for` 循环内的无标签 `continue` 与带标签 `continue outer` 在跳转前补执行上述更新。

不在本轮：表达式值位置的复合赋值与自增自减（如 `const y = x++`、`const y = (x += 1)`）、`%=` / `&&=` / `??=` 等其他复合赋值、字符串与数字混用的 `+=`、对象属性或数组元素上的复合赋值与自增自减。NIR 不新增操作，适配层与 bridge 没有改动。

## 2. 事实表示

前端适配层早已将复合赋值记为 `BinaryExpression`（`op` 为 `"+="`、`"-="`、`"*="`、`"/="`），将前/后缀自增自减记为 `PrefixUnaryExpression` / `PostfixUnaryExpression`（`op` 为 `"++"`、`"--"`）。

```zsh
# 导出事实，检查复合赋值与自增自减的语法骨架。
go run ./cmd/tynel dump facts tests/source/testdata/compound-assign.ts
```

`joinParts` 与 `incDecStatements` 的节选：

```json
{"kind":"BinaryExpression","op":"+=","type":{"kind":"string"},"children":[
  {"kind":"Identifier","name":"out","target":10,"type":{"kind":"string"}},
  {"kind":"StringLiteral","name":",","type":{"kind":"string"}}
]}
```

```json
{"kind":"PostfixUnaryExpression","op":"++","type":{"kind":"number"},"children":[
  {"kind":"Identifier","name":"x","target":11,"type":{"kind":"number"}}
]}
```

## 3. NIR 形状

```zsh
# 导出通过验证的 NIR，检查复合赋值、字符串 += 与 for 更新的降低结果。
go run ./cmd/tynel dump nir tests/source/testdata/compound-assign.ts
```

`arithmeticChain` 与 `joinParts` 的节选（省略位置字段）：

```json
{"op":"set","name":"x","value":{
  "op":"binary","operator":"+","left":{"op":"local","name":"x"},"right":{"op":"number","bits":"0x4014000000000000"}
}}
```

```json
{"op":"set","name":"out","value":{
  "op":"concat","left":{"op":"local","name":"out"},"right":{"op":"string","value":","}
}}
```

`forUpdates` 中 `for (let i = 0; i < 5; i++)` 内 `continue` 的降低结果（省略位置字段）：

```json
{"op":"if","cond":{"op":"compare","operator":"===","left":{"op":"local","name":"i$for2"},"right":{"op":"number","bits":"0x4000000000000000"}},
 "then":[
   {"op":"set","name":"i$for2","value":{"op":"binary","operator":"+","left":{"op":"local","name":"i$for2"},"right":{"op":"number","bits":"0x3ff0000000000000"}}},
   {"op":"continue","target":2}
 ]}
```

由于语句位置不消费表达式返回值，`i++` 与 `++i` 都降成 `set i$for2 = binary("+", local i$for2, 1)`，并在 `continue` 跳转前和循环体末尾各生成一次，两条路径互斥。

## 4. 原生输出

```zsh
# 构建并运行正向用例。
go run ./cmd/tynel run tests/source/testdata/compound-assign.ts

# 源码回归；compound-assign 同时与 Node 22 的 shared 输出逐字节对照。
go test ./tests/source -run 'TestPrograms/compound-assign$|TestErrors/assign-compound|TestErrors/assign-inc|TestNodeReference/compound-assign$' -v
```

实际输出：

```text
6
1
2
3
24
[a,b,c]
6
77
3
```

覆盖：

- `arithmeticChain(10)` 依次执行 `+= 5`、`- = 3`、`*= 2`、`/= 4`，得到 `6`；
- `rhsEffects()` 先打印右侧调用的 `1`、`2`、`3`，最终得到 `24`；
- `joinParts(["a", "b", "c"])` 用 `i++` 遍历并用 `out += ...` 拼接，得到 `[a,b,c]`；
- `incDecStatements()` 组合 `x++`、`++x`、`x--`、`--x`，得到 `6`；
- `forUpdates()` 组合 `i++`（含 `continue`）、`--k` 与 `s += 2`，得到 `77`；
- `labeledForInc()` 在双层 `for`（`i++` 与 `++j`）里执行 `continue outer` 并用 `count++` 计数，得到 `3`。

`TestNodeReference/compound-assign` 通过，与 Node 22 输出逐字节一致。

## 5. 负向用例

```zsh
go run ./cmd/tynel check tests/source/testdata/errors/assign-compound.ts --diagnostics=json
go run ./cmd/tynel check tests/source/testdata/errors/assign-compound-type.ts --diagnostics=json
go run ./cmd/tynel check tests/source/testdata/errors/assign-inc.ts --diagnostics=json
go run ./cmd/tynel check tests/source/testdata/errors/assign-inc-target.ts --diagnostics=json
```

实际结果：

| 用例 | 退出状态 | 诊断 |
| --- | --- | --- |
| `assign-compound.ts` | 3 | `cap.compound-assignment`：复合赋值 `"%="` 不在本阶段子集内；只支持 `+=`、`-=`、`*=`、`/=` |
| `assign-compound-type.ts` | 3 | `cap.bad-type`：复合赋值 `"+="` 需要右侧是 `string`，实际为 `number` |
| `assign-inc.ts` | 3 | `cap.inc-dec`：自增自减 `"++"` 只能作为独立语句或 `for` 更新，不能出现在表达式里 |
| `assign-inc-target.ts` | 3 | `cap.assign-target`：赋值目标必须是直接名字 |

`for-increment.ts` 原先验证「`for` 更新里的 `i++` 被拒绝」，本轮转为正向能力，已从错误用例中删除。

## 6. 全量检查

```zsh
gofmt -l compiler/capability compiler/lower
git diff --check
go test -p 1 -count=1 ./compiler/... ./cmd/... ./internal/... ./tests/...
./bridge/go/check
./bridge/tsgo/check
```

结果：`gofmt` 无输出；`git diff --check` 无输出；全量 Go 测试串行通过（`tests/source` 66.845s，`tests/native` 13.412s）；`bridge/go/check` 与 `bridge/tsgo/check` 全部通过。

## 7. 实现边界

- 复合赋值与自增自减只允许作为独立语句或经典 `for` 的更新表达式，不能出现在值位置。
- 目标必须是直接标识符且指向可变的局部 `let`；对象字段与数组元素写入仍拒绝。
- `+=` 只接受两个 `number` 或两个 `string`，拒绝隐式类型转换；`-=`、`*=`、`/=` 与 `++`、`--` 只接受 `number`。
- `%=`、`**=`、位运算复合赋值和 `&&=` / `||=` / `??=` 仍按 `cap.compound-assignment` 拒绝。
