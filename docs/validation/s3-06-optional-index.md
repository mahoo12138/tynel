# S3.6 验收：可选元素访问 `?.[]`

> 验证日期：2026-11-16（本地实际运行时间，不是 Git 提交时间）
> 目标：darwin/arm64
> 关联：[Stage 3 计划](../plans/stage-3.md)、[联合与空值 RFC](../language/semantics/unions-null.md)、[降低器](../reference/lowering.md)

## 1. 范围

本轮实现覆盖：

- `xs?.[i]`，左侧是 `T[] | null` / `T[] | undefined`；
- 下标是 `number`；
- 结果类型 `T | undefined`；
- 左侧只求值一次；左侧为空时下标表达式不执行；
- 与 `??`、条件、参数和返回值组合。

不在本轮：元组、字符串索引、`?.()`、嵌套可选链、非空具体类型左侧和多成员结果。NIR 不新增操作。

## 2. NIR 形状

```zsh
# 导出通过验证的 NIR，检查下标是否只出现在非空分支。
go run ./cmd/tynel dump nir tests/source/testdata/optional-index.ts
```

`pick` 的 NIR 节选：

```json
{"op":"let","name":"_tmp_22","value":{"op":"param","name":"xs"}},
{"op":"select","name":"_tmp_28",
 "cond":{"op":"not","operand":{"op":"is","operand":{"op":"local","name":"_tmp_22"},"type":6}},
 "then":[
   {"op":"unwrap","name":"_tmp_23","value":{"op":"local","name":"_tmp_22"},"type":9},
   {"op":"let","name":"_tmp_24","value":{"op":"call","function":"next","args":[{"op":"number","bits":"0x0"}]}},
   {"op":"index","name":"_tmp_25","value":{"op":"local","name":"_tmp_23"},"type":1,"index":{"op":"local","name":"_tmp_24"}},
   {"op":"wrap","name":"_tmp_26","value":{"op":"local","name":"_tmp_25"},"type":8}
 ],
 "else":[{"op":"wrap","name":"_tmp_27","value":{"op":"undefined"},"type":8}],
 "thenValue":{"op":"local","name":"_tmp_26"},
 "elseValue":{"op":"local","name":"_tmp_27"},
 "type":8}
```

下标调用 `next(0)` 只出现在 then 块；else 块只有 `wrap undefined`。左侧为空时，下标不会执行。

## 3. 原生输出

```zsh
# 构建并运行正向用例。
go run ./cmd/tynel run tests/source/testdata/optional-index.ts

# 源码回归；optional-index 用例同时与 Node 22 的 shared 输出逐字节对照。
go test ./tests/source -run 'TestPrograms/optional-index$|TestErrors/optional-index|TestNodeReference/optional-index$' -v
```

实际输出：

```text
4
0
0
0
8
0
0
6
a
none
```

覆盖：

- `first([4,5])` 得到 4，`first(undefined)` 在 `?? 0` 后得到 0；
- `firstOrNull(null)` 走 `null` 分支得到 0；
- `pick([8])` 先打印 0（下标调用），再得到 8；
- `pick(undefined)` 不打印下标调用，直接得到 0；
- `once([6], 0)` 打印一次 0，再得到 6；
- `firstText(["a"])` 得到 `a`，`firstText(undefined)` 得到 `none`。

`TestNodeReference/optional-index` 通过，Node 22.22.2 的输出与黄金输出逐字节一致。

## 4. 负向用例

```zsh
go run ./cmd/tynel check tests/source/testdata/errors/optional-index-tuple.ts --diagnostics=json
go run ./cmd/tynel check tests/source/testdata/errors/optional-index-nonnull.ts --diagnostics=json
go run ./cmd/tynel check tests/source/testdata/errors/optional-index-multi.ts --diagnostics=json
```

实际结果：

| 用例 | 退出状态 | 诊断 |
| --- | --- | --- |
| `optional-index-tuple.ts` | 3 | `cap.bad-type`：可选元素访问只支持数组 |
| `optional-index-nonnull.ts` | 3 | `cap.bad-type`：左侧不是可空联合 |
| `optional-index-multi.ts` | 3 | `cap.bad-type`：结果不是两成员 `T \| undefined` |

## 5. 全量检查

```zsh
gofmt -l compiler/capability compiler/lower
git diff --check
go test ./compiler/capability ./compiler/lower ./compiler/nir
go test -p 1 -count=1 ./compiler/... ./cmd/... ./internal/... ./tests/...
./bridge/go/build
./bridge/go/check
./bridge/tsgo/check
```

结果：`gofmt` 无输出；`git diff --check` 无输出；目标包通过；全量 Go 测试串行通过；bridge 构建成功；`bridge/go/check` 16 项全部通过；`bridge/tsgo/check` 全部通过。

## 6. 实现边界

- 只支持数组；元组和字符串的可选索引仍拒绝。
- 左侧必须按存储类型是可空联合；非空具体类型左侧不进入本轮。
- 结果必须是两成员 `T | undefined`；元素本身可空会得到多成员联合，仍拒绝。
- 下标只在非空分支求值，并保持数组索引的运行时整数与边界检查。
- `?.()`、嵌套可选链和可选属性留到后续切片。
