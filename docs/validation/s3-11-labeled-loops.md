# S3.11 验收：循环标签

> 验证日期：2026-11-17（本地实际运行时间，不是 Git 提交时间）
> 目标：darwin/arm64
> 关联：[Stage 3 计划](../plans/stage-3.md)、[能力检查](../reference/capability.md)、[降低器](../reference/lowering.md)、[循环跳转](../reference/jumps.md)

## 1. 范围

本轮实现覆盖：

- `outer: while`、`outer: do...while`、`outer: for`、`outer: for...of`；
- `break outer;` 退出外层循环；
- `continue outer;` 跳到外层循环的下一轮入口，先执行该循环的更新表达式、`for...of` 隐藏下标递增或 `do...while` 尾部条件；
- 栈式标签 `a: b: for (...)`；
- 与嵌套循环、`return`、赋值和条件组合。

不在本轮：块标签、`if` 标签、模块级标签循环、未知标签和循环外的 `break` / `continue`。NIR 不新增操作，适配层没有改动。

## 2. 事实表示

`LabeledStatement` 的语法骨架有两个子节点：标签 `Identifier` 和内层语句。标签名字不是值引用，`target` 为空，类型摘要是 `any`；能力检查和降低只看 `name`。

```zsh
# 导出事实，检查标签语句的子节点顺序。
go run ./cmd/tynel dump facts tests/source/testdata/labeled-loop.ts
```

`skipRow` 的节选：

```json
{"kind":"LabeledStatement","children":[
  {"kind":"Identifier","name":"outer","type":{"kind":"any"}},
  {"kind":"ForStatement"}
]}
```

带标签跳转的骨架只有一个 `Identifier` 子节点：

```json
{"kind":"ContinueStatement","children":[{"kind":"Identifier","name":"outer"}]}
```

## 3. NIR 形状

```zsh
# 导出通过验证的 NIR，检查 continue 指向外层循环时的更新步骤。
go run ./cmd/tynel dump nir tests/source/testdata/labeled-loop.ts
```

`skipRow` 的节选（省略位置字段）：

```json
{"op":"while","id":3,
 "cond":{"op":"compare","operator":"<","left":{"op":"local","name":"i$for3"},"right":{"op":"number","bits":"0x4008000000000000"}},
 "body":[
   {"op":"while","id":4,
    "cond":{"op":"compare","operator":"<","left":{"op":"local","name":"j$for4"},"right":{"op":"number","bits":"0x4008000000000000"}},
    "body":[
      {"op":"if","cond":{"op":"compare","operator":"===","left":{"op":"local","name":"j$for4"},"right":{"op":"param","name":"skip"}},
       "then":[
         {"op":"set","name":"i$for3","value":{"op":"binary","operator":"+","left":{"op":"local","name":"i$for3"},"right":{"op":"number","bits":"0x3ff0000000000000"}}},
         {"op":"continue","target":3}
       ]},
      {"op":"set","name":"total","value":{"op":"binary","operator":"+","left":{"op":"local","name":"total"},"right":{"op":"number","bits":"0x3ff0000000000000"}}},
      {"op":"set","name":"j$for4","value":{"op":"binary","operator":"+","left":{"op":"local","name":"j$for4"},"right":{"op":"number","bits":"0x3ff0000000000000"}}}
    ]},
   {"op":"set","name":"i$for3","value":{"op":"binary","operator":"+","left":{"op":"local","name":"i$for3"},"right":{"op":"number","bits":"0x3ff0000000000000"}}}
 ]}
```

内层循环 id 是 4，`continue` 的 `target` 是外层循环 id 3。跳转前先写回 `i$for3 = i$for3 + 1`，对应 `for` 的更新表达式；正常路径在循环体末尾再执行一次更新，两条路径互斥。`break` 不生成这段更新。

