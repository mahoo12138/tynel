# 声明身份与事实

本页说明编译器从 TypeScript 前端拿到什么：声明、引用、调用和表达式类型，以及为什么每条声明需要一个 ID。

## 两个 a 到底指向谁

`bridge/tsgo/testdata/facts.ts` 里有两个函数，各有一个叫 `a` 的参数：

```typescript
const answer: number = add(40, 2);

function add(a: number, b: number): number {
  return a + b;
}

function scale(a: number): number {
  return a * 2;
}

const doubled: number = scale(answer);
```

只看名字，两个 `a` 没法区分；只看位置，`return a + b` 里的 `a` 是「第 167 个字节」，这说的是**某一次出现**，不是**它绑定到哪个声明**。降低阶段要回答的是后者：这个 `a` 该读哪个参数槽。

事实里两者都记：

```json
{ "id": 2, "kind": "function", "name": "add",   "start": 113, "result": {"kind":"number"}, "parameters": [3, 4] }
{ "id": 3, "kind": "parameter", "name": "a",    "start": 126, "type": {"kind":"number"} }
{ "id": 4, "kind": "parameter", "name": "b",    "start": 137, "type": {"kind":"number"} }
{ "id": 5, "kind": "function", "name": "scale", "start": 249, "result": {"kind":"number"}, "parameters": [6] }
{ "id": 6, "kind": "parameter", "name": "a",    "start": 264, "type": {"kind":"number"} }

{ "name": "a", "start": 167, "length": 2, "target": 3 }
{ "name": "a", "start": 294, "length": 2, "target": 6 }
```

两个 `a` 的声明 ID 是 3 和 6，两处引用各自指向自己的那个。名字相同、位置不同、ID 不同——这三件事同时成立，事实才够用。

同一个文件里还有一次前向调用：`add(40, 2)` 出现在 `add` 的声明之前。函数声明会提升，所以这次调用的 `callee` 是 2，指向后面那个声明：

```json
{ "start": 100, "length": 10, "callee": 2,
  "arguments": [{"kind":"number"}, {"kind":"number"}],
  "result": {"kind":"number"} }
```

## 声明 ID 是什么

- 由遍历顺序分配，从 1 开始，`0` 表示「没有解析到本文件内的声明」。
- 只在一次检查内有效。两次检查跑同一份文件，ID 可能不同——它标识的是这次会话里的声明，不是文件里的字符位置。
- 同名不同声明一定不同 ID；同一符号的多处引用一定同 ID。

需要跨运行稳定的身份时，用「名字 + 声明起点」，不要用 ID。

## 声明种类与可变性

`kind` 区分声明的来源，`mutable` 说明它在后续赋值里是否可写：

| `kind` | 来源 | `mutable` |
| --- | --- | --- |
| `function` | 顶层具名函数 | `false` |
| `parameter` | 函数参数 | `false` |
| `const` | 模块级 `const` | `false` |
| `local` | 块内 `const` | `false` |
| `let` | 块内 `let` | `true` |
| `module-let` | 模块级 `let` | `true`，能力检查拒绝 |
| `var` | `var` 声明 | `true`，能力检查拒绝 |

校验会核对 `mutable` 与 `kind` 是否一致；不一致报 `facts.bad-mutable`。这不是冗余字段：降低器和后续赋值只看 `mutable`，种类则用于能力检查和诊断措辞，两者分开后，手写事实也不能把 `const` 标成可写。

## 参数语义与实参数量

参数声明除了 ID 与类型，还带两个只在 `parameter` 上出现的标记：

| 字段 | 来源 | 含义 |
| --- | --- | --- |
| `optional` | `a?: number` 的 `?` | 语法上的可选参数 |
| `hasDefault` | `b: number = 10` 的初始化表达式 | 默认参数 |

两者都让这个位置在调用时可以省略。事实层照实记录，是因为 `add(5)` 对 `function add(a: number, b: number = 10)` 是合法 TypeScript：只记两个参数 ID 的话，`Facts.Validate()` 会把「1 个实参 vs 2 个形参」误判成内部不一致（`facts.arg-count`），能力检查连跑都跑不到。

