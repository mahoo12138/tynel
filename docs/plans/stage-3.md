# Stage 3 实施计划：核心 TypeScript 语法覆盖

> 状态：S3.1 空值合并 `??`、S3.2 经典 `for` 循环、S3.3 尾部可选参数、S3.4 块体匿名函数、S3.5 可选链 `?.`、S3.6 可选元素访问 `?.[]`、S3.7 可选调用 `?.()`、S3.8 数组 `for...of`、S3.9 可选属性、S3.10 `do...while`、S3.11 循环标签与 S3.12 复合赋值与自增自减已实现并通过验收；其他工作包仅为候选顺序，尚未开始
> 前置：Stage 2 已提交（`0e4f412`、`bfeddc9`、`3fc9302`、`6dfcfb7`、`728d053`）
> 路线图：[ROADMAP.md](../../ROADMAP.md) Stage 3
> 关联：[兼容性矩阵](../language/compatibility.md)、[操作支持表](../reference/support.md)、[联合与空值 RFC](../language/semantics/unions-null.md)

## 1. 阶段目标

Stage 3 扩展语法入口，让 Tynel 能写更接近日常 TypeScript 的程序，同时坚持一条规则：能力只有在语法、Tynel 类型规则、NIR 降低和原生运行四层都通过验收后，才从 `rejected` 变成 `supported`。

本阶段不追求完整 TypeScript。每个工作包选择一个可运行切片，先覆盖最常用的形态，再按证据扩展。

## 2. 当前基础与缺口

已具备：

- 可空联合 `T | null` / `T | undefined`、`wrap` / `unwrap` / `is`、空值比较和前端控制流缩窄；
- 标量、字符串、静态对象、数组/元组和函数值的类型表与原生表示；
- `select` 分支、短路和求值顺序的降低基础设施；
- NIR schema 3、Runtime ABI v1 和源码到原生的回归集合。

主要缺口：

- `??` 已在 S3.1 落地，`?.` 的对象字段、`length`、数组 `?.[]` 和可空函数值 `?.()` 已在 S3.5–S3.7 落地，可选属性已在 S3.9 落地；嵌套链、多成员联合和显式 `undefined` 字段值尚未设计；
- 经典 `for` 已在 S3.2 落地，同质数组的 `for...of` 已在 S3.8 落地，`do...while` 已在 S3.10 落地，循环标签已在 S3.11 落地；`for...in` 和字符串/元组迭代尚未设计；
- 参数必须全部必填，函数表达式和闭包捕获仍拒绝；
- 字面量类型、`typeof` / `in` 缩窄没有 Tynel 规则。

## 3. 工作包

| ID | 工作包 | 依赖 | 交付物 | 主要验收 |
| --- | --- | --- | --- | --- |
| S3.1 | 空值合并 `??` | Stage 2；S2.4 | 可空联合与具体值上的 `??`；单次求值、右侧惰性、NIR 复用 `select` / `is` / `unwrap` | 正向/负向源码用例、原生输出、Node 对照、验收记录 |
| S3.2 | 经典 `for` 循环 | S3.1 | `for (let i = 0; cond; i = i + 1)`；循环变量作用域；`break` / `continue` 复用现有跳转 | 循环边界、嵌套、提前返回和未实现写法的拒绝 |
| S3.3 | 尾部可选参数 | S3.1 | `b?: T`、调用点省略或显式 `undefined`、可空联合参数类型 | 省略参数、显式 `undefined`、多个尾部可选参数与默认参数拒绝 |
| S3.4 | 块体箭头与匿名函数表达式 | S3.1 | 块体函数体、匿名函数表达式、无捕获提升 | 块内局部值、`if` / `for`、返回函数值和捕获拒绝 |
| S3.5 | 可选链 `?.` | S3.1–S3.4 | `obj?.field`、`s?.length`、`arr?.length` 与结果联合 | 左侧单次求值、空值分支、`?.[]` / `?.()` 拒绝 |
| S3.6 | 可选元素访问 `?.[]` | S3.5 | 数组 `xs?.[i]`、下标惰性求值与结果联合 | null/undefined 分支、下标不执行、元组/多成员结果拒绝 |
| S3.7 | 可选调用 `?.()` | S3.5–S3.6 | 可空函数值 `fn?.(args)`、实参惰性求值与结果 `R \| undefined` | 实参不执行、调用表达式被调用者、`void` 函数/非联合左侧/多成员结果拒绝 |
| S3.8 | 数组 `for...of` | S3.2；S3.6 | `for (const x of xs)`、单次求值、隐藏下标与 `break` / `continue` | 空数组、嵌套、元素类型、循环变量作用域与未实现迭代对象拒绝 |
| S3.9 | 可选属性 | S2.2；S3.1；S3.5 | `y?: T`、省略字段的对象字面量、`o.y` / `o?.y` 与 `T \| undefined` 结果 | 省略/显式字段、嵌套可选属性、目标形状字面量与未实现形状拒绝 |
| S3.10 | `do...while` | S3.2 | `do { body } while (cond)`、至少执行一次、条件每轮重算与 `continue` 前的条件检查 | 零次与多次、`break` / `continue`、条件副作用与未实现写法拒绝 |
| S3.11 | 循环标签 | S3.2；S3.8；S3.10 | `outer: for/for...of/while/do...while`、带标签 `break` / `continue`、栈式标签 | 跨层跳出、continue 的更新与条件步骤、块标签拒绝 |
| S3.12 | 复合赋值与自增自减 | 04.02；S3.2；S3.11 | 独立语句与 `for` 更新中的 `+=` / `-=` / `*=` / `/=` 与 `++` / `--`、字符串 `+=` 拼接 | 算术与字符串复合赋值、右侧副作用、`for` 更新与 `continue`、未实现写法拒绝 |

