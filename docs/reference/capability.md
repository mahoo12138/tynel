# 原生能力白名单

本页说明能力检查负责什么、当前支持哪些写法，以及每个错误码的含义。

## TypeScript 接受，Tynel 还不支持

```typescript
function identity(value: any): any {
  return value;
}
```

这段代码没有任何类型错误，`tsc` 会痛快地接受它。Tynel 不行：`any` 在机器码里没有对应表示——它能装数字、字符串、对象，而原生后端只有 `float64` 的槽位。要支持它就得先有一套装箱表示，那是另一个阶段的事。

所以编译器要回答两个不同的问题：

| 问题 | 谁回答 | 失败时退出 |
| --- | --- | --- |
| 这段代码本身有没有错？ | 类型检查（前端） | 1，源码错误 |
| 这段代码能不能变成机器码？ | 能力检查（本包） | 3，能力限制 |

把两者混成一个「编译失败」会让使用者分不清该改代码还是该等实现。上面那段 `identity` 的诊断长这样：

```json
{
  "line": 1,
  "column": 1,
  "category": "能力限制",
  "code": "cap.any",
  "message": "函数 \"identity\" 的返回类型是 any 或 unknown；本阶段只支持标量、对象、数组、元组和 void"
}
```

## 检查什么时候跑，跑哪些地方

顺序是固定的：先做源码检查，源码有错就直接报错退出 1——类型都没定下来，「这个类型有没有原生表示」无从谈起。源码干净之后才进入能力检查。

能力检查遍历事实里的**每一个**函数体和常量初始化表达式，包括没有被调用的函数。它不做可达性分析：

```typescript
function neverCalled(n: number): number {
  while (n < 3) {
    console.log(n);
  }
  return n;
}
```

这个函数没人调用，`while` 照样被拒绝。`return` 之后的不可达语句也一样：它们不会执行，但能力检查仍然遍历。理由是「今天不可达」和「以后也不会被调用」是两件事，而按可达性跳过检查，等到有人接上调用时才会在更靠后的阶段炸掉——那时离原因已经很远了。

## 当前支持什么