`TestVerifyLabeledJump` 覆盖验证器的新规则：目标只要还在循环栈里就合法；`break` 在循环外或指向栈外的 id 仍报 `nir.loop-target`。

## 4. 原生输出

```zsh
# 构建并运行正向用例。
go run ./cmd/tynel run tests/source/testdata/labeled-loop.ts

# 源码回归；labeled-loop 同时与 Node 22 的 shared 输出逐字节对照。
go test ./tests/source -run 'TestPrograms/labeled-loop$|TestErrors/labeled-block|TestErrors/labeled-module|TestNodeReference/labeled-loop$' -v
```

实际输出：

```text
12
3
24
4
22
6
13
```

覆盖：

- `findPair(5)` 在嵌套 `for` 里 `break outer`，得到 12；
- `skipRow(1)` 在 `j === 1` 时 `continue outer`，先执行外层 `i` 的更新，最终得到 3；
- `whileLabel(10)` 在 `i === 2` 时 `continue scan`、`i === 4` 时 `break scan`，得到 24；
- `doLabel()` 在 `i === 2` 时 `continue step`，先检查尾部条件再继续，得到 4；
- `stacked()` 用 `a: b: for` 和 `continue a`，两个标签指向同一个循环，得到 22；
- `scanRows` 在嵌套 `for...of` 里 `break rows`，得到 6；
- `skipRows` 用 `continue next` 跳过整行，得到 13。

`TestNodeReference/labeled-loop` 通过；本机 Node 22.14.0 与参考锁定的主版本一致，输出逐字节相同。初稿估算 `stacked` 为 21，Node 实跑为 22，黄金输出以 Node 为准。

## 5. 负向用例

```zsh
go run ./cmd/tynel check tests/source/testdata/errors/labeled-block.ts --diagnostics=json
go run ./cmd/tynel check tests/source/testdata/errors/labeled-module.ts --diagnostics=json
```

实际结果：

| 用例 | 退出状态 | 诊断 |
| --- | --- | --- |
| `labeled-block.ts` | 3 | `cap.unsupported-syntax`：标签 `"outer"` 只能用于循环语句 |
| `labeled-module.ts` | 3 | `cap.unsupported-syntax`：模块级 `for` 不在本阶段子集内 |

`labeled-break.ts` 和 `labeled-continue.ts` 原先验证「带标签跳转被拒绝」，本轮转为正向能力，已从错误用例中删除。

## 6. bridge 检查

```zsh
./bridge/go/build
./bridge/go/check
```

`labeled-jump.nir.json` 手写两层循环：内层 `continue` 指向外层、另一个分支 `break` 指向外层。bridge 先收集跳转目标，只给外层循环加 Go 标签，生成 `continue _tynel_loop1` / `break _tynel_loop1`；输出为 1、3。未使用的循环不加标签，避免 Go 的「label defined and not used」。

`bridge/go/check` 17 项全部通过，其中新增：

```text
PASS break / continue 跳向外层循环
```

## 7. 全量检查

```zsh
gofmt -l compiler/capability compiler/lower compiler/nir
git diff --check
go test -p 1 -count=1 ./compiler/... ./cmd/... ./internal/... ./tests/...
./bridge/tsgo/check
```

结果：`gofmt` 无输出；`git diff --check` 无输出；全量 Go 测试串行通过（`tests/source` 63.432s，`tests/native` 13.232s）；`bridge/tsgo/check` 全部通过。适配层没有改动。

## 8. 实现边界

- 标签只允许修饰循环语句；块标签与 `if` 标签按能力限制拒绝。
- 带标签跳转从当前函数的标签栈由内向外匹配，未知标签报 `cap.bad-label`。
- `continue` 按目标循环执行下一轮步骤；`break` 跳过这些步骤。
- NIR 验证器接受任意外层循环 id，但仍拒绝循环栈外的目标。
- bridge 只为被跳转指向的循环生成 Go 标签。
- `for...in`、`switch` 和异常等控制流留到后续切片。