工作包顺序是建议，不是承诺。只有当前工作包的计划和验收写清楚后才开始下一个。

## 4. S3.1 第一个切片：空值合并 `??`

> 状态：已实现；实际命令、输出和边界见 [S3.1 验收记录](../validation/s3-01-nullish-coalescing.md)。

### 4.1 范围

支持：

- `value ?? fallback`，其中 `value` 是 `T | null`、`T | undefined`，或已经是非空具体类型；
- `fallback` 可赋给 `T`；
- 结果类型是 `T`；
- 左侧只求值一次；左侧非空时不求值右侧；
- 左侧是可空联合且前端已缩窄成具体类型时，仍按存储的联合值做运行时标签检查；
- 右侧可以是带副作用的调用，未选中时不得执行；
- 与 `return`、`const` / `let`、实参、算术和三元式组合。

不支持：

- `?.` 和可选链；
- 多成员联合左侧（如 `number | string | null`）；
- 裸 `null` / `undefined` 字面量作为左侧；
- 右侧类型不能赋给左侧可执行成员；
- 联合值直接输出。

### 4.2 能力检查

文件：`compiler/capability/capability.go`

- 在 `node` 的 `BinaryExpression` 分支中，`len(n.Children) == 2` 之后识别 `n.Op == "??"`，调用 `c.nullishCoalesce(n)`；
- `nullishCoalesce` 复用 `nullableUnion` / `assignableTo` / `nullishKind`：
  - 标识符优先按声明的存储类型判断，引用处可能已被前端缩窄成成员或空值；
  - 存储或表达式类型是可空联合时取可执行成员，多成员联合报 `cap.bad-type`；
  - 非联合且 `nullishKind` 为真时，说明是裸空值或没有联合存储，报 `cap.bad-type`；
  - 其余非空具体类型直接作为结果类型；
  - 右侧必须能赋给结果类型，否则报 `cap.bad-type`；
  - 两侧都继续走 `c.node`，未选中分支同样检查。

### 4.3 降低

文件：`compiler/lower/lower.go`

- `BinaryExpression` 分派在 `&&` / `||` 之前识别 `??`，调用 `l.nullish(n, sc, depth)`；
- `nullish`：
  1. 用 `valueReadType` 取读取类型；若为联合，找出唯一的空值成员和可执行成员，否则报 `lower.bad-type`；
  2. 左侧按存储值求值一次并物化成临时值。标识符需要绕开 `narrowedRead`，直接读取联合局部值或参数，避免先把联合拆箱；
  3. 生成 `not(is <空值成员> left)` 作为条件；
  4. 选中分支 `unwrap` 左侧联合值，未选中分支用 `valueAs` 把右侧降成可执行成员；
  5. 用 `select` 绑定结果，返回 `local`；
- 左侧已经是具体类型时，结果就是左侧值，右侧不求值；
- 不新增 NIR 操作，`SchemaVersion` 不变。

### 4.4 测试

- `tests/source/testdata/nullish.ts`：覆盖 `number | null`、`string | undefined`、左右副作用顺序、右侧惰性、嵌套 `??`、`return` / 实参 / 算术组合和缩窄后的 `??`；
- `tests/source/testdata/errors/nullish-right.ts`：右侧不能赋给可执行成员，`cap.bad-type`；
- `tests/source/testdata/errors/nullish-multi.ts`：多成员联合存储的左侧，`cap.bad-type`；
- `tests/source/testdata/cases.json` 与 `tests/source/reference.json` 登记正向用例并锁定 Node 对照；
- NIR 不新增操作，验证器无需改动；`select` / `is` / `unwrap` 已有测试。

