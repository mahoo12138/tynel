# S3.4 验收：块体箭头与匿名函数表达式

> 验证日期：2026-11-16（本地实际运行时间，不是 Git 提交时间）
> 目标：darwin/arm64
> 关联：[Stage 3 计划](../plans/stage-3.md)、[函数与闭包 RFC](../language/semantics/functions.md)、[降低器](../reference/lowering.md)

## 1. 范围

本轮实现覆盖：

- 无捕获的块体箭头 `(x: number): number => { ... }`；
- 无捕获的匿名函数表达式 `function (x: number): number { ... }`；
- 块体内的 `const` / `let`、`if`、经典 `for`、赋值和 `return`；
- 匿名函数作为局部值、实参、返回值、回调和调用目标；
- 非 `void` 结果。

不在本轮：闭包捕获、`void` 箭头 / `void` 函数表达式、命名嵌套函数、方法、`this`、`arguments`、函数值身份比较和输出。

## 2. 事实与适配层

函数体的 Block 不会被通用的语句遍历当成普通语句，适配层因此显式收录箭头函数和函数表达式的 `Body()`。模块级 `const` 的初始化表达式可能是匿名函数，其中的 `const` / `let` 也要在转骨架前登记，否则局部值的 `Decl` 会是 0。

```zsh
# 适配包改动后重新同步前端副本。
./tools/toolchain/prep --frontend-only
```

## 3. NIR 形状

```zsh
# 导出通过验证的 NIR，检查匿名函数提升后的函数体。
go run ./cmd/tynel dump nir tests/source/testdata/function-block.ts
```

实际函数列表：

```text
makeInc   [] -> function     ops: return
apply     [fn, value]        ops: return
classify  [n]                ops: let, return
local     []                 ops: let, return
_arrow_1  [x]                ops: return          # inc 函数表达式
_arrow_2  [value]            ops: if, return      # classify 的块体箭头
_arrow_6  [n]                ops: let, let, while, return  # sum 函数表达式
_arrow_7  [x]                ops: return          # makeInc 返回的函数表达式
main      []                 ops: let... print, return
```

表达式体匿名函数和块体匿名函数都提升成 `_arrow_N`；块体走普通函数体降低，`for` 在这里同样变成 `while`。

## 4. 原生输出

```zsh
# 构建并运行正向用例。
go run ./cmd/tynel run tests/source/testdata/function-block.ts

# 源码回归；function-block 用例同时与 Node 22 的 shared 输出逐字节对照。
go test ./tests/source -run 'TestPrograms/function-block$|TestErrors/(function-block-arrow|function-expression-capture)$|TestNodeReference/function-block$' -v
```

实际输出：

```text
3
7
6
6
12
negative
non-negative
42
```

覆盖：

- `inc` 函数表达式直接调用得到 3；
- `block` 块体箭头得到 7；
- `sum` 函数表达式在块内使用 `let` 和经典 `for`，得到 6；
- `makeInc` 返回一个匿名函数表达式，间接调用得到 6；
- `apply` 接收块体箭头并调用，得到 12；
- `classify` 的块体箭头含 `if` 和多条 `return`，分别得到 `negative`、`non-negative`；
- `local` 在函数体内把函数表达式绑定成局部值，调用得到 42。

`TestNodeReference/function-block` 通过，Node 22.22.2 的输出与黄金输出逐字节一致。

## 5. 负向用例

```zsh
# void 块体箭头仍应在能力检查退出 3。
go run ./cmd/tynel check tests/source/testdata/errors/function-block-arrow.ts --diagnostics=json

# 函数表达式捕获外层局部值。
go run ./cmd/tynel check tests/source/testdata/errors/function-expression-capture.ts --diagnostics=json
```

实际结果：

| 用例 | 退出状态 | 诊断 |
| --- | --- | --- |
| `function-block-arrow.ts` | 3 | `cap.unsupported-syntax`：void 箭头函数不在本阶段子集内 |
| `function-expression-capture.ts` | 3 | `cap.closure`：函数表达式捕获外层值不在本阶段子集内 |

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

结果：`gofmt` 无输出；`git diff --check` 无输出；目标包通过；全量 Go 测试串行通过；bridge 构建成功；`bridge/go/check` 16 项全部通过；`bridge/tsgo/check` 全部通过。

## 7. 实现边界

- 匿名函数仍然没有闭包环境；引用外层局部值按 `cap.closure` 拒绝。
- `void` 箭头和 `void` 函数表达式仍拒绝；非 `void` 块体才进入本轮。
- 命名嵌套函数声明、方法、`this` 和 `arguments` 不在本轮。
- 函数值不能输出，也没有 `===` / `!==` 身份比较。
- 匿名函数提升成的 NIR 函数名仍是 `_arrow_N`，不进入源码命名空间。
