# S3.10 验收：`do...while`

> 验证日期：2026-11-17（本地实际运行时间，不是 Git 提交时间）
> 目标：darwin/arm64
> 关联：[Stage 3 计划](../plans/stage-3.md)、[能力检查](../reference/capability.md)、[降低器](../reference/lowering.md)

## 1. 范围

本轮实现覆盖：

- `do { body } while (cond)`，循环体至少执行一次；
- 条件必须是 `boolean`，每轮结尾重新求值；
- `break` 直接退出，`continue` 先检查条件再决定是否进入下一轮；
- 条件里的调用等副作用每次执行一次；
- 与赋值、`if`、嵌套循环和 `return` 组合。

不在本轮：模块级 `do...while`、带标签跳转和条件不是 `boolean` 的写法。NIR 不新增操作，适配层没有改动。

## 2. 事实表示

`DoStatement` 的语法骨架有两个子节点：循环体和尾部条件，顺序与源码一致。条件在类型摘要里是 `boolean`，能力检查和降低直接使用这个形状。

```zsh
# 导出事实，检查 do...while 的子节点顺序。
go run ./cmd/tynel dump facts tests/source/testdata/do-while.ts
```

`count` 的节选：

```json
{"kind":"DoStatement","children":[
  {"kind":"Block","children":[]},
  {"kind":"BinaryExpression","op":"<","type":{"kind":"boolean"},"children":[]}
]}
```

## 3. NIR 形状

```zsh
# 导出通过验证的 NIR，检查 continue 前的条件检查。
go run ./cmd/tynel dump nir tests/source/testdata/do-while.ts
```

`continueMark` 的节选（省略位置字段）：

```json
{"op":"while","id":5,"cond":{"op":"bool","value":true},
 "body":[
   {"op":"set","name":"i","value":{"op":"binary","operator":"+","left":{"op":"local","name":"i"},"right":{"op":"number","bits":"0x3ff0000000000000"}}},
   {"op":"if","cond":{"op":"compare","operator":"===","left":{"op":"local","name":"i"},"right":{"op":"number","bits":"0x3ff0000000000000"}},
    "then":[
      {"op":"if","cond":{"op":"not","operand":{"op":"call","function":"mark","args":[{"op":"local","name":"i"}]}},
       "then":[{"op":"break","target":5}]},
      {"op":"continue","target":5}
    ]},
   {"op":"set","name":"total","value":{"op":"binary","operator":"+","left":{"op":"local","name":"total"},"right":{"op":"local","name":"i"}}},
   {"op":"if","cond":{"op":"not","operand":{"op":"call","function":"mark","args":[{"op":"local","name":"i"}]}},
    "then":[{"op":"break","target":5}]}
 ]}
```

外层 `while` 的条件是常量 `true`，循环体末尾检查尾部条件。`continue` 路径在跳转前复制同一条件检查：`mark(i)` 为假时直接 `break`，否则 `continue` 回到循环开头。`break` 和 `return` 不经过这段检查。

## 4. 原生输出

```zsh
# 构建并运行正向用例。
go run ./cmd/tynel run tests/source/testdata/do-while.ts

# 源码回归；do-while 用例同时与 Node 22 的 shared 输出逐字节对照。
go test ./tests/source -run 'TestPrograms/do-while$|TestErrors/do-while|TestNodeReference/do-while$' -v
```

实际输出：

```text
3
1
1
12
3
1
2
2
7
```

覆盖：

- `count(3)` 正常执行三轮得到 3，`count(0)` 仍执行一次得到 1；
- `once()` 的条件一开始为假，循环体仍执行一次得到 1；
- `skip()` 在 3 处 `continue`，尾部条件仍检查，最终得到 12；
- `halt()` 在第二轮 `break`，得到 3，不检查尾部条件；
- `continueMark()` 在 1 处 `continue` 时先打印并检查 `mark(1)`，下一轮再检查 `mark(2)`，最后得到 2；
- `always()` 的循环体每条路径都 `return`，循环后不需要补 `return`，得到 7。

`TestNodeReference/do-while` 通过，本机 Node 22 的输出与黄金输出逐字节一致。

## 5. 负向用例

```zsh
go run ./cmd/tynel check tests/source/testdata/errors/do-while-number.ts --diagnostics=json
go run ./cmd/tynel check tests/source/testdata/errors/do-while-module.ts --diagnostics=json
go run ./cmd/tynel check tests/source/testdata/errors/switch.ts --diagnostics=json
```

实际结果：

| 用例 | 退出状态 | 诊断 |
| --- | --- | --- |
| `do-while-number.ts` | 3 | `cap.bad-type`：条件是 `number`，需要 `boolean` |
| `do-while-module.ts` | 3 | `cap.unsupported-syntax`：模块级 `do...while` |
| `switch.ts` | 3 | `cap.unsupported-syntax`：其他控制流仍拒绝 |

## 6. 全量检查

```zsh
gofmt -l compiler/capability compiler/lower
git diff --check
go test -p 1 -count=1 ./compiler/... ./cmd/... ./internal/... ./tests/...
./bridge/go/build
./bridge/go/check
./bridge/tsgo/check
```

结果：`gofmt` 无输出；`git diff --check` 无输出；全量 Go 测试串行通过；bridge 构建成功；`bridge/go/check` 16 项全部通过；`bridge/tsgo/check` 全部通过。适配层没有改动。

## 7. 实现边界

- 循环体至少执行一次；条件在每轮末尾求值。
- `continue` 先执行一次尾部条件检查；条件为假时直接退出，不再执行下一轮。
- `break` / `return` 跳过尾部条件。
- 模块级 `do...while`、带标签跳转和非 `boolean` 条件仍拒绝。
- `for...in`、`switch` 和异常等控制流留到后续切片。