| 类别 | 支持 | 说明 |
| --- | --- | --- |
| 声明 | 顶层具名 `function`、必填参数与尾部可选参数、顶层 `const`、函数体内 `const` 与已初始化的 `let` | 参数、常量与局部值限 `number`、`boolean`、`string`、静态对象、同质数组、`@tynel/collections` 的 `List<T>`、定长元组、可空联合或函数类型，返回值再加 `void`；可选参数的类型必须是 `T \| undefined`；默认参数、泛型函数的可选参数、模块级 `let` 与 `var` 拒绝；匿名、默认导出与嵌套函数声明按 `cap.unsupported-syntax` 拒绝；固定入口名 `main` 不能由用户占用 |
| 运算 | `+` `-` `*` `/`，数字字面量上的一元 `-` `+`、`!`，比较 `<` `<=` `>` `>=` `===` `!==`，短路 `&&` `\|\|`，三元式 `? :` | 有序比较只接受 `number`；严格相等要求两侧同为 `number`、`boolean`、`string`、同一个对象形状或同元素 `List<T>`；`+` 只接受两个 `number` 或两个 `string`；`&&` / `\|\|` 两侧都必须是 `boolean`；三元式的条件必须是 `boolean`，两臂同类型；一元 `-` / `+` 不接受变量或一般表达式 |
| 调用 | 本文件内声明的函数、经值导入绑定到项目模块导出的函数、经值导入绑定到 `@tynel/*` 的原生函数，或函数类型的值；实参个数与形参一致 | 间接调用要求被调用者确实是函数类型；`@tynel/math` / `@tynel/text` / `@tynel/process` / `@tynel/io` / `@tynel/collections` / `@tynel/path` / `@tynel/fs` 原生函数只允许直接调用（不能直接作函数值传递，`: void` 调用不能用于值位置；多态调用须推断出可执行的具体类型实参）；方法调用和全局 `Math.*` / `process` / `fs` 不支持 |
| 函数值 | 顶层函数作为值、无捕获的箭头函数（表达式体或块体）、匿名函数表达式、函数类型参数/返回值/局部值、三元式两臂同签名、通过函数值调用 | 闭包捕获、`void` 箭头 / `void` 函数表达式和命名嵌套函数仍拒绝；函数值不能输出，也还没有身份比较 |
| 泛型函数 | 泛型函数声明、调用点从实参推断类型实参、单态化后的具体参数和返回值 | 泛型函数未实例化不能作为值；泛型类型别名、泛型接口、无法推断的类型参数和依赖约束的运算仍拒绝 |
| 语句 | `return`、表达式语句、语句块、`if` / `else` / `else if`、`while`、`do...while`、经典 `for`、数组 `for...of`、循环标签与 `break` / `continue`、分支内 `const` 与已初始化的 `let`、独立的简单赋值、复合赋值（`+=` `-=` `*=` `/=`）与自增自减（`++` `--`） | 表达式语句的结果被丢弃；`if` / `while` / `for` / `do...while` 的条件必须是 `boolean`；`for` 的初始化必须是单个 `let`，更新支持简单赋值、复合赋值与自增自减；`for...of` 只接受同质数组和单个 `const` / `let` 变量；`break` / `continue` 无标签作用于最近循环，带标签指向外层循环 |
| 输出 | `console.log(<number 或 boolean 或 string>)` | 必须是内置 `console`，见下 |
| 字符串 | 字面量、无插值模板、`+` 拼接、`===` / `!==`、`s.length` | 索引、`slice`、模板插值和字符串方法仍拒绝；`s.length` 的结果是 `number`，按 UTF-16 code unit 计数 |
| 对象 | 静态形状的对象字面量、必填与可选属性读取、对象引用相等、对象参数/返回值/常量/局部值 | 可选属性的存储是 `T \| undefined`；显式 `undefined` 字段值、字段写入、对象输出和结构性放宽仍拒绝；对象 `===` 比较引用身份 |
| 数组与元组 | 同质数组字面量、索引读取、`length`、数组参数/返回值/局部值；元组字面量与常量索引 | 数组越界是运行时数据错误；数组方法、展开、赋值、扩容和身份比较仍拒绝；元组索引必须是编译期整数，空元组拒绝 |
| 可空联合 | `T \| null`、`T \| undefined` 的赋值、参数、返回值和局部值；与空值的 `===` / `!==`；前端缩窄后的成员读取；`??` 空值合并；`obj?.field`、`s?.length`、数组 `xs?.[i]`、可空函数值 `fn?.(args)` 与可选属性 | 多成员联合、判别联合、嵌套可选链、元组/字符串可选索引和 `void` 函数值的可选调用仍拒绝；联合本身不能输出 |

`boolean` 现在是完整的标量：可以作为常量、参数、返回值和输出。`!` 只对 `boolean` 取反；TypeScript 允许 `!1`，但本阶段不把数字的真假转换带进原生后端，`!1` 按 `cap.bad-type` 拒绝。

比较分两类：`<` `<=` `>` `>=` 只接受两个 `number`；`===` `!==` 要求两侧同为 `number`、同为 `boolean`、同为 `string`、同一个对象形状或同元素 `List<T>`。字符串相等比较内容，对象与 `List<T>` 相等比较引用身份；数组和元组暂不支持身份比较。可空联合可以与 `null` / `undefined` 做严格相等，结果来自标签检查；已经缩窄成具体类型的值也可以继续比较空值，结果折叠成常量。`==` 与 `!=` 是合法 TypeScript，但会做隐式类型转换，本阶段按 `cap.bad-operator` 拒绝。`true < false` 在 TypeScript 里能通过，能力检查按 `cap.bad-type` 拒绝——布尔值没有原生顺序。混合类型比较（`1 === true`）由 TypeScript 直接拒绝。