### 4.5 文档

- 本计划；
- `docs/language/semantics/unions-null.md`：`??` 的语义、表示和验收；
- `docs/reference/support.md`、`docs/language/compatibility.md`、`docs/reference/capability.md`：更新 `??` 状态；
- `docs/reference/lowering.md`：说明 `??` 的 `select` / `is` / `unwrap` 降低；
- `docs/validation/s3-01-nullish-coalescing.md`：记录实际命令、输出和边界。

### 4.6 验收命令

```zsh
# Go 代码格式与空白检查。
gofmt -l compiler/capability compiler/lower
git diff --check

# 目标包与全量回归。
go test ./compiler/nir ./compiler/capability ./compiler/lower
go test ./compiler/... ./cmd/... ./internal/... ./tests/...

# 前端与后端基线，没有改 bridge 也要确认未受影响。
./bridge/go/check
./bridge/tsgo/check
```

### 4.7 完成标准

- 正向程序有原生输出，并与 Node 22 的 `shared` 输出逐字节一致；
- 负向用例给出稳定能力错误码，而不是内部故障；
- 全量 Go 测试、`bridge/go/check` 和 `bridge/tsgo/check` 通过；
- 支持表、兼容性矩阵和能力文档同步，不声称完整 TypeScript 兼容。

## 5. S3.2 第一个切片：经典 `for` 循环

> 状态：已实现；实际命令、输出和边界见 [S3.2 验收记录](../validation/s3-02-for-loop.md)。

### 5.1 范围

支持：

- `for (let i = 0; i < n; i = i + 1) { ... }`；
- 初始化必须是单个 `let` 声明，并带初始值；
- 条件必须存在且为 `boolean`；
- 更新可选，只支持简单赋值 `i = ...`；
- 循环变量只在 `for` 头部、条件和循环体内可见，循环结束后不可见；
- `break` 跳过更新，`continue` 先执行更新再检查条件；
- 嵌套 `for` / `while`，以及循环内的 `return`。

不支持：

- 表达式初始化（`for (i = 0; ...)`）；
- `const` / `var` 循环变量和一次声明多个变量；
- `i++` / `i--` 与复合赋值更新；
- 省略条件（`for (;;)`）和省略初始化；
- `for...of`、`for...in`；
- 模块级 `for`。

### 5.2 能力检查

文件：`compiler/capability/capability.go`

- 在 `ForStatement` 分支要求函数体、3 或 4 个子节点、单个 `let` 初始化、`boolean` 条件；
- 更新存在时要求 `BinaryExpression` 的 `=`，并复用 `assignment` 检查目标可变性和类型；
- 循环体按普通语句检查，进入和退出时维护 `loopDepth`。

### 5.3 降低

文件：`compiler/lower/lower.go`

- 初始化降成一条 `let`，循环变量使用带 `$forN` 后缀的 NIR 名字，避免与循环后的同名局部值冲突；
- 条件与准备语句放进 `while` 的 `Cond` / `CondPre`；
- 循环体末尾追加更新语句；
- 循环帧记录更新表达式；`continue` 在跳转前先降低一次更新，保证更新执行且只执行一次；
- NIR 不新增操作。

### 5.4 测试与文档

- `tests/source/testdata/for.ts`：求和、跳过、提前退出、嵌套、循环后同名局部值、倒序和零次循环；
- 负向：表达式初始化、`const` 循环变量、`i++`、一次多个声明、`for...of`；
- 更新 `docs/reference/support.md`、`docs/language/compatibility.md`、`docs/reference/capability.md`、`docs/reference/lowering.md` 与 `README.md`；
- 新增 `docs/validation/s3-02-for-loop.md`。

### 5.5 完成标准

- 正向输出与 Node 22 逐字节一致；
- `continue` 的更新语义有原生证据；
- 未实现写法给出稳定能力错误码；
- 全量测试和 bridge 检查通过。

## 6. S3.3 第一个切片：尾部可选参数

> 状态：已实现；实际命令、输出和边界见 [S3.3 验收记录](../validation/s3-03-optional-parameters.md)。

### 6.1 范围

支持：