`frontend.Arity` 是唯一的参数数量规则，事实校验与能力检查都调用 `Facts.ArityOf(callee)`：

| 参数列表 | 允许的实参个数 |
| --- | --- |
| `a, b` | 2 |
| `a, b = 10` | 1 或 2 |
| `a, b?` | 1 或 2 |
| `a = 1, b` | 2（后面还有必填参数，第一个位置不能省，要显式传 `undefined`） |

下界取「最后一个必填参数的下标 + 1」。可省略的位置允许显式传 `undefined`：适配层把它记成 `undefined`，旧适配层和手写事实也可能用 `other`；校验在可省略位置放行这两种摘要。校验也只在实参确实给出的位置上比较类型，不再按形参数量去索引实参列表。

这两个标记不自动等于后端支持：`optional` 已支持，参数类型必须是 `T | undefined`，调用点省略时降低器补 `undefined`；`hasDefault` 仍由能力检查按 `cap.unsupported-parameter` 拒绝，因为事实里还没有保留初始化表达式。见[原生能力白名单](capability.md)。

## 事实里有什么

| 部分 | 内容 |
| --- | --- |
| `declarations` | 顶层函数、它们的参数、顶层 const、函数体内的局部 const 与 let |
| `dependencies` | 每条导入声明产生的模块依赖边，带目标模块、是否只用于类型、位置 |
| `imports` | 命名导入产生的本地绑定：本地名、目标导出名、目标模块、是否只用于类型 |
| `references` | 函数体与初始化表达式里的每一次名称出现，带解析到的声明 ID |
| `calls` | 函数体与初始化表达式里的调用位置、被调用者 ID、实参类型、结果类型 |
| `expressions` | 数字字面量、布尔字面量、二元运算、调用和标识符，各带类型摘要 |
| `body` | 函数体或初始化表达式的语法骨架（见下） |

依赖边与绑定分开记：

- 每条 `import` 声明都产生一条 `dependencies`。`import "./register.ts"` 没有本地绑定，但仍产生运行时依赖边，目标模块必须先执行。
- 命名导入额外产生 `imports`；重命名保留 `local` 与 `imported` 两段身份。
- `import type`、`import { type X }` 的依赖边标记 `typeOnly: true`，不触发模块执行；`import { type X, y }` 含值绑定，依赖边不是 type-only。
- 初始化计划只看 `dependencies`，不看 `imports`。这样「有绑定」和「要执行」不再是同一件事。

`dependencies` 的位置覆盖整条导入声明；`imports` 的位置是具体的命名说明符。

几个字段的语义要说清楚：

- **`start` / `length` 是声明或表达式的字节区间**。函数声明覆盖整个 `function … }`；参数覆盖 `a: number`（含类型注解）；引用覆盖标识符本身（`a`，长度 2）。`start` 是第一个有效记号的位置，不含它前面的空白和注释——报错要指向 `if`，不能指到上一行末尾的换行符。
- **`target` 和 `callee` 为 0 表示没有解析到本文件内的声明**，例如 `console`。它们不是错误。
- **类型注解里的名字不算引用**。`a: number` 的 `number` 是类型名，不是变量；`const q: Quantity = 1` 的 `Quantity` 同样只是类型空间的名字。提取时整棵类型子树都被跳过，所以 `references` 是纯运行时引用——模块阶段不需要再猜某个引用来自类型空间还是运行值。

## 语法骨架

每个函数和 const 还带一棵 `body`：函数体是 `Block`，const 是初始化表达式。节点形状固定：

```json
{ "kind": "ReturnStatement", "start": 160, "length": 13,
  "children": [
    { "kind": "BinaryExpression", "op": "+", "start": 167, "length": 5,
      "type": {"kind":"number"},
      "children": [
        { "kind": "Identifier", "name": "a", "target": 3, "start": 167, "length": 1 },
        { "kind": "Identifier", "name": "b", "target": 4, "start": 171, "length": 1 }
      ] }
  ] }
```