`+` 在两个操作数都是 `string` 时降低为 `concat`；两个都是 `number` 时是浮点加法。`"a" + 1` 在 TypeScript 里合法（结果是 string，会隐式转换），本阶段按 `cap.bad-type` 拒绝，不生成 `toString` 调用。字符串的 `===` / `!==` 按 UTF-16 code unit 内容比较，不做隐式转换。

对象第一个切片只支持静态形状。`{ x: 1 }` 和 `{ x: 1, y: 2 }` 是不同形状；把一个更宽的对象变量传给只要求窄形状的参数时，TypeScript 允许，但本阶段按 `cap.object-shape` 拒绝，因为需要字段复制或截断。可选属性 `y?: T` 的存储是 `T | undefined`：`o.y` 和 `o?.y` 都得到 `T | undefined`，对象字面量可以省略可选字段，降低器补 `wrap undefined`。字面量按目标形状检查，已写出的字段必须存在且匹配，缺失字段只能是可选属性；显式 `undefined` 作为字段值、可选属性的类型是多成员联合（`y?: number | null`）、字段写入和结构性放宽仍拒绝。两个分别构造但内容相同的对象 `===` 是 false，`p === p` 是 true。`p.x = 3` 属于字段写入，按 `cap.assign-target` 拒绝；`console.log(p)` 按 `cap.bad-console-call` 拒绝。

数组只支持同质元素和静态形状。数组字面量按源码顺序求值，`length` 返回当前元素个数；索引先求值数组再求值下标，运行时检查整数性和边界，越界按数据错误退出 6，而不是返回 `undefined`。`console.log(xs)`、`xs === xs`、`xs.push(3)`、`[...xs]` 和把数组当可变存储写回都不在子集内。元组索引必须是编译期非负整数；变量下标、越界和空元组都在能力检查阶段拒绝。

可空联合只支持一个可执行成员加 `null` 或 `undefined`。`const x: number | null = 5` 和 `x = null` 都可以；`if (x !== null) { console.log(x + 1); }` 使用前端缩窄后的 `number`。`number | string`、`number | null | undefined` 和判别联合都会按 `cap.bad-type` 拒绝；`console.log(x)` 在未缩窄时按 `cap.bad-console-call` 拒绝。

`??` 要求左侧是可空联合或非空具体类型，右侧能赋给可执行成员，结果类型就是该成员。`const b: number | null = null; const n = b ?? 7` 合法：引用处的 `b` 已被前端缩窄成 `null`，但能力检查和降低都按存储的联合类型生成一次标签检查。左侧是多成员联合存储（如 `number | string | null`）按 `cap.bad-type` 拒绝；右侧类型放不进可执行成员（`value ?? 0` 中的 `value: string | null`）同样拒绝。

`?.` 只支持对象必填/可选字段、string / 数组的 `length`、数组的 `?.[i]` 和可空函数值的 `?.(args)`，左侧必须是可空联合，结果必须是 `T | undefined`。`p?.x` 在 `p: Point | null` 上可用；空值分支不执行字段访问。可选字段读取本身已经存储为 `T | undefined`，非空分支直接复用该联合，不再包第二层。数组可选索引的下标只放在非空分支求值，空值时不执行。可选调用按函数类型的参数表核对实参，但实参只在非空分支求值；结果必须等于函数返回类型加 `undefined`。左侧是非空具体类型（`const s = "abc"; s?.length`）按 `cap.bad-type` 拒绝；`void` 函数值按 `cap.unsupported-syntax` 拒绝；嵌套可选链、元组/字符串可选索引和 `number | null | undefined` 这类多成员结果仍拒绝。

函数值只支持无捕获的函数：顶层函数可以直接作为值；箭头函数可以是表达式体或块体；匿名函数表达式必须有块体。它们都只能引用自己的参数和顶层函数。`const inc = (x: number): number => x + 1`、`const inc = function (x: number): number { return x + 1; }` 和 `const inc = (x: number): number => { return x + 1; }` 都可以；`const n = 1; const inc = (x: number) => x + n` 以及引用外层局部值的函数表达式按 `cap.closure` 拒绝。`(): void => ...` 和 `function (): void { ... }` 仍按 `cap.unsupported-syntax` 拒绝。函数值可以作为参数、返回值、局部值和三元式结果，调用时按函数类型的参数表核对实参；`console.log(f)` 按 `cap.bad-console-call` 拒绝，`f === g` 按 `cap.bad-type` 拒绝。

