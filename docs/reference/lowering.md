# 从源码到 NIR

本页沿一条 `add` 调用走一遍三站：源码、事实、NIR。后端怎么把 NIR 变成机器码不在本页展开，见 [bridge 说明](bridge.md)。

## 同一条语句的三站

源码（`bridge/tsgo/testdata/add.ts`）：

```typescript
function add(a: number, b: number): number {
  return a + b;
}

const answer: number = add(40, 2);

console.log(answer);
```

事实（`consumer -facts` 的节选，省略了位置）：

```json
{ "id": 1, "kind": "function", "name": "add", "result": {"kind":"number"}, "parameters": [2, 3],
  "body": {"kind": "Block", "children": [
    {"kind": "ReturnStatement", "children": [
      {"kind": "BinaryExpression", "op": "+",
       "children": [{"kind":"Identifier","name":"a","target":2},
                    {"kind":"Identifier","name":"b","target":3}]}]}]}}

{ "id": 4, "kind": "const", "name": "answer", "type": {"kind":"number"},
  "body": {"kind": "CallExpression",
           "children": [{"kind":"Identifier","name":"add","target":1},
                        {"kind":"NumericLiteral","bits":"0x4044000000000000"},
                        {"kind":"NumericLiteral","bits":"0x4000000000000000"}]}}

"module": {"kind": "Block", "children": [
  {"kind": "Const", "decl": 4},
  {"kind": "ExpressionStatement", "children": [
    {"kind": "CallExpression", "children": [
      {"kind": "PropertyAccessExpression", "name": "log",
       "children": [{"kind":"Identifier","name":"console"}]},
      {"kind": "Identifier", "name": "answer", "target": 4}]}]}]}
```

NIR（`consumer -nir`，省略了位置）：

```json
{ "name": "add",
  "params": [{"name":"a","type":1}, {"name":"b","type":1}],
  "result": 1,
  "body": [{"op":"return","value":{"op":"binary","operator":"+",
            "left":{"op":"param","name":"a"},"right":{"op":"param","name":"b"}}}] }

{ "name": "main", "params": [], "result": 3,
  "body": [
    {"op":"let","name":"answer","value":{"op":"call","function":"add","args":[
      {"op":"number","bits":"0x4044000000000000"},
      {"op":"number","bits":"0x4000000000000000"}]}},
    {"op":"print","value":{"op":"local","name":"answer"}},
    {"op":"return"} ] }
```

三站之间各丢掉了什么，值得逐个说清楚：

- **事实保留名字与绑定**：`a` 是 ID 2 还是 3、`add` 指向哪个声明，都在事实里。NIR 只留函数名和参数名——同一份 NIR 里，`add` 的参数 `a` 与外层没有关系。
- **NIR 保留求值次数**：模块级 `const answer` 变成 `let`，`console.log` 变成 `print`。事实里的 `Const` 节点只是一个占位，真正的初始值挂在声明上。
- **两者都保留位模式**：`40` 在事实里就是 `0x4044000000000000`，不是十进制字符串。降低不再解析数字，只搬运位模式。
- **类型只出现在类型表里**：参数、结果、`select` 和调试局部变量都写类型 ID；复合类型由类型表分配 ID。

字符串节点由降低器直接生成：字面量变成 `string`，两个 `string` 的 `+` 变成 `concat`，`s.length` 变成 `strlen`。字符串与数字混用的 `+`、模板插值和字符串方法在能力检查阶段就被拒绝，不会走到降低。

对象类型在降低时进入模块类型表：接口和对象别名先展开成属性列表，属性按名字排序后分配类型 ID，结构相同的形状复用同一个 ID。对象字面量先按源码顺序求值每个字段并物化成临时值，再生成 `object` 语句；字段读取生成 `field`。这样字段副作用顺序、类型表和引用身份都不会依赖 Go 的求值细节。可选属性仍占一个固定字段，类型是 `T | undefined`；降低器按目标形状构造字面量，为省略的可选字段生成 `wrap undefined`，字段顺序不影响布局。读取可选属性直接得到联合值；`obj?.opt` 的非空分支复用这个联合，不再包第二层。