- `function f(a: number, b?: number): ...`，可选参数只能出现在必填参数之后；
- 参数类型是 `T | undefined`，函数体用 `??` 或 `b === undefined` 处理；
- 调用点省略尾部可选参数，降低器补 `undefined`；
- 显式传 `undefined`，与省略等价；
- 多个连续尾部可选参数；
- 可选参数与 `??`、空值比较、循环和普通返回值组合。

不支持：

- 默认参数（`b: number = 1`）；
- 泛型函数的可选参数；
- 函数类型、函数值和间接调用中的可选参数；
- 剩余参数。

### 6.2 能力检查

- 声明侧允许 `Optional`，但要求类型解析后是 `T | undefined`；
- `HasDefault` 继续按 `cap.unsupported-parameter` 拒绝；
- 泛型函数的可选参数按 `cap.unsupported-parameter` 拒绝；
- 调用侧继续复用 `frontend.Arity`，接受「必填个数到形参总数」之间的实参。

### 6.3 降低

- 直接调用按 `Arity` 检查实参个数；
- 已给实参按源码顺序降低；
- 省略的尾部可选参数补 `wrap undefined` 临时值，类型来自参数声明的可空联合；
- 间接调用仍要求实参个数完全匹配，因为函数类型里的可选参数尚未开放；
- NIR 不新增操作。

### 6.4 测试与文档

- `tests/source/testdata/optional.ts`：省略、显式 `undefined`、多个可选参数、字符串可选参数与 `??`；
- `errors/default-parameter.ts` 继续验证默认参数拒绝；
- `errors/optional-parameter.ts` 改测泛型函数的可选参数；
- 更新支持表、兼容性矩阵、能力检查、事实说明、降低器和 README；
- 新增 `docs/validation/s3-03-optional-parameters.md`。

### 6.5 完成标准

- 正向输出与 Node 22 逐字节一致；
- 省略和显式 `undefined` 生成相同结果；
- 默认参数和泛型可选参数给出稳定能力错误码；
- 全量测试和 bridge 检查通过。

## 7. S3.4 第一个切片：块体箭头与匿名函数表达式

> 状态：已实现；实际命令、输出和边界见 [S3.4 验收记录](../validation/s3-04-block-functions.md)。

### 7.1 范围

支持：

- 无捕获的块体箭头：`(x: number): number => { ... }`；
- 无捕获的匿名函数表达式：`function (x: number): number { ... }`；
- 块体内的 `const` / `let`、`if`、经典 `for`、赋值和 `return`；
- 匿名函数作为局部值、参数、返回值和调用目标；
- 非 `void` 结果。

不支持：

- 闭包捕获外层局部值；
- `void` 箭头和 `void` 函数表达式；
- 命名嵌套函数声明、方法、`this` 和 `arguments`；
- 函数值身份比较和输出。

### 7.2 事实

- 适配层显式收录箭头函数和函数表达式的函数体；函数体的 Block 不会被通用的语句遍历当成普通语句。
- 模块级 `const` 的初始化表达式可能是匿名函数，其中的局部声明也要在转骨架前登记，否则 `Decl` 会是 0。

### 7.3 能力检查与降低

- 箭头函数和函数表达式共用 `anonymousFunction`：检查函数类型、参数、捕获和函数体；
- 块体把 `resultType`、`inFunction` 和 `loopDepth` 切换到匿名函数自己的上下文；
- 降低复用 `liftArrow`：表达式体包成 `return`，块体走 `l.block`，提升成 `_arrow_N` 后用 `func` 引用；
- NIR 不新增操作。

### 7.4 测试与文档

- `tests/source/testdata/function-block.ts`：块体箭头、函数表达式、块内 `for` / `let`、返回函数值、回调和无捕获局部值；
- 负向：`void` 块体箭头、函数表达式捕获外层局部值；
- 更新函数 RFC、支持表、兼容性矩阵、能力检查、降低器和 README；
- 新增 `docs/validation/s3-04-block-functions.md`。

### 7.5 完成标准

- 正向输出与 Node 22 逐字节一致；
- 块内局部值、循环和返回路径有原生证据；
- 捕获和 `void` 匿名函数给出稳定能力错误码；
- 全量测试和 bridge 检查通过。

## 8. S3.5 第一个切片：可选链 `?.`

> 状态：已实现；实际命令、输出和边界见 [S3.5 验收记录](../validation/s3-05-optional-chaining.md)。

### 8.1 范围

支持：

- `obj?.field`，其中 `obj` 是 `T | null` / `T | undefined`，`field` 是对象的必填属性；
- `s?.length` 与 `arr?.length`；
- 结果类型是 `T | undefined`；
- 左侧只求值一次；空值分支不求值字段访问；
- 与 `??`、条件、返回值和参数组合。