泛型函数第一个切片只支持调用点能直接推断的类型参数。`function identity<T>(value: T): T` 可以用 `identity(42)` 和 `identity("hi")` 分别实例化成 `identity$t1` 与 `identity$t4`；类型参数可以出现在参数、数组、元组、对象属性和函数类型里。泛型函数不能直接作为值（`const f = identity` 按 `cap.unsupported-syntax` 拒绝），类型参数推断不出来（`empty()`）或出现在联合里按 `cap.bad-type` 拒绝。约束由 TypeScript 在调用点检查，本轮不读取约束；`T extends number` 不会让 `value + 1` 自动通过，运算符仍要求具体 `number`。

`&&` 与 `||` 的两个操作数都必须是 `boolean`。TypeScript 允许 `true && 1`，结果类型是 `1`；本阶段按 `cap.bad-type` 拒绝，不做数字真假转换。右侧即使被短路跳过也要检查：`false && (1 % 2 === 0)` 仍报 `cap.bad-operator`。

三元式的条件必须是 `boolean`，两条分支必须同为 `number`、同为 `boolean`、同为 `string`、同一个对象形状、同一个数组类型、同一个元组类型或同一个函数类型。TypeScript 允许 `true ? 1 : false` 得到 `number | false`；本阶段按 `cap.bad-type` 拒绝，不把多成员联合带进原生后端。未选中的分支同样遍历：`false ? (1 % 2) : 3` 仍报 `cap.bad-operator`。

分支支持 `if`、`else`、`else if` 和嵌套分支。条件必须是 `boolean`；`if (1)` 在 TypeScript 里合法，能力检查按 `cap.bad-type` 拒绝。函数体内可以声明 `const` 和带初始值的 `let`，作用域是所在的块；未初始化的 `let` 按 `cap.unsupported-syntax` 拒绝，模块级 `let` 按 `cap.module-let` 拒绝，`var` 按 `cap.unsupported-syntax` 拒绝。能力检查会遍历未选中的分支，`if (false) { ... }` 里的未实现写法同样拒绝。

简单赋值、复合赋值（`+=`、`-=`、`*=`、`/=`）与自增自减（`++`、`--`）只支持作为独立语句或经典 `for` 的更新表达式，目标必须是直接标识符且指向可变的局部 `let`。`+=` 要求目标和右侧同为 `number` 或同为 `string`；`-=`、`*=`、`/=` 与 `++`、`--` 要求目标是 `number`（复合赋值右侧也必须是 `number`）。给 `const`、参数或模块常量赋值报 `cap.assign-immutable`；目标不是直接名字（如 `p.x++`）报 `cap.assign-target`；`=` 或 `+=` / `-=` / `*=` / `/=` 出现在值位置报 `cap.assignment-value`；`++` / `--` 出现在值位置报 `cap.inc-dec`；`%=`、`&&=`、`??=` 等其他复合赋值报 `cap.compound-assignment`。

`while` 的条件必须是 `boolean`，循环体在函数体内，可以包含 `if`、赋值和嵌套 `while`。条件每轮重新求值，循环可能零次执行；模块级 `while` 报 `cap.unsupported-syntax`。`break` / `continue` 不带标签时只作用于最近循环；带标签时由内向外查找同名循环标签。循环外的跳转由 TypeScript 先报 `TS1107`。

经典 `for` 支持 `for (let i = 0; cond; update)`：初始化必须是单个可变的 `let` 声明，条件必须存在且为 `boolean`，更新可选且接受简单赋值、`+=` / `-=` / `*=` / `/=` 或前/后缀 `++` / `--`。表达式初始化（`for (i = 0; ...)`）、`const` / `var` 循环变量、一次声明多个变量和省略条件的写法按 `cap.unsupported-syntax` 拒绝；`for...in` 仍不在子集内。循环变量只在 `for` 头部、条件和循环体内可见，循环结束后同名局部值可以重新声明。