数组和元组也进入类型表：数组按元素类型分配 ID，元组按位置类型列表分配 ID，结构相同的形状复用条目。字面量先按源码顺序物化每个元素，再生成 `array` / `tuple` 语句。数组索引先生成对象和下标，再生成 `index` 语句；元组索引必须是整数数字字面量，越界在降低前拒绝。数组 `length` 生成 `len`。

可空联合同样进入类型表：成员按类型 ID 排序去重后分配联合 ID。成员值赋给联合位置时，降低器先生成值，再生成 `wrap` 把它包成联合；已被前端缩窄的读取按缩窄类型生成 `unwrap`，bridge 在运行时核对标签。与 `null` / `undefined` 的比较生成 `is`；如果前端已把操作数缩窄成具体类型，比较结果在降低期就是常量，但操作数仍按源码求值一次。

`??` 不新增 NIR 操作。左侧先按存储值求值一次并物化成临时值——即使前端已把标识符缩窄成成员或空值，也读取联合局部值而不是先拆箱；条件生成 `not(is <空值成员> left)`，`select` 的非空分支生成 `unwrap`，空值分支降低右侧。右侧的准备语句只挂在 `select` 的 else 块里，所以左侧非空时右侧的调用不会执行。结果类型是可执行成员类型，后续表达式用 `local` 读取临时值。

`?.` 也复用同一组操作：左侧物化成临时值，`is` 检查空值成员，`select` 的非空分支先 `unwrap` 再取字段或 `length`，空值分支生成 `wrap undefined`；两条分支都装箱成结果联合 `T | undefined`。字段访问只挂在非空分支，所以空值路径不会读取对象。

`?.[]` 走同一条路径，区别是非空分支里才求值下标：先 `unwrap` 数组，再执行下标的准备语句并物化，生成 `index`，最后装箱；空值分支只装箱 `undefined`。下标含调用时，左侧为空就不会执行。

`?.()` 复用同一组操作：被调用者物化成临时值，`is` 检查空值成员；非空分支先 `unwrap` 出函数值，再按源码顺序降低实参并生成 `invoke`，结果装箱成 `R | undefined`；空值分支只装箱 `undefined`。实参的准备语句全部挂在 `select` 的 then 块里，所以 `fn?.(arg())` 在 `fn` 为空时不会执行 `arg()`。

函数类型也进入类型表：参数表与返回类型共同构成去重键。顶层函数作为值使用时生成 `func`；无捕获的箭头函数和匿名函数表达式在降低时提升成合成具名函数 `_arrow_N`，再用 `func` 引用它。表达式体箭头把结果包成 `return`；块体箭头和函数表达式走普通函数体降低，局部值、`if`、经典 `for` 和 `return` 都按函数体内的规则处理。通过函数值发起的调用生成 `invoke`。匿名函数不会继承外层作用域，因此捕获外层值在能力检查阶段就会被拒绝。

泛型函数不直接生成 NIR：声明本身被跳过，每个调用点先按实参类型推断类型实参，再按具体类型降低一份实例。实例名由目标函数名和类型 ID 组成，例如 `identity$t1`；重复调用同一组类型时复用同一个实例。降低实例期间，类型表把类型参数替换成具体类型，参数、返回值、局部值和箭头提升都拿到实际布局。NIR 的类型表和函数签名里不会出现 `type-parameter`。

`@tynel/*` 标准库成员在单文件降低与跨模块合并降低两条路径上使用同一套绑定契约：编译期常量按 `stdlib` 登记的 IEEE 754 64 位位模式（如 `PI`、`SECOND`）内联为 `OpNumber`，或按字符串常量值（如 `@tynel/path` 的 `SEP` / `DELIMITER`）内联为 `OpString`；`@tynel/math`、`@tynel/text`、`@tynel/process`、`@tynel/io`、`@tynel/collections`、`@tynel/path`、`@tynel/fs` 与 `@tynel/time` 等原生函数直接调用先按源码从左到右顺序物化带准备语句的实参，再生成 NIR `native`（`OpNative`）节点指向稳定 Native ID（如 `tynel.math.pow`、`tynel.text.slice`、`tynel.io.write_stdout`、`tynel.collections.list_push`、`tynel.path.parse`、`tynel.fs.read_text_file`、`tynel.time.parse_utc_iso`），`: void` 语句调用外层包 `discard`。对于 `@tynel/collections` 等多态原生绑定，降低器先用 `InferNativeTypeParams`（容器与结果优先，配合 `NoInfer<T>` 参数约束，并在用户泛型函数单态化实例内通过当前类型替换表映射）解出具体元素类型并填入 `OpNative.TypeArgs`，实参则走 `valueAs` 保留可选属性默认装箱与可空联合包装；合并单元会为每个被实际引用的 `@tynel/*` 成员合成一次去重的 `DeclStdlib` 声明供调用与引用重映射。