不支持：

- 可选元素访问 `?.[]`；
- 可选调用 `?.()`；
- 嵌套可选链和多成员结果（如 `number | null | undefined`）；
- 可选属性；
- 左侧已经是非空具体类型的 `?.`。

### 8.2 事实

适配层把 `QuestionDotToken` 记成 `op: "?."`，能力检查和降低不再从类型反推语法。可选调用不登记成普通直接调用，避免事实校验把联合类型的被调用者当成内部故障。

### 8.3 能力检查与降低

- 能力检查优先按标识符的存储类型判断左侧是否可空联合；结果必须是 `T | undefined`；
- 对象字段要求属性存在、必填，且属性类型等于结果的可执行成员；
- `length` 只接受 string 或数组，结果成员必须是 `number`；
- 降低复用 `is`、`select`、`unwrap`、`wrap`、`field`、`strlen` 和 `len`，不新增 NIR 操作；
- 左侧先物化成临时值；非空分支拆箱后取字段/长度并装箱，空值分支装箱 `undefined`。

### 8.4 测试与文档

- `tests/source/testdata/optional-chain.ts`：对象字段、string/数组 `length`、左侧单次求值、可变存储联合与 `??`；
- 负向：`?.[]`、`?.()`、非联合左侧、多成员结果；
- 更新联合语义、支持表、兼容性矩阵、能力检查、降低器、事实说明和 README；
- 新增 `docs/validation/s3-05-optional-chaining.md`。

### 8.5 完成标准

- 正向输出与 Node 22 逐字节一致；
- 空值和非空分支都有原生证据；
- 未实现的可选链形状给出稳定能力错误码；
- 全量测试和 bridge 检查通过。

## 9. S3.6 第一个切片：可选元素访问 `?.[]`

> 状态：已实现；实际命令、输出和边界见 [S3.6 验收记录](../validation/s3-06-optional-index.md)。

### 9.1 范围

支持：

- `xs?.[i]`，左侧是 `T[] | null` / `T[] | undefined`；
- 下标是 `number`；
- 结果类型 `T | undefined`；
- 左侧只求值一次；左侧为空时下标表达式不执行；
- 与 `??`、条件、参数和返回值组合。

不支持：元组可选元素访问、字符串索引、非空具体类型左侧、多成员结果、嵌套链和 `?.()`。

### 9.2 能力检查与降低

- 左侧按存储类型是可空联合，可执行成员必须是数组；下标是 `number`；结果必须是 `T | undefined`；
- 降低把左侧物化成临时值，`is` 判断空值；非空分支先 `unwrap`，再在分支内求值下标并生成 `index`，最后装箱；空值分支只装箱 `undefined`；
- 下标求值放在 `select` 的 then 块里，因此左侧为空时不会执行；
- NIR 不新增操作。

### 9.3 测试与文档

- `tests/source/testdata/optional-index.ts`：数字/字符串数组、null/undefined 左侧、下标惰性与单次求值；
- 负向：元组、非空左侧、多成员结果；
- 更新联合语义、支持表、兼容性矩阵、能力检查、降低器和 README；
- 新增 `docs/validation/s3-06-optional-index.md`。

### 9.4 完成标准

- 正向输出与 Node 22 逐字节一致；
- 空值分支不执行下标有原生证据；
- 未实现的可选元素形状给出稳定能力错误码；
- 全量测试和 bridge 检查通过。

## 10. S3.7 第一个切片：可选调用 `?.()`

> 状态：已实现；实际命令、输出和边界见 [S3.7 验收记录](../validation/s3-07-optional-call.md)。

### 10.1 范围

支持：

- `fn?.(args)`，`fn` 是 `F | null` / `F | undefined`，`F` 是非 `void` 结果函数类型；
- 实参个数与函数类型完全匹配；
- 结果类型是 `R | undefined`，`R` 是函数返回类型；
- 被调用者只求值一次；左侧为空时实参不求值；
- 与 `??`、`const`、比较、调用表达式被调用者和返回值组合。

不支持：`void` 函数值、非联合左侧、嵌套可选链、多成员结果和函数类型里的可选参数。

### 10.2 能力检查与降低

- 被调用者优先按标识符的存储类型判断可空联合，可执行成员必须是函数类型；结果必须是 `R | undefined`；
- 实参按函数类型的参数表逐个核对，但只有非空分支执行；
- 降低把被调用者物化成临时值，`is` 判断空值；非空分支先 `unwrap` 函数值，再在分支内降低实参并生成 `invoke`，结果装箱；空值分支只装箱 `undefined`；
- NIR 不新增操作。