- `kind` 是上游的语法种类名，去掉 `Kind` 前缀。不认识的种类由能力检查统一拒绝。
- `op` 用于二元与一元运算，是符号文本（`+`、`-`、`<`、`===`），不是 token 名；可选链的属性访问、元素访问和调用用 `op: "?."` 标记 `QuestionDotToken`。
- `name` 与 `target` 只出现在标识符和属性访问上；属性访问的 `name` 是属性名，`children` 只有对象那一侧。
- 树里只有语句、表达式和变量声明。类型节点（`a: number` 的 `number`）、修饰符、名字令牌都不进树——否则类型名会被当成变量引用。
- `true` 与 `false` 是 `TrueKeyword` / `FalseKeyword` 节点，类型摘要为 `boolean`。它们没有额外字段，种类本身就区分两个值。
- 局部 `const` 的 `VariableDeclaration` 带 `decl`（指向 `kind=local` 的声明），局部 `let` 指向 `kind=let`，`children` 只有初始化表达式。`var` 不登记声明，`decl` 为 0，能力检查据此拒绝。
- `IfStatement` 的 `children` 依次是条件、`then` 语句、可选的 `else` 语句；`else if` 是 `else` 位置上的另一个 `IfStatement`。

校验对骨架有预算：深度不超过 100 层、节点不超过 20000 个。超了按内部故障拒绝，避免一段异常深的输入把后续阶段拖垮。

## 类型摘要

类型摘要先给类别，再按类别附带结构。标量只有 `kind`；对象、数组、元组、函数、联合和命名类型带有递归字段：

| 字段 | 出现位置 | 含义 |
| --- | --- | --- |
| `kind` | 全部 | `number`、`boolean`、`string`、`void`、`any`、`null`、`undefined`、`never`、`bigint`、`symbol`、`object`、`array`、`tuple`、`function`、`named`、`union`、`intersection`、`type-parameter`、`interface` 或 `other` |
| `name` | `named`、`type-parameter` 和具名 `object` | 用户可见的类型名；上游内部符号名（`\xFE` 前缀）不会写进事实 |
| `typeArgs` | 泛型引用 | 类型实参 |
| `members` | `union`、`intersection` | 至少两个成员 |
| `element` | `array` | 元素类型 |
| `elements` | `tuple` | 元组元素 |
| `properties` | `object` | 属性名、可选性和属性类型 |
| `params` | `function` | 参数名、可选性和参数类型 |
| `result` | `function` | 返回类型 |

例如，`type Point = { x: number; label?: string }` 的对象属性会写成：

```json
{
  "kind": "object",
  "properties": [
    {"name": "x", "type": {"kind": "number"}},
    {"name": "label", "optional": true,
     "type": {"kind": "union", "members": [{"kind": "undefined"}, {"kind": "string"}]}}
  ]
}
```

用结构而不是字符串，是因为检查器给出的字符串是给人看的：`const answer = 42` 的类型字符串是 `"42"`，它属于 `number`；`number | undefined` 这联合类型也没法靠字符串判断。结构来自类型标志位、属性表和签名，是检查器已经算好的结论。

结构化摘要只是描述，不是支持承诺。静态对象、数组、元组、可空联合、函数值和泛型函数的第一个切片已经能通过能力检查并生成原生代码；多成员联合、闭包和更复杂的复合类型目前仍会被拒绝。事实里出现它们，表示前端已经读懂了类型，不代表后端能生成代码。

泛型函数的参数和返回值可能带 `type-parameter` 摘要。事实校验对这类调用只核对实参个数，具体类型由能力检查在调用点推断；单态化后的 NIR 不再含类型参数。

## 校验做什么

事实由适配层产出、由 `compiler/frontend` 解码校验。校验不重新做类型检查，只回答「这份数据自己讲得通吗」：