## 模块体变成入口函数

NIR 只有函数，没有顶层语句。降低因此造一个 `main`：

| 源码 | 降到 |
| --- | --- |
| 顶层 `const` | 按源码顺序生成 `let` |
| 顶层 `console.log(x)` | `print` |
| 顶层 `f();` / `answer;` | `discard` |
| 函数声明 | 同名的 NIR 函数，按声明顺序排列 |
| 入口本身 | 追加在最后的 `main`，无参数、返回 `void` |

用户函数不能叫 `main`，否则与入口冲突，降低报 `lower.entry-conflict`。

函数名在生成任何函数体之前就全部登记好，所以自调用和调用后面才声明的函数都不需要特殊处理；NIR 验证器同样先登记全部签名，再检查函数体。递归的调用层与局部值见[直接递归与调用层](recursion.md)。

## 调用、丢弃与打印

源码里三种「一行只有一个表达式」的写法看起来很像，落到 NIR 是三件不同的事：

| 源码 | NIR | 结果去哪 |
| --- | --- | --- |
| `f();` | `discard` 调用 | 执行，结果丢弃 |
| `answer;` | `discard` 局部值 | 求值，结果丢弃，不打印 |
| `console.log(answer);` | `print` | 执行并写一行输出 |

`discard` 不是「什么都不做」。调用可能带副作用——`announce(7)` 里可能打印——所以求值必须发生；但表达式语句的语义是「值没人要」，因此不能顺手把它打印出去。`answer;` 就是最容易看出区别的例子：它求值成一个 number，然后丢掉，屏幕上什么都不该出现。

bridge 对这两种被丢弃的表达式处理不同：`void` 调用本身就是语句形状，直接放进函数体；`number` 表达式需要一个承接结果的位置，赋给一个从不读取的临时变量（详见 [bridge 说明](bridge.md)）。

## void 函数

`function announce(n: number): void { ... }` 降到同名的 `void` 函数。它有三种正常结束方式，都在降低阶段处理：

| 源码 | 降到 |
| --- | --- |
| `return;` | 空 `return` |
| 函数体最后一条语句之后自然结束 | 补一条空 `return` |
| 显式 `return value` | 拒绝：`lower.void-value` |

补空 `return` 不是装饰。Go 编译器把「没有函数体」当成外部声明，一条语句都没有的函数只生成符号、不生成代码，链接时会报 `function main is undeclared`——01.05 已经踩过这个坑。降低保证每个 `void` 函数至少有一条 `return`。

反过来，返回 `number` 的函数里写 `return;` 也是拒绝（`lower.missing-value`）。这两条 TypeScript 自己也会报错，降低再拦一次是因为它不假设事实一定来自刚跑过的检查器。

## 求值顺序

`console.log(add(log(1), log(2)))` 必须按 `log(1)`、`log(2)`、`add` 的顺序执行。降低保留表达式树的结构，不改写顺序；bridge 把它变成 Go 的调用表达式，Go 的实参从左到右求值，顺序因此保住。`bridge/tsgo/testdata/lower/order.ts` 就是这条验收，输出 `1 2 3`。

尾部可选参数省略时，降低器在已给实参之后补一个 `wrap undefined` 临时值，按参数声明的可空联合传入。已给实参仍按源码顺序求值；补出来的 `undefined` 没有副作用。显式传 `undefined` 走同一条 `valueAs` 装箱路径。默认参数仍拒绝，因为事实里没有保留初始化表达式，降低器不会凭空合成缺省值。