### 10.3 测试与文档

- `tests/source/testdata/optional-call.ts`：省略/有实参、实参惰性、调用表达式被调用者、`null`/`undefined` 左侧、`??` 与比较组合；
- 负向：`void` 函数值、非联合左侧、多成员结果；
- 更新联合语义、支持表、兼容性矩阵、能力检查、降低器和 README；
- 新增 `docs/validation/s3-07-optional-call.md`。

### 10.4 完成标准

- 正向输出与 Node 22 逐字节一致；
- 空值分支不执行实参有原生证据；
- 未实现的可选调用形状给出稳定能力错误码；
- 全量测试和 bridge 检查通过。

## 11. S3.8 第一个切片：数组 `for...of`

> 状态：已实现；实际命令、输出和边界见 [S3.8 验收记录](../validation/s3-08-for-of.md)。

### 11.1 范围

支持：

- `for (const x of xs)` 与 `for (let x of xs)`，`xs` 是同质数组；
- 可迭代对象只求值一次；
- 循环变量类型与数组元素类型一致；`const` 只读，`let` 可在循环体内重新赋值；
- 空数组、字符串元素、对象元素、嵌套 `for...of`、`break` / `continue` / `return`；
- 与赋值、条件、函数调用和返回值组合。

不支持：字符串、元组、`var` 循环变量、解构模式、`for...in`、`for await` 和自定义迭代协议。

### 11.2 能力检查与降低

- 循环变量必须是单个 `const` 或 `let` 声明，声明类型等于数组元素类型；
- 可迭代对象必须解析成数组，表达式本身按普通值检查；
- 降低把可迭代对象物化成临时数组，生成隐藏的可变下标；条件为 `index < len(array)`，循环体开头用 `index` 读出元素并绑定 `x$forN`，末尾递增下标；
- 隐藏下标的递增同时登记在循环栈里，`continue` 跳转前补执行；
- NIR 不新增操作。

### 11.3 测试与文档

- `tests/source/testdata/for-of.ts`：数字/字符串/对象数组、空数组、嵌套、`break` / `continue`、可迭代对象单次求值与 `let` 循环变量；
- 负向：字符串、元组、`var` 循环变量；
- 更新支持表、兼容性矩阵、能力检查、降低器和 README；
- 新增 `docs/validation/s3-08-for-of.md`。

### 11.4 完成标准

- 正向输出与 Node 22 逐字节一致；
- `continue` 先递增下标的语义有原生证据；
- 未实现的迭代对象给出稳定能力错误码；
- 全量测试和 bridge 检查通过。

## 12. S3.9 第一个切片：可选属性

> 状态：已实现；实际命令、输出和边界见 [S3.9 验收记录](../validation/s3-09-optional-properties.md)。

### 12.1 范围

支持：

- 接口/对象类型里的 `y?: T`，存储为 `T | undefined`；
- `o.y` 读取可选属性，结果 `T | undefined`；
- `o?.y`，对象可空且字段可选时结果仍是 `T | undefined`；
- 对象字面量省略可选字段，降低器补 `wrap undefined`；
- 注解变量、函数返回值、函数实参、数组元素和嵌套对象字段上的目标形状字面量；
- 与 `??`、空值比较、对象身份和可选链组合。

不支持：显式 `undefined` 作为字段值、字段写入、可选属性类型本身是多成员联合（`y?: number | null`）、递归对象和结构性放宽。

### 12.2 能力检查与降低

- `objectProblem` 允许可选属性，但要求其类型恰好是两成员 `T | undefined`；
- `objectField` 允许读取可选属性，结果类型与字段的联合类型一致；
- `optionalAccess` 对可选字段走单独路径，结果 `T | undefined`；
- 对象字面量按目标形状检查：已给字段必须存在并匹配，缺失字段只能是可选属性；
- 降低在 `valueAs` 里按目标形状构造对象/数组字面量；`objectLiteralAs` 为省略的可选字段生成 `wrap undefined`，其余字段按属性类型装箱；
- 可选字段读取本身已经是联合，`optionalAccess` 的非空分支直接绑定，不再 `wrap` 第二层；
- NIR 不新增操作。

### 12.3 测试与文档