`do...while` 的循环体至少执行一次，条件在每轮末尾求值且必须是 `boolean`。模块级 `do...while` 按 `cap.unsupported-syntax` 拒绝；循环体可以 `break` / `continue` / `return`，`continue` 会先检查条件再决定是否进入下一轮。

`for...of` 只接受同质数组和单个 `const` / `let` 循环变量：`for (const x of xs)`、`for (let x of xs)` 都可以，变量类型必须等于数组元素类型。可迭代对象必须解析成数组；字符串、元组、`var` 循环变量和解构模式按 `cap.unsupported-syntax` 拒绝。循环体是普通语句块，可以 `break` / `continue` / `return` 和嵌套循环；循环变量只在循环体内可见。

循环标签只允许修饰 `while`、`do...while`、经典 `for` 和 `for...of`，可以连续叠加（`a: b: for (...)`）。带标签的 `break` / `continue` 必须在当前函数的标签栈里找到同名标签，未知标签报 `cap.bad-label`。`outer: { ... }` 和 `outer: if (...) ...` 这类块标签、`if` 标签按 `cap.unsupported-syntax` 拒绝；模块级标签循环由内层循环的模块级检查拒绝。标签名字不占运行时存储，也不参与类型。

## 参数与实参数量

参数语义记在事实里：`optional` 是 `a?: number` 的 `?`，`hasDefault` 是 `b: number = 10` 的初始化表达式，见[声明身份与事实](facts.md)。尾部可选参数已支持：类型必须是 `T | undefined`，调用点省略时降低器补一个 `undefined` 并包成联合。默认参数仍按 `cap.unsupported-parameter` 拒绝，因为事实里还没有保留初始化表达式；策略落在声明上，即使 `add(5, 2)` 把两个实参都给齐，带默认值的 `b` 仍不支持。泛型函数的可选参数需要调用点推断缺省类型，也暂时拒绝。

实参数量规则只有一套：`frontend.Arity` 给出 `[必填参数个数, 形参总数]`，`Facts.Validate()`、能力检查与降低器都用它。少一个尾部可选实参的 `add(5)` 通过事实校验与能力检查，降低器补 `undefined`；默认参数在任何调用形状下都先在声明处拒绝。参数全部必填时，区间退化成一个数，与原来的固定个数检查一致。

跨模块调用的可选参数由合并降低阶段的调用节点补 `undefined`；依赖模块里的默认参数仍由命令行在合并前对每个模块各跑一次能力检查拒绝，不会落到 `lower.bad-arity`。

## void 与丢弃结果

`void` 只描述「没有值」，所以它只能出现在两个位置：作为函数的返回类型，以及作为一条表达式语句的完整表达式。

```typescript
function announce(n: number): void {
  console.log(n);
}

announce(1);        // 可以：调用语句，结果丢弃
console.log(announce(1));  // 拒绝：void 没有值可以传
const x = announce(1);     // 拒绝：void 没有值可以绑
```

`announce(1)` 作为参数、操作数、返回值或常量初始值时，报 `cap.void-value`。TypeScript 的类型检查能拦住其中一部分，但 `console.log` 的形参是 `any[]`，把 void 传进去它不会吭声——这条必须由能力检查补上。

表达式语句的规则相反：**结果被丢弃，不打印**。`answer;` 与 `add(1, 2);` 都是合法写法，求值照做，值不进输出。只有 `console.log(x)` 会写一行。

## 错误码