`const` 绑定成 `let` 是为了求值次数：`const x = f(); g(x, x)` 里 `f` 只该调用一次，直接把 `x` 内联进两处会调用两次。只有在不绑定时才谈得上「顺序」，绑定之后次数也固定了。

二元运算的两个操作数也可能各自带准备语句。`identity(flag ? mark(1) : mark(2)) + (flag ? mark(3) : mark(4))` 里，左侧的准备语句先算出三元实参，但 `identity(...)` 这次调用本身还没执行；右侧的三元式另带一份准备语句。降低器只要看见右侧有准备语句，就在左侧准备之后、右侧准备之前，把左侧最终表达式绑定成临时值，二元表达式改用 `local` 读它。左侧自带准备语句时也要这么做——准备语句只算出中间量，最终调用仍未执行。少这一步，`identity` 的副作用会被推迟到整个二元表达式求值时，跑到右侧副作用的后面。`tests/source/testdata/binary-order.ts` 锁住这条顺序，加法和比较各验一遍。

## 局部 let 与可变性

块内 `const` 和已初始化的 `let` 都降成 NIR 的 `let`，区别在 `mutable`：`const` 是 `false`（省略），`let` 是 `true`。降低器同时把声明 ID 和可变性写进当前作用域，后续赋值用它判断目标是否可写。

```json
{ "op": "let", "name": "x", "mutable": true,
  "value": {"op": "number", "bits": "0x3ff0000000000000"} }
```

局部值必须有初始值，因为 NIR 的 `let` 需要 `value`；能力检查在更早一步就拒绝未初始化的 `let`。模块级 `let` 和 `var` 不会进入降低阶段：能力检查先按 `cap.module-let` 或 `cap.unsupported-syntax` 拒绝。作用域用声明 ID 做键，块内同名 `let` 遮蔽外层时，两个声明各自有独立的 NIR 名字。

## 简单赋值、复合赋值与自增自减

`x = value;` 是一条独立语句，降成 NIR 的 `set`：

```json
{ "op": "set", "name": "x", "value": {"op": "binary", "operator": "+", ...} }
```

降低器先查目标声明：必须是 `let`、在当前作用域里、且 `mutable` 为真；右值按目标类型检查后先降成表达式，`set` 放在右值的准备语句之后。`x = x + 1` 里的 `local x` 因此读到写入前的值，写完后再读才是新值。

`x += rhs`、`x -= rhs`、`x *= rhs`、`x /= rhs` 作为独立语句或经典 `for` 的更新表达式时，同样降成准备语句加一条 `set`：`+=` 在目标是 `string` 时生成 `concat(local x, rhs)`，其余情况生成 `binary(op, local x, rhs)`。`x++`、`++x`、`x--`、`--x` 作为独立语句或 `for` 更新时，因为语句位置不读取表达式返回值，前/后缀统一降成 `set x = binary(+/-, local x, 1)`。

赋值、复合赋值或自增自减出现在表达式值位置（`const y = (x = 1)`、`const y = x++`）由能力检查先拒绝；降低器也会按 `lower.assignment-value` 或 `lower.bad-operator` 拒绝，不把它们悄悄降成“先写再取值”。`%=`、`&&=`、`??=` 等其他复合赋值不在降低器的运算符表里，能力检查会先给出 `cap.compound-assignment`。

## while 循环

`while (cond) { body }` 降成 NIR 的 `while`。条件的准备语句（短路、三元式、带副作用的调用）放进 `condPre`，条件本身放进 `cond`，循环体放进 `body`。验证器每轮先执行 `condPre`，再检查 `cond`；`body` 用独立的子作用域，循环体里的 `let` 不会泄漏到循环外。

循环体可以包含赋值、`if`、嵌套 `while`、经典 `for`、`for...of` 和 `do...while`。返回路径分析不把 `while` 当成“一定执行”：只有循环体里的 `return` 不算完整返回，函数末尾仍要有 `return`。`break` / `continue` 的跳转见下一节。

## for 循环

`for (let i = 0; cond; update) { body }` 不新增 NIR 操作，降低成一条初始化 `let` 加一个 `while`：初始化在循环前执行一次，条件和准备语句进入 `while` 的 `condPre` / `cond`，循环体末尾追加更新语句。