| 检查 | 规则 | 错误码 |
| --- | --- | --- |
| 版本 | `schemaVersion` 必须是 1 | `facts.schema` |
| 会话 | `session` 与 `file` 不能为空 | `facts.no-session` / `facts.no-file` |
| ID | 正数且不重复 | `facts.bad-id` / `facts.duplicate-id` |
| 种类 | 只能是 function / parameter / const / local / let / module-let / var | `facts.bad-decl-kind` |
| 类型摘要 | 类别必须在枚举内；`array` 有 `element`、`tuple` 有 `elements`、`union` / `intersection` 至少两个成员、`function` 有 `result`、`named` / `type-parameter` 有 `name`；递归有深度和节点预算 | `facts.bad-type` |
| 可变性 | `mutable` 与种类一致：只有 let / module-let / var 为 true | `facts.bad-mutable` |
| 参数归属 | 每个参数恰好属于一个函数 | `facts.unknown-target` / `facts.shared-parameter` / `facts.orphan-parameter` |
| 模块依赖 | `module` 非空，位置合法 | `facts.bad-dependency` |
| 导入绑定 | 本地名、目标导出名、模块非空，位置合法 | `facts.bad-import` |
| 引用 | `target` 为 0 或指向存在的声明 | `facts.unknown-target` |
| 调用 | 被调用者是函数；实参个数与形参一致；实参类型与形参一致；结果类型与声明一致 | `facts.call-target` / `facts.arg-count` / `facts.arg-type` / `facts.result-type` |

最后一条是「错误返回类型摘要」的拦截点：如果适配层把 `add` 的结果记成 `void`，校验会在调用处发现摘要与函数声明对不上，而不是让降低阶段生成一个返回 void 的调用。

事实不一致属于**内部故障**（退出 5），不是源码错误。用户写错代码时前端会给诊断；事实自相矛盾说明编译器自己出了问题。

`Decode` 在一致性校验之前还严格核对 JSON 外壳：`DisallowUnknownFields` 拒绝未知字段（`facts.decode`），第一份文档读完后再读一次，只有 `io.EOF` 才算完整输入，尾随内容按 `facts.trailing` 拒绝。这与 `pipeline.Decode`、`nir.DecodeBytes` 一致——协议层既然已经逐字段核对，就不该悄悄忽略文档之后的字节。文档之后的空白不算内容，仍然接受；这两类拒绝同样属于内部故障。

## 会话身份与纯数据

每条事实带一个随机的 `session` 标识。两次检查的声明 ID 各自从 1 开始，把两份事实拼在一起会出现「两个 ID 3 指向不同声明」，`Combine` 因此拒绝不同会话或不同文件的合并。

事实里没有上游的 `*ast.Node`、`*ast.Symbol`、`*checker.Type`。这不只是约定：`TestFactsHoldOnlyPlainData` 用反射走一遍结构体，要求每个字段都是基本类型、本包定义的结构体，或它们组成的切片；指针只允许指向本包的结构体。加了上游字段，这条测试会直接失败。

代价是适配层要把类型压成类别、把符号压成 ID。收益是会话关掉之后事实仍然可读，也能直接写进文件——`consumer -facts` 就是把它打印出来。

## 目前不包含什么

控制流、对象、数组、字符串这些写法**会出现在骨架里**。其中字符串、静态对象、数组和元组已经进入执行子集，其他种类可能作为「不认识或不允许的种类」被能力检查拒绝。事实描述的是源码的形状，不是编译器支持的范围；「支持什么」由[原生能力白名单](capability.md)定义。

匿名函数声明与默认导出（`export default function …`）不进声明表：它们没有可用的具名身份，事实提取把它们留在模块体骨架里，成为一个 `FunctionDeclaration` 节点，由能力检查按 `cap.unsupported-syntax` 拒绝。这样前端不会对 nil 名字解引用崩溃，诊断也落在能力层而不是变成内部故障。

降低阶段需要的常量值、const 折叠结果还没有单独的字段，等 02.05 加。到那时加字段，`Decode` 的严格解码会逼着适配层和本包一起改，不会出现一边加了字段另一边悄悄忽略的情况。