| 代码 | 触发条件 |
| --- | --- |
| `cap.any` | 参数、返回值或常量声明为 `any` / `unknown` |
| `cap.type-escape` | `as`、`<T>x`、后缀 `!`（非空断言）、`satisfies` 这类绕过检查的写法 |
| `cap.unsupported-syntax` | 数组展开与空槽、字段形式不是 `name: value` 的对象字面量、变量元组索引、`for` / `do`、未初始化的 `let`、`var`、`new`、嵌套函数、匿名或默认导出的函数声明、泛型类型别名和未实例化的泛型函数值等本阶段不支持的语法 |
| `cap.unknown-callee` | 调用目标不是本文件声明的函数、不是函数值、不是 `console.log`，也没有对上一条值导入绑定的项目模块导出 |
| `cap.closure` | 箭头函数或匿名函数表达式引用了外层局部值或外层匿名函数参数；当前只支持无捕获函数 |
| `cap.forbidden-global` | 调用 `eval` |
| `cap.shadowed-console` | `console` 被本地声明或导入绑定遮蔽，不是内置全局对象 |
| `cap.bad-console-call` | `console.log` 的参数不是恰好一个 `number`、`boolean` 或 `string`（对象、数组、`List`、元组、函数值和未缩窄联合没有输出格式） |
| `cap.bad-operator` | 运算符不在算术、一元 `- +`、`!` 与比较之内，包括宽松 `==` / `!=` |
| `cap.bad-unary` | 一元 `-` / `+` 作用于非数字字面量；变量取负需要额外的取负操作 |
| `cap.entry-name` | 用户函数占用了固定入口名 `main` |
| `cap.unsupported-declaration` | 只有声明没有运行时实现：ambient `declare function`、重载签名（无函数体）或 `declare const`（无初始化表达式） |
| `cap.module-let` | 模块级 `let`；模块体只接受 `const` |
| `cap.assign-immutable` | 给 `const`、参数或模块常量赋值 |
| `cap.assign-target` | 赋值目标不是直接名字 |
| `cap.assignment-value` | `=` 或 `+=` / `-=` / `*=` / `/=` 出现在表达式值位置，例如 `const y = (x = 1)` |
| `cap.compound-assignment` | 未实现的复合赋值运算符，如 `%=`、`**=`、`&&=`、`??=` 等 |
| `cap.inc-dec` | 自增自减 `++` / `--` 出现在表达式值位置，例如 `const y = x++` |
| `cap.bad-label` | 标签语句缺少标签名，或带标签跳转引用了当前函数里不存在的标签 |
| `cap.loop-target` | `break` / `continue` 不在循环里 |
| `cap.unknown-name` | 引用了本文件之外的名称，且没有对上一条值导入绑定的项目模块导出 |
| `cap.unsupported-parameter` | 参数带默认值，或泛型函数带可选参数；尾部可选参数本身已支持 |
| `cap.arg-count` | 实参个数不在 `Arity` 允许的范围内（必填参数个数到形参总数） |
| `cap.void-value` | 把 void 调用当作值使用：实参、操作数、返回值、常量初始值 |
| `cap.bad-type` | 声明的类型不在本阶段范围内，例如多成员联合、带可选参数或不可执行成员的函数类型、可选属性类型不是两成员 `T \| undefined`、元素不可执行的数组；或 `!` 的操作数不是 `boolean`、`if` 的条件不是 `boolean`、`&&` / `\|\|` 的操作数不是 `boolean`、`+` 的两侧不是同类标量 |
| `cap.object-shape` | 对象形状不同但 TypeScript 允许结构性赋值；当前切片要求形状完全相同 |
| `cap.unknown-field` | 属性访问引用了对象类型里不存在的字段 |
| `cap.duplicate-field` | 对象字面量里同一个字段出现两次 |
| `cap.index-bounds` | 元组索引超出元素个数 |

错误消息里带着具体的写法名（`对象字面量`、`控制流 IfStatement`），因为「不支持」这三个字本身不提供任何线索。

## 为什么 `console.log` 要核对来源

名字叫 `console.log` 不代表它就是内置的那个。如果文件里写了

```typescript
const console = { log: (x: number) => x };
```

那么 `console.log(42)` 调用的是用户的函数，不是输出。能力检查因此不看名字，而是看 `console` 这个标识符的符号身份：