NIR 没有语句级块作用域包住初始化，因此循环变量使用 `i$for1` 这样的唯一名字，并在降低器的 for 作用域里登记声明身份。循环结束后 `i` 不再可见，源码里可以重新声明同名局部值，NIR 里是两个不同的名字。

`continue` 在 JavaScript 里先执行更新再检查条件；NIR 的 `continue` 只回到条件检查。降低器在循环栈里记录 for 的更新表达式，遇到指向该 for 的 `continue` 时先降低一次更新再生成 `continue`。正常路径的更新只放在循环体末尾，两个位置互斥，更新每次迭代只执行一次。`break` 和 `return` 跳过更新。

## for...of 循环

`for (const x of xs) { body }` 同样不新增 NIR 操作。可迭代对象先求值一次并物化成临时数组；降低器生成一个隐藏的可变下标（从 0 开始），条件写成 `index < len(array)`，循环体开头用 `index` 读出元素，再绑定成循环变量 `x$forN`，循环体末尾递增下标。隐藏下标的递增语句同时登记在循环栈里，`continue` 在跳转前补执行一次，语义与 for 的更新表达式相同；`break` 和 `return` 跳过递增。

循环变量是普通 `let`：`const` 保持只读，`let` 允许在循环体内重新赋值。元素读取本身使用只读的 `index` 绑定，循环变量另起一个名字，避免把只读绑定误当成可写变量。可迭代对象只求值一次，`for (const x of make())` 不会每轮调用 `make()`。

## do...while 循环

`do { body } while (cond)` 降低成 `while (true)`：循环体先无条件执行一次，末尾追加条件的准备语句和 `if (!cond) break`。所以条件每轮只求值一次，`break` 和 `return` 直接退出，不会额外检查条件。

`continue` 在 JavaScript 里跳向尾部条件，而不是直接回到循环开头。NIR 的 `continue` 只回到 `while` 的条件检查；由于外层条件是常量 `true`，降低器在循环栈里记录尾部条件，遇到该循环的 `continue` 时先降低一次同样的条件检查，条件为假就 `break`，否则再 `continue`。每次 `continue` 独立生成条件语句，副作用次数与源码一致。

`while (true)` 的循环体如果每条路径都 `return`，返回路径分析把它算作必然返回；因此 `do { return 1; } while (false)` 在循环后不需要再补 `return`。

## break 与 continue

降低器维护一个循环栈。每个循环帧记录正整数 id、该循环上的标签、for 的更新表达式、for...of 的隐藏下标递增和 do...while 的尾部条件；进入循环时压栈，退出时弹出。

不带标签的 `break` / `continue` 取栈顶，所以只作用于最近循环。带标签时从栈顶由内向外找 `labels` 含该名字的循环帧，找不到报 `lower.bad-label`。标签语句在降低内层循环之前登记名字，循环构造器建立帧时取走并清空，因此 `a: b: for (...)` 的帧记录 `[a, b]`，两个标签指向同一个循环。

`continue` 不是跳到循环体末尾，而是回到目标循环的条件检查；因此它先执行目标循环的下一轮步骤：for 的更新表达式、for...of 的隐藏下标递增、do...while 的尾部条件。`break` 跳过这些步骤。bridge 生成的 Go `continue` 也回到 `for` 开头，条件准备因此重新执行。

循环外的跳转由 TypeScript 先报 `TS1107`；手写 NIR 的目标不在当前循环栈里由验证器报 `nir.loop-target`。

## 一元负号与布尔取反

`-0` 在 JavaScript 里是负零，`0 - 0` 是正零，两者位模式不同。NIR 没有一元运算符，降低因此把 `-<字面量>` 直接折成位模式：`-0` 变成 `0x8000000000000000`，不经过运行时的取负。

这也限制了范围：一元负号只接受数字字面量。`-x` 需要一条取负指令，本阶段不提供；合法源码在能力检查阶段报 `cap.bad-unary`。降低器仍保留 `lower.bad-unary` 作为防御，只在绕过能力检查的伪造事实上触发。

