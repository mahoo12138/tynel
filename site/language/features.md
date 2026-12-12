# 语言特性总览

Tynel 以 **TypeScript 7.0.2**（`microsoft/typescript-go` `typescript/v7.0.2`）为语法基线，规范版本 **`tynel-lang/1.0`**。所有语法覆盖与缺口均由 `tools/grammar-inventory` 对上游全部 **351** 个 `ast.Kind` 逐节点审计，`planned` 缺口已清零。

## 已支持的语言能力

### 基础类型与字面量
- `number`（IEEE 754 binary64，完整保留 `-0`、`NaN`、`±Infinity` 语义）、`boolean`、`string`（UTF-16 code unit 语义）、`void`、`null`、`undefined`、`unknown`、`never`
- 模板字面量（`` `hello ${name}` ``）与标签模板表达式（`` tag`...${x}` ``）
- RE2 线性时间正则字面量（`/pattern/flags`，支持无状态 `i`、`m`、`s` 标志）

### 复合结构与面向对象
- 静态对象字面量（含简写属性 `{ x, y }`、对象展开、可选属性 `y?: T`、字段读写）
- 同质数组与定长/具名/可选元组（`[x: number, y?: string]`），运行时严格边界检查
- `interface`、递归与泛型类型别名、条件类型、映射类型、模板字面量类型、`typeof` 类型查询、多态 `this` 类型、`satisfies`
- `class` 声明与一等类表达式（`const C = class {}`）、继承与 `super`、`#private` 私有成员、`static { ... }` 静态初始化块、`new.target`、`instanceof` 与动态唯一类 ID

### 函数、泛型与闭包
- 顶层函数、尾部可选参数、默认参数、箭头函数（表达式体与块体）、匿名函数表达式与词法闭包捕获
- 泛型函数与泛型接口/类（调用点上下文推导 + 单态化）

### 控制流、异常与资源管理
- `if / else`、`switch`、三元表达式、布尔短路（`&&` / `||`）、空值合并（`??`）、可选链（`?.`、`?.[]`、`?.()`）、逻辑与幂复合赋值（`||=`、`&&=`、`??=`、`**`、`**=`）
- `while`、`do...while`、经典 `for`、`for...of`（支持数组、Generator 与解构循环变量）、`for await...of`、`for...in`、循环标签（`break outer` / `continue outer`）
- `try / catch / finally / throw` 结构化异常、`using` 确定性资源释放

### 异步与并发
- `async / await`、`Promise`、`Generator` 与 `AsyncGenerator`
- 经 `@tynel/async` 与 `@tynel/sync` 提供的 `Task`、`TaskGroup`、`Channel`、`Select`、`Mutex`、原子操作与 `Timer` / `Ticker`

## 明确拒绝的静态安全红线

为了保证原生编译期的确定性与内存/类型健全性，以下动态或逃逸特性被永久拒绝（按能力限制退出码 `3` 报错）：

| 被拒绝特性 | 原因 |
| --- | --- |
| `any`、类型断言 `as` / `<T>x`、非空断言 `x!` | 破坏静态类型健全性与确定性内存布局 |
| 宽松相等 `==` / `!=`、隐式 `string + number` 拼接 | 禁止隐式类型强转，要求显式 `===` / `!==` 与模板字符串 |
| `var`、`with`、`delete` | 禁止非块级作用域与运行时动态形状变异 |
| `eval`、动态 `Function`、`Proxy`、原型链篡改 | 禁止运行时代码生成与动态派发 |
| 顶层函数命名为 `main` | 保留为编译器内部固定入口名 |