- 解析到本文件里的声明（`Target` 非 0）就是本地遮蔽。
- 内置 `console` 的名称引用会解析到声明库（`TargetModule` 以 `bundled:` 开头）。命名导入、命名空间导入的 `console` 解析到项目模块，命名空间导入甚至没有目标模块——它们都不是内置对象。

以上任一情况都按 `cap.shadowed-console` 拒绝。仅凭 `Target == 0` 不够：导入绑定的 `console` 也没有本地 `Target`，必须再核对名称引用是否真的落在声明库上。降低阶段用同一判据，不会把导入的 `console` 降成 `print`。

此外，默认导入和命名空间导入本身就不在子集内：事实骨架的 `ImportDeclaration` 带 `importKind`（named / default / namespace / side-effect），能力检查对 default 与 namespace 按 `cap.unsupported-syntax` 拒绝，不让它们绕过绑定检查冒充内置对象。

这条检查与输出是否已实现无关：能力检查的职责是判断「这段程序能不能进后端」。输出本身在 02.06 已经可用，格式见[输出格式](output.md)。

## 跨模块引用怎么核对

前端事实里的 `CalleeModule` / `CalleeName` 和 `TargetModule` / `TargetName` 来自符号声明所在的文件。标准库也有声明文件，所以 `isFinite(1)` 的调用事实长这样：

```json
{"callee": 0, "calleeModule": "bundled:///libs/lib.es5.d.ts", "calleeName": "isFinite"}
```

只看「模块名非空」就把它当成跨模块调用放行，降低阶段会拿到一个 `Target` 为 0 的调用，最后报 `lower.unknown-callee` 内部故障——这是能力检查漏判，不该让后端背锅。反过来，真正能落到 NIR 的跨模块引用是 `import { helper as h } from "./lib.ts"; h(1)`，事实里的 `calleeName` 是导出名 `helper`，源码里写的是本地名 `h`。

能力检查因此只认一条规则：把前端解析出的 `(模块, 导出名)` 连同源码里的本地名，一起对本文件的**值导入**表核对，三者完全对上才放行。类型导入不算值绑定；模块名等于当前模块的，说明声明身份缺失，同样拒绝。`Identifier` 查 `References`、`CallExpression` 查 `Calls`，但两者最后都走这一套判定，不会出现「调用放行、名字引用拒绝」的分叉。若目标模块落在编译器内置 `@tynel/*` 标准库目录里：纯类型导出（如 `@tynel/collections` 的 `List`、`@tynel/path` 的 `ParsedPath`、`@tynel/fs` 的 `FsStatus` / `FsStat` / `FsResult`、`@tynel/time` 的 `UtcDateTime` / `TimeResult`）必须以 `import type` / `type ...` 导入，否则在模块符号表阶段报 `module.type-import`；纯常量成员（如 `PI`、`SEP`、`SECOND`）允许在函数体内外读取；原生绑定函数（如 `sin`、`listPush`、`nowUnixMs`）只允许在 `CallExpression` 位置按 `natives` 签名直接调用，多态原生调用还会核对推断后的具体类型实参可落到原生表示（空调用推断为 `any` / `unknown` / `never` 按 `cap.bad-type` 拒绝），若作为普通值引用（如 `const f = sin`）则按 `cap.unsupported-syntax` 拒绝。对于项目模块，导出存在性由[模块符号表](module-bindings.md)在合并之前用目标模块的事实再复核一次。

`isFinite`、`NaN`、`Infinity` 和未导入的全局 `Math.*` / `Date.*` 因此继续按 `cap.unknown-callee` 或 `cap.unknown-name` 退出 3，和 `eval` 一样属于「写法合法但后端不支持」，而不是内部故障。

## 检查不做什么

- 不重新做类型检查。类型错误由前端报，能力检查信任已经通过检查的事实。
- 不做常量折叠、不做可达性分析、不判断某个分支会不会执行。
- 不生成任何代码。它只回答「能不能」，怎么生成是降低阶段的事。

能力检查之前会先校验事实本身是否自洽（见[声明身份与事实](facts.md)）：ID 重复或引用悬空时直接报内部故障，而不是基于坏数据给出能力结论。