`!` 不一样，它有对应的 NIR 操作：`!value` 降成 `not`，操作数与结果都是 `bool`。TypeScript 允许对数字取反（`!1` 是 `false`），但降低要求操作数的类型摘要是 `boolean`，否则报 `lower.bad-type`。

## 比较

比较运算降成 NIR 的 `compare`，结果是 `bool`。有序比较要求两侧类型摘要是 `number`；严格相等要求两侧同类型，除 `number`、`boolean`、`string` 与静态对象外，也接受同一元素类型的 `List<T>`（`list` 类型，按引用身份比较）以及可空联合与 `null` / `undefined` 比较。降低不改变操作数顺序，`mark(1) < mark(2)` 在 NIR 里仍是左 `mark(1)`、右 `mark(2)`，求值顺序由后端保证。

`==` 与 `!=` 不是 NIR 运算符，能力检查会先拒绝；如果事实绕过前端直接进来，降低按 `lower.bad-operator` 拒绝。浮点比较的结果见[比较语义](comparison.md)。

## 分支与局部值

`IfStatement` 降成 NIR 的 `if`：条件在**外层作用域**求值一次，`then` 与 `else` 各自降成一个语句块。不带花括号的单条语句也包成只有一个元素的块。`else if` 是 `else` 里再放一条 `if`，条件仍然在外层作用域求值；每条分支的语句块各自开一个子作用域。

函数体内的 `const`（包括分支里的）降成 NIR 的 `let`。骨架是 `VariableStatement → VariableDeclarationList → VariableDeclaration`，声明本身只带一个初始化表达式；本阶段一次只支持声明一个局部值。作用域用声明 ID 做键，沿父链查找：同一个块里重复定义报 `lower.duplicate-name`，子块可以遮蔽父块，退出子块后父块的值重新可见。

未选中的分支也照样降低。`if (false) { ... }` 不会在编译期被裁掉：能力检查已经遍历过它，降低也保留它的语句，运行时由 Go 的 `if` 决定是否执行。

独立语句块 `{ ... }`（不挂在 `if` 上）目前按 `lower.unsupported-statement` 拒绝：NIR 没有裸块语句，扁平化会丢掉作用域。嵌套块通过 `if` 的分支表达。

## 返回路径

有值函数降低后要过 `nir.BlockReturns`：一条 `return` 直接结束；`if` 只有两臂都存在且都结束时才算覆盖路径。缺路径时按 `lower.missing-return` 拒绝，位置来自 NIR 里那个 `if` 节点，而不是整个函数。

`return` 之后的语句仍然降低，NIR 保留它们，验证器也照样检查。bridge 在生成阶段遇到结束语句就停止，Go 编译器因此不会看到不可达代码。

`void` 函数正常结束：如果分支已经覆盖所有路径，不再补 `return`；否则补一条空 `return`，表示函数结束。

## 短路

`&&` 与 `||` 不降成纯表达式，而是降成 NIR 的 `short` 语句：左侧先赋给一个临时值，右侧的准备工作与右值放进 `short` 的 `right` 列表，只有左侧要求时才执行。表达式位置用 `local` 读取这个临时值，所以结果可以继续用在常量、条件、实参和返回值里。

降低器给表达式带一个准备语句列表。语句层先输出准备语句，再输出 `return` / `print` / `let` / `if`；`if` 的条件准备语句在 `if` 之前。调用实参按源码顺序处理：如果某个实参带准备语句，它之前的实参先物化成临时值，再执行准备语句，最后物化它自己。这样 `pair(mark(4, true), mark(5, true) && mark(6, false))` 的打印顺序仍是 `4`、`5`、`6`。

右侧块使用与表达式准备相同的一组操作（`let`、`short`、`select`、`object`、`array`、`tuple`、`index`、`wrap` 与 `unwrap`），它的局部值只对右值可见。`short`、`select` 和实参物化共用一个临时名分配器，结果名形如 `_tmp_1`。`_tmp_` 不是语言保留字，用户可以把它用作参数名、局部值名或模块常量名；分配器先登记这份事实里所有声明名，再递增序号跳过被占用的名字，所以临时名不会与源码里的名字冲突，临时名之间也不重名。

## 三元式

