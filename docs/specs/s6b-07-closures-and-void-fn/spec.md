# S6B.7 规格说明：`void` 匿名函数与词法闭包捕获

> 关联计划：[docs/plans/stage-6b.md](../../plans/stage-6b.md)  
> 关联决策：[ADR 0006](../../decisions/0006-bootstrap-readiness-language-and-stdlib.md)  
> 前置工作包：`S6B.1`（对象/数组写入）、`S6B.6`（`c660b54`）

## 1. 目标与边界

本工作包放开 `void` 箭头函数/匿名函数表达式与外层词法变量捕获，使 Tynel 能够自然编写回调、状态累加器、工厂函数与排序/遍历高阶函数，为 Wave B（`@tynel/collections` 回调排序、`@tynel/json` 等）及 Wave C 自举试金石扫清高阶函数表达障碍。

### 1.1 支持范围

1. **`void` 匿名函数与函数表达式**：
   - 允许返回类型为 `void` 的箭头函数（表达式体与块体）和匿名函数表达式（块体），如 `const log = (x: number): void => { console.log(x); };`、`const noop = (): void => {};`、`const bump = (n: number): void => { total += n; };`。
   - 允许将 `void` 函数值作为参数传递、存入局部/对象/数组/变量，并在表达式语句中通过 `fn(args)` 间接调用（同时允许 `void` 表达式体箭头函数丢弃内部表达式结果）。
   - `void` 函数值的可选调用 `fn?.(args)` 仍保持按既有规则拒绝（无值可装箱成 `T | undefined`）。
2. **词法闭包捕获（只读 `const` / 参数 / 可变 `let` / 多层嵌套）**：
   - 允许箭头函数与匿名函数表达式捕获外层函数的参数、局部 `const`、局部可变 `let`、解构绑定以及外层匿名函数的参数与局部变量（支持任意多层嵌套闭包与闭包返回闭包）。
   - 捕获外层**只读**绑定（`const` 或不可变参数）直接按值捕获；捕获外层**可变** `let`（无论在内层读取还是写入）统一装箱为单字段堆单元对象（`{ v: T }`），外层与所有内层闭包共享同一堆单元，读取与写入均立即可见且 100% Go GC 指针可见。
   - **循环每轮独立闭包语义**：
     - 经典 `for (let i = 0; i < n; i++)` 中若循环头 `let i` 被循环体内的闭包捕获，每轮迭代均持有独立的堆单元（在进入更新表达式与 `continue` 前分配新单元并复制当前值，随后在新单元上执行更新，与 ECMA-262 `CreatePerIterationEnvironment` 及 Node.js 行为完全一致）。
     - `for (const x of xs)` / `for (let x of xs)` 每轮循环体均创建新绑定（`let` 被捕获时每轮分配新堆单元），各轮闭包互不串味。
   - 模块级 `const` 继续直接通过 `OpGlobal` 读取，无需额外进入闭包捕获列表。
3. **NIR Schema 4 与 Go Fork 降低**：
   - NIR 新增语句操作 `OpClosure = "closure"`（或表达式操作 `OpClosure = "closure"`，带 `Function`、`Type`、`Args`）：将提升后的顶层实现函数（前置 `len(Args)` 个捕获参数）与当前作用域的捕获值打包为目标函数类型 `Type` 的原生 Go `func` 值。
   - Go Fork (`toolchain/go/overlay/cmd/compile/internal/tynel/`) 通过 `ir.NewClosureFunc` + `ir.NewClosureVar` 构造原生 Go 闭包包装，完全由 Go 编译器自身的逃逸分析、walk 与 SSA 处理，零 `src/runtime` 补丁、零反射、零 `unsafe`。

### 1.2 明确拒绝项（负向边界）

- 函数值（含闭包）仍不支持 `===` / `!==` 身份比较（`cap.bad-type`）。
- 仍禁止 `console.log(fn)` 直接打印函数值（`cap.bad-console-call`）。
- 仍禁止 `void` 匿名函数调用结果出现在需要值的位置（`cap.void-value`）。
- 仍禁止 `void` 函数值的可选调用 `fn?.()`（`cap.unsupported-syntax`）。
- 仍禁止跨模块捕获非 `const`（模块级 `let` 继续报 `cap.module-let`）。

## 2. 验收标准

1. **正向验收**：
   - `void` 箭头函数（块体/表达式体）与 `void` 函数表达式作为回调、累加器、高阶参数正常运行。
   - 捕获只读 `const`、外层参数、可变 `let` 计数器（多闭包共享读写）、多层嵌套闭包（闭包返回闭包）、带默认/剩余参数与解构的闭包正常运行。
   - `for (let i = 0; i < n; i++)`（含 `continue` 与循环体内修改 `i`）和 `for (const/let x of xs)` 循环体内创建闭包数组，各闭包按每轮独立绑定输出，与 ECMA-262 语义一致。
   - Go GC 压力测试（`GOGC=1` 下创建并调用大量闭包与共享堆单元）零崩溃、零悬垂指针、结果精确一致。
2. **负向验收**：
   - 既有负例（`function-print`、`function-equality`、`optional-chain-call`、`module-let` 等）继续按预期错误码拒绝；原 `function-capture`、`function-block-arrow`、`function-expression-capture` 转正或补齐新负例验证。
3. **全量回归与红线**：
   - Go Fork 重编与 `--test-fork` 全绿；全量 `go test`、`./bridge/tsgo/check`、`./bridge/go/check`、`git diff --check` 全部通过；零 `src/runtime` 补丁、零业务 `.go` 代码生成。
