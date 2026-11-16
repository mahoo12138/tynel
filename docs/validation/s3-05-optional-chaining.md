# S3.5 验收：可选链 `?.`

> 验证日期：2026-11-16（本地实际运行时间，不是 Git 提交时间）
> 目标：darwin/arm64
> 关联：[Stage 3 计划](../plans/stage-3.md)、[联合与空值 RFC](../language/semantics/unions-null.md)、[降低器](../reference/lowering.md)

## 1. 范围

本轮实现覆盖：

- `obj?.field`，左侧是 `T | null` / `T | undefined`；
- `s?.length` 与 `arr?.length`；
- 结果类型 `T | undefined`；
- 左侧只求值一次，空值分支不访问字段；
- 与 `??`、条件、参数和返回值组合。

不在本轮：`?.[]`、`?.()`、嵌套可选链、多成员结果、可选属性、左侧为非空具体类型。NIR 不新增操作。

## 2. 事实表示

`?.` 不是独立节点，而是属性访问、元素访问或调用上的 `QuestionDotToken`。适配层把它记成 `op: "?."`，能力检查和降低不需要再从类型反推语法。可选调用不登记成普通直接调用，避免事实校验把联合类型的被调用者当成内部故障。

```zsh
# 适配包改动后重新同步前端副本。
./tools/toolchain/prep --frontend-only
```

## 3. NIR 形状

```zsh
# 导出通过验证的 NIR，检查 ?. 的降低形状。
go run ./cmd/tynel dump nir tests/source/testdata/optional-chain.ts
```

`getX` 的 NIR 节选：

```json
{"op":"let","name":"_tmp_1","value":{"op":"param","name":"p"}},
{"op":"select","name":"_tmp_5",
 "cond":{"op":"not","operand":{"op":"is","operand":{"op":"local","name":"_tmp_1"},"type":5}},
 "then":[
   {"op":"unwrap","name":"_tmp_2","value":{"op":"local","name":"_tmp_1"},"type":9},
   {"op":"wrap","name":"_tmp_3","value":{"op":"field","name":"x","operand":{"op":"local","name":"_tmp_2"}},"type":8}
 ],
 "else":[{"op":"wrap","name":"_tmp_4","value":{"op":"undefined"},"type":8}],
 "thenValue":{"op":"local","name":"_tmp_3"},
 "elseValue":{"op":"local","name":"_tmp_4"},
 "type":8}
```

`len` 的非空分支换成 `unwrap` 加 `strlen`，其余相同。`wrap` 的两个分支都产生 `T | undefined`，字段访问只出现在非空分支。

## 4. 原生输出

```zsh
# 构建并运行正向用例。
go run ./cmd/tynel run tests/source/testdata/optional-chain.ts

# 源码回归；optional-chain 用例同时与 Node 22 的 shared 输出逐字节对照。
go test ./tests/source -run 'TestPrograms/optional-chain$|TestErrors/optional-chain|TestNodeReference/optional-chain$' -v
```

实际输出：

```text
1
0
3
0
3
0
7
5
1
4
true
false
```

覆盖：

- `getX({x:1,y:2})` 得到 1，`getX(null)` 在 `?? 0` 后得到 0；
- `len("abc")` 得到 3，`len(undefined)` 得到 0；
- `size([1,2,3])` 得到 3，`size(undefined)` 得到 0；
- `once()` 先打印 7，再通过 `mark()?.x ?? 0` 得到 5，证明左侧调用只执行一次；
- `maybe(true)` 与 `maybe(false)` 在 `let` 存储上分别得到 1 和 4；
- `hasX` 把可选链结果用于比较，得到 `true` / `false`。

`TestNodeReference/optional-chain` 通过，Node 22.22.2 的输出与黄金输出逐字节一致。

## 5. 负向用例

```zsh
go run ./cmd/tynel check tests/source/testdata/errors/optional-chain-call.ts --diagnostics=json
go run ./cmd/tynel check tests/source/testdata/errors/optional-chain-element.ts --diagnostics=json
go run ./cmd/tynel check tests/source/testdata/errors/optional-chain-concrete.ts --diagnostics=json
go run ./cmd/tynel check tests/source/testdata/errors/optional-chain-multi.ts --diagnostics=json
```

实际结果：

| 用例 | 退出状态 | 诊断 |
| --- | --- | --- |
| `optional-chain-call.ts` | 3 | `cap.unsupported-syntax`：可选调用 `?.()` |
| `optional-chain-element.ts` | 3 | `cap.unsupported-syntax`：可选元素访问 `?.[]` |
| `optional-chain-concrete.ts` | 3 | `cap.bad-type`：左侧是非空具体类型 |
| `optional-chain-multi.ts` | 3 | `cap.bad-type`：结果不是两成员 `T \| undefined` |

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

- 左侧必须按存储类型是可空联合；`const s = "abc"; s?.length` 这类非空左侧仍拒绝。
- 字段必须是对象的必填属性；可选属性本身还没有实现。
- `length` 只接受 string 和数组；元组、对象自带的 `length` 字段不在本轮。
- 结果必须是两成员 `T | undefined`；字段本身可空会得到多成员联合，仍拒绝。
- `?.[]`、`?.()`、嵌套链和可选属性留到后续切片。