`cond ? then : else` 降成 NIR 的 `select`：条件在外层求值一次；两条分支各自带准备语句列表与结果表达式，只有选中的一条执行。结果绑定到临时值，`type` 由分支类型决定，后续表达式用 `local` 读取。

两条分支的类型 ID 必须一致；可执行类型包括标量、对象、数组和元组，联合结果尚未开放。分支准备块只允许 `let`、`short` 与 `select`，局部值只对对应的结果表达式可见。嵌套三元式的准备留在自己的分支里，不会提前执行。

## 降低阶段拒绝什么

降低不重复做类型检查，但它不盲信事实。下面这些情况会在降低时报错，并且不返回模块：

| 错误码 | 触发条件 |
| --- | --- |
| `lower.bad-type` | 操作数、实参、返回值、`let` 值或三元式分支的类型摘要与期望类型不符（标量、对象、数组、元组、可空联合或函数类型）；三元式两臂类型不同；`??` / `?.` / `?.[]` 左侧不是两成员可空联合，或 `?.` / `?.[]` 结果不是 `T \| undefined` |
| `lower.bad-arity` | 二元运算不是两个操作数、`return` 多个值、实参个数不在必填到总数区间内、`while` 不是两个子节点、`for` 的子节点个数不支持 |
| `lower.bad-operator` | 运算符不在算术、`??`、一元 `- +`、`!`、比较与短路之内（包括宽松 `==` / `!=`） |
| `lower.bad-unary` | 防御路径：伪造事实里一元负号作用在非字面量上；合法源码应先在能力检查报 `cap.bad-unary` |
| `lower.unknown-name` | 引用的声明不存在、参数不属于当前函数，或局部值不在当前作用域 |
| `lower.duplicate-name` | 同一个块里重复定义局部值 |
| `lower.bad-declaration` | 局部声明缺少声明身份、不是 `const` / `let`，或一次声明多个值；for 的初始化不是单个 `let` |
| `lower.missing-field` | 对象字面量缺少目标类型的必填字段；可选字段会补 `undefined`，不会触发 |
| `lower.assign-target` | 赋值目标不是直接名字 |
| `lower.assign-immutable` | 赋值目标不是可变的 `let` |
| `lower.assignment-value` | 赋值出现在表达式里 |
| `lower.bad-label` | 标签语句缺少标签名，或带标签跳转找不到对应循环 |
| `lower.loop-target` | `break` / `continue` 不在循环里 |
| `lower.module-const-in-function` | 函数内引用模块级常量（需要全局变量，本阶段没有） |
| `lower.function-value` | 函数作为值时缺少函数类型摘要，或其他不支持的声明种类作为值 |
| `lower.unsupported-arrow` | 防御路径：匿名函数缺少函数体，或函数表达式不是块体；合法源码应先在能力检查拒绝 |
| `lower.unknown-callee` | 调用目标不是本文件里的函数 |
| `lower.entry-conflict` | 用户函数占用了 `main` |
| `lower.missing-return` | 返回 `number` 或 `boolean` 的函数有路径没有 `return` |
| `lower.missing-value` | 返回 `number` 或 `boolean` 的函数里 `return` 不带值，或局部值缺少初始值 |
| `lower.void-value` | `void` 函数的 `return` 带返回值 |
| `lower.unsupported-statement` | 函数体或模块体里出现不支持的语句（包括独立语句块） |
| `lower.unsupported-expr` | 不支持的表达式种类 |
| `lower.bad-literal` | 数字字面量缺少位模式或位模式非法 |

这些错误都是**内部故障**（退出 5），不是源码错误：走到降低说明源码检查与能力检查都已经通过，此时对不上只能是编译器的前后两段不一致。

## 降低在会话关闭之后

降低只吃两样东西：源码快照和事实。事实是普通数据，会话早已关闭，所以降低阶段不可能「顺手再问一次检查器」。这条约束让降低可以离线重放——把一份事实存下来，之后任何时候都能生成同样的 NIR。

## 降低不做什么

- 不做常量折叠（除了 `-字面量` 这种表示上的必要折叠）、不做公共子表达式消除、不做内联。
- 不做寄存器分配或指令选择，那是 bridge 和 Go 编译器的事。
- 不生成任何 Go 源码。NIR 是唯一产物。