- `tests/source/testdata/optional-property.ts`：省略字段、`o.y`、`o?.y`、嵌套可选属性、数组元素、目标形状字面量与 `??` 组合；
- 负向：显式 `undefined` 字段值、多成员可选属性类型、可选属性结果直接输出；
- 更新对象 RFC、支持表、兼容性矩阵、能力检查、降低器、NIR 与 bridge 说明和 README；
- 新增 `docs/validation/s3-09-optional-properties.md`。

### 12.4 完成标准

- 正向输出与 Node 22 逐字节一致；
- 省略字段读取为 `undefined` 有原生证据；
- 未实现的可选属性形状给出稳定能力错误码；
- 全量测试和 bridge 检查通过。

## 13. S3.10 第一个切片：`do...while`

> 状态：已实现；实际命令、输出和边界见 [S3.10 验收记录](../validation/s3-10-do-while.md)。

### 13.1 范围

支持：

- `do { body } while (cond)`，循环体至少执行一次；
- 条件必须是 `boolean`，每轮结尾重新求值；
- `break` 直接退出，`continue` 先检查条件再决定是否进入下一轮；
- 条件里的调用等副作用每次执行一次；
- 与赋值、`if`、嵌套循环和 `return` 组合。

不支持：模块级 `do...while` 和条件不是 `boolean` 的写法。

### 13.2 能力检查与降低

- 能力检查把 `DoStatement` 从拒绝列表移到独立检查：循环体至少一次，条件必须是 `boolean`；
- 降低不新增 NIR 操作：生成 `while (true)`，循环体末尾求值条件并用 `if (!cond) break` 退出；
- 循环栈记录尾部条件；`continue` 在跳转前先降低一次条件检查，条件为假时直接 `break`，否则回到循环开头；
- `break` 和 `return` 跳过尾部条件。

### 13.3 测试与文档

- `tests/source/testdata/do-while.ts`：至少一次、正常多轮、`continue` 条件检查、`break`、条件副作用和零次边界；
- 负向：条件不是 `boolean`、模块级 `do...while`；
- 更新支持表、兼容性矩阵、能力检查、降低器、可变性与 README；
- 新增 `docs/validation/s3-10-do-while.md`。

### 13.4 完成标准

- 正向输出与 Node 22 逐字节一致；
- `continue` 仍检查尾部条件有原生证据；
- 未实现的写法给出稳定能力错误码；
- 全量测试和 bridge 检查通过。

## 14. S3.11 第一个切片：循环标签

> 状态：已实现；实际命令、输出和边界见 [S3.11 验收记录](../validation/s3-11-labeled-loops.md)。

### 14.1 范围

支持：

- 标签放在 `while`、`do...while`、经典 `for` 和 `for...of` 上；
- `break outer;` 结束外层循环；
- `continue outer;` 跳到外层循环的下一轮入口，先执行该循环的更新表达式、`for...of` 隐藏下标递增或 `do...while` 尾部条件；
- 栈式标签 `a: b: for (...)`，两个标签指向同一个循环；
- 与嵌套循环、`return`、赋值和条件组合。

不支持：块标签、`if` 标签、模块级标签循环、未知标签和循环外的 `break` / `continue`。

### 14.2 能力检查与降低

- 能力检查维护当前函数的标签栈；`LabeledStatement` 只接受内层为标签语句或四种循环，其他形状报 `cap.unsupported-syntax`；
- 带标签跳转在标签栈里由内向外查找，未知标签报 `cap.bad-label`；无标签跳转仍由 `loopDepth` 约束；
- 降低器在标签语句降低内层循环前登记标签，循环构造器建立循环帧时消费，`loopFrame` 记录标签列表；
- 跳转先解析目标循环帧：无标签取栈顶，有标签从循环栈由内向外找；
- `continue` 的更新、下标递增与尾部条件检查抽成共享步骤，按目标循环执行；`break` 不执行这些步骤；
- NIR 不新增操作；验证器把跳转目标检查放宽为「目标在循环栈里」，不再要求最内层；
- bridge 只在循环被跳转指向时生成 Go 标签，带标签的 `break` / `continue` 用 `ir.NewBranchStmt` 的 label 指向外层 `for`。

### 14.3 测试与文档

- `tests/source/testdata/labeled-loop.ts`：嵌套经典 `for` 的跨层 `break` / `continue`、`while` 标签、`do...while` 标签、栈式双标签、嵌套 `for...of` 的跨层跳转；
- 负向：块标签、模块级标签循环；
- `bridge/go/testdata/labeled-jump.nir.json`：手写 NIR 的跨层跳转与 Go 标签生成；
- 更新支持表、兼容性矩阵、能力检查、降低器、跳转说明、bridge 说明和 README；
- 新增 `docs/validation/s3-11-labeled-loops.md`。

