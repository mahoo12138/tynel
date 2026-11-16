# S3.9 验收：可选属性

> 验证日期：2026-11-16（本地实际运行时间，不是 Git 提交时间）
> 目标：darwin/arm64
> 关联：[Stage 3 计划](../plans/stage-3.md)、[对象与数组 RFC](../language/semantics/objects-arrays.md)、[降低器](../reference/lowering.md)

## 1. 范围

本轮实现覆盖：

- 接口/对象类型里的 `y?: T`，存储为 `T | undefined`；
- `o.y` 读取可选属性，结果 `T | undefined`；
- `o?.y`，对象可空且字段可选时结果仍是 `T | undefined`；
- 对象字面量省略可选字段，降低器补 `wrap undefined`；
- 注解变量、函数返回值、函数实参、数组元素和嵌套对象字段上的目标形状字面量；
- 与 `??`、空值比较、对象身份和可选链组合。

不在本轮：显式 `undefined` 作为字段值、字段写入、可选属性类型为多成员联合（`y?: number | null`）、递归对象和结构性放宽。NIR 不新增操作，适配层没有改动。

## 2. 事实表示

可选属性在类型摘要里保留 `optional: true`，属性类型是两成员联合。对象字面量的自身类型只包含写出来的字段，目标形状由使用位置（返回类型、参数、注解、数组元素）提供，降低器据此构造完整对象。

```zsh
# 导出事实，检查可选属性的类型与省略字段的字面量。
go run ./cmd/tynel dump facts tests/source/testdata/optional-property.ts
```

`Option` 的节选：

```json
{"kind":"object","name":"Option","properties":[
  {"name":"x","type":{"kind":"number"}},
  {"name":"y","optional":true,"type":{"kind":"union","members":[{"kind":"undefined"},{"kind":"number"}]}}
]}
```

`makeOption` 的 `{ x: x }` 自身类型只有 `x`，返回位置的目标类型是 `Option`；能力检查按目标形状确认缺失字段 `y` 是可选属性。

## 3. NIR 形状

```zsh
# 导出通过验证的 NIR，检查省略字段的 wrap 与可选字段读取。
go run ./cmd/tynel dump nir tests/source/testdata/optional-property.ts
```

`makeOption` 的节选（省略位置字段）：

```json
{"op":"let","name":"_tmp_4","value":{"op":"param","name":"x"}},
{"op":"wrap","name":"_tmp_5","value":{"op":"undefined"},"type":8},
{"op":"object","name":"_tmp_6","type":9,"fields":[
  {"name":"x","value":{"op":"local","name":"_tmp_4"}},
  {"name":"y","value":{"op":"local","name":"_tmp_5"}}
]},
{"op":"return","value":{"op":"local","name":"_tmp_6"}}
```

`boxOption` 的非空分支：

```json
{"op":"unwrap","name":"_tmp_22","value":{"op":"local","name":"_tmp_21"},"type":9},
{"op":"let","name":"_tmp_23","value":{"op":"field","name":"y","operand":{"op":"local","name":"_tmp_22"}}}
```

可选字段 `y` 读出的已经是 `number | undefined`，`select` 的 then 分支直接使用这个局部值，不再 `wrap` 第二层；else 分支只装箱 `undefined`。

## 4. 原生输出

```zsh
# 构建并运行正向用例。
go run ./cmd/tynel run tests/source/testdata/optional-property.ts

# 源码回归；optional-property 用例同时与 Node 22 的 shared 输出逐字节对照。
go test ./tests/source -run 'TestPrograms/optional-property$|TestErrors/optional-property|TestNodeReference/optional-property$' -v
```

实际输出：

```text
-1
3
false
true
-4
-2
6
none
hi
-3
10
12
-1
```

覆盖：

- `getY(a)` 在省略 `y` 时得到 -1，`getY(b)` 得到 3；
- `hasY` 用 `o.y !== undefined` 区分缺失与存在；
- `makeOption(4).y` 读取返回对象省略的字段，得到 undefined，`?? -4` 后为 -4；
- `maybeY(undefined)` 走左侧空值分支得到 -2，`maybeY({x:5,y:6})` 得到 6；
- `firstNote` 的数组元素省略 `note` 时得到 `none`，提供时得到 `hi`；
- `boxOption` 的嵌套可选属性 `option?: Option` 在省略时得到 -3，提供时 `option.y` 得到 10；
- `copy` 把已有的 `o.y` 联合值写回可选字段，得到 12 和 -1，证明联合值可以直接作为可选字段的输入。

`TestNodeReference/optional-property` 通过，本机 Node 22 的输出与黄金输出逐字节一致。

## 5. 负向用例

```zsh
go run ./cmd/tynel check tests/source/testdata/errors/optional-property-undefined.ts --diagnostics=json
go run ./cmd/tynel check tests/source/testdata/errors/optional-property-multi.ts --diagnostics=json
go run ./cmd/tynel check tests/source/testdata/errors/optional-property-print.ts --diagnostics=json
```

实际结果：

| 用例 | 退出状态 | 诊断 |
| --- | --- | --- |
| `optional-property-undefined.ts` | 3 | `cap.bad-type`：显式 `undefined` 字段值仍拒绝 |
| `optional-property-multi.ts` | 3 | `cap.bad-type`：可选属性类型不是两成员 `T \| undefined` |
| `optional-property-print.ts` | 3 | `cap.bad-console-call`：可选属性读取的联合不能直接输出 |

## 6. 全量检查

```zsh
gofmt -l compiler/capability compiler/lower compiler/nir bridge/go/gc
git diff --check
go test -p 1 -count=1 ./compiler/... ./cmd/... ./internal/... ./tests/...
./bridge/go/build
./bridge/go/check
./bridge/tsgo/check
```

结果：`gofmt` 无输出；`git diff --check` 无输出；全量 Go 测试串行通过；bridge 构建成功；`bridge/go/check` 16 项全部通过；`bridge/tsgo/check` 全部通过。bridge 与 NIR 代码有改动，检查前已重新构建；适配层没有改动。

## 7. 实现边界

- 可选属性存储为固定字段，类型是 `T | undefined`；缺失字段由对象字面量补 `wrap undefined`。
- 字面量按目标形状构造；没有目标形状且自身类型带可选属性时，省略字段同样会补 `undefined`。
- `o.y` 与 `o?.y` 都得到 `T | undefined`；`o?.y` 的非空分支直接复用字段联合，不重复装箱。
- 显式 `undefined` 字段值、字段写入、`y?: number | null` 这类多成员可选类型、递归对象和结构性放宽仍拒绝。
- 嵌套可选链、多成员联合和精确可选属性语义留到后续切片。