### 14.4 完成标准

- 正向输出与 Node 22 逐字节一致；
- `continue outer` 执行目标循环的更新或条件步骤有原生证据；
- 块标签与模块级标签循环给出稳定能力错误码；
- 全量测试和 bridge 检查通过。

## 15. S3.12 第一个切片：复合赋值与自增自减

> 状态：已实现；实际命令、输出和边界见 [S3.12 验收记录](../validation/s3-12-compound-assign-inc-dec.md)。

### 15.1 范围

支持：

- 独立语句与经典 `for` 更新中的 `x += expr`、`x -= expr`、`x *= expr`、`x /= expr`；
- `+=` 支持两个 `number` 加法或两个 `string` 拼接；`-=`、`*=`、`/=` 支持两个 `number`；
- 独立语句与经典 `for` 更新中的 `x++`、`++x`、`x--`、`--x`（目标为 `number` 类型的可变 `let`）；
- 右侧表达式带副作用时先执行准备语句，再计算新值并写回目标 `let`；
- `for` 循环里的无标签 `continue` 与带标签 `continue outer` 在跳转前补执行上述更新。

不支持：表达式值位置的复合赋值与自增自减（如 `const y = x++`、`const y = (x += 1)`）、`%=` / `&&=` / `??=` 等其他复合赋值、字符串与数字混用的 `+=`、对象字段或数组元素上的复合赋值与自增自减。

### 15.2 能力检查与降低

- 能力检查在 `ExpressionStatement` 与 `ForStatement` 的更新位置识别 `+=`、`-=`、`*=`、`/=` 和前/后缀 `++`、`--`；
- 目标复用 `mutableTarget`：必须是 `Identifier` 且指向本文件的 `DeclLet`；
- `+=` 要求目标声明类型为 `number` 或 `string` 且右侧同类型；`-=`、`*=`、`/=` 与 `++`、`--` 要求目标与操作数为 `number`；
- 出现在值位置时：`+=` / `-=` / `*=` / `/=` 报 `cap.assignment-value`，`++` / `--` 报 `cap.inc-dec`；未实现的复合赋值继续报 `cap.compound-assignment`；
- 降低器不新增 NIR 操作：先执行右侧准备语句，再用 `binary` 或 `concat` 组合 `local(x)` 与右侧值（或常量 `1`），最后生成 `set` 写回；
- `forUpdate` 统一分派简单赋值、复合赋值与自增自减，`continueSteps` 自动复用。

### 15.3 测试与文档

- `tests/source/testdata/compound-assign.ts`：算术链、右侧调用副作用、字符串 `+=` 拼接、独立 `++` / `--`、`for` 更新与无标签/带标签 `continue`；
- 负向：未实现复合赋值 `%=`（`cap.compound-assignment`）、字符串加数字 `s += 1`（`cap.bad-type`）、表达式位置 `x++`（`cap.inc-dec`）、对象属性 `c.value++`（`cap.assign-target`）；
- 更新支持表、兼容性矩阵、能力检查、降低器、可变性与 README；
- 新增 `docs/validation/s3-12-compound-assign-inc-dec.md`。

### 15.4 完成标准

- 正向输出与 Node 22 逐字节一致；
- 右侧副作用顺序与 `continue` 更新有原生证据；
- 未实现写法给出稳定能力错误码；
- 全量测试和 bridge 检查通过。

## 16. 明确不在本阶段

- 类、继承、装饰器；
- 异常、`async` / `await`、Promise；
- npm、Node API 和完整 JavaScript 运行时；
- 条件类型、映射类型和高级类型运算；
- 多后端与跨平台承诺。

## 17. 主要风险

- `??` 与 `?.`（包括 `?.(args)` 的实参）都要求短路；把左侧或实参提前求值会悄悄改变副作用次数；
- 前端缩窄后的类型和存储联合类型不一致，降低必须按存储值检查标签；
- 多成员联合一旦放开，会同时影响标签布局、缩窄和输出；
- 循环、闭包和可选参数都会引入新的作用域或调用约定，不能借 `??` 顺手放开；
- `for...of` 的可迭代对象必须只求值一次；隐藏下标和 `len` 放错作用域会让空数组或副作用次数出错；
- 可选属性的缺失与显式 `undefined` 必须区分；对象字面量必须按目标形状构造，否则省略字段会留下空的联合指针；
- `do...while` 的 `continue` 必须先执行尾部条件；直接跳回循环开头会跳过条件并多执行一轮循环体。
