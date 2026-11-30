# S6B.6 规格说明：模板字符串插值、默认/剩余参数、解构与模块转发

- **任务编号**：`S6B.6`
- **前置依赖**：`S6B.3`（模块级 `const` 与 `Globals`）、`S6B.5`（字面量类型、判别联合与 `switch`）
- **关联文档**：[ADR 0006](../../decisions/0006-bootstrap-readiness-language-and-stdlib.md)、[Stage 6B 实施计划](../../plans/stage-6b.md)

## 1. 目标与范围

补齐中大型 TypeScript 工程与自举编译器核心高频使用的四类语法与模块机制，同时继续守住零 `.go` 用户代码生成、零 JS 引擎、零 `src/runtime` 补丁及 `tynel-native-abi/1` 零破坏红线：

1. **模板字符串插值（`` `...${expr}...` ``）**：
   - 支持任意数量的 `${expr}` 插值段与静态文本段交替拼接，严格按源码从左到右求值并物化每一段插值结果后再拼接。
   - 允许插值表达式类型为 `string`、`number`（含字面量）或 `boolean`（含字面量）。
   - **数值插值拼写与 Node.js / ECMA-262 `ToString(number)` 对齐**：`-0` 格式化为 `"0"`，`+Infinity` 为 `"Infinity"`，`-Infinity` 为 `"-Infinity"`，`NaN` 为 `"NaN"`，有限数采用最短可回读十进制（与 `console.log(-0)` 输出 `-0` 的既有约定分开，通过独立辅助函数 `tynelrt.NumberToString` 与 NIR 一元表达式 `op: "toString"` 实现，不改动既有 `PrintFloat64` 及 `111` 项标准库绑定）。
   - 布尔值插值通过 `OpSelect` 折叠为 `"true"` / `"false"`。
   - 拒绝对象、数组、函数值、联合、空值等非标量插值（`cap.bad-type`）。
2. **默认参数与尾部剩余参数**：
   - **默认参数**（`a: number = expr`）：支持顶层函数与匿名函数/箭头函数；默认值表达式在实参省略或显式传入 `undefined` 时于函数入口按从左到右顺序惰性求值，允许引用前面的形参。
   - 实现策略：NIR 函数签名将带默认值的形参编码为 `T | undefined`，调用点省略时传 `wrap(undefined)`、传入 `T` 时传 `wrap(v)`、传入 `T | undefined` 时直传；函数入口生成 `OpSelect(is(raw, undefined), initExpr, unwrap(raw, T))` 绑定到局部 `T`。
   - **尾部剩余参数**（`...args: T[]`）：支持顶层函数与匿名函数/箭头函数；函数签名在 NIR 中为常规 `Array<T>`，调用点将尾部 0..N 个实参按左到右求值并打包为 `OpArray<T>` 传入。
   - 拒绝非数组类型的剩余参数、泛型函数的默认/剩余参数（若无法推断）及调用点展开实参 `fn(...xs)`（`cap.unsupported-syntax`）。
3. **基础解构声明与参数解构**：
   - **对象解构**（`const { kind, line: l = 0 } = tok`、`let { a, b } = obj`、`{ inner: { x } }`）：支持单层与安全嵌套的静态对象解构、属性重命名与可选属性默认值（当源属性为 `T | undefined` 且提供默认值时按 `OpSelect` 惰性求值）。
   - **定长元组解构**（`const [head, tail] = pair`、`const [, second] = pair`）：支持按编译期位置索引解构定长元组及空位跳过（`OmittedExpression`）与可选元素默认值。
   - **参数解构**（`function f({ x, y = 1 }: Point)`、`function g([a, b]: [number, string])`）：形参在 NIR 中使用合成名接收对象/元组，函数入口复用同一套解构降低逻辑绑定各叶局部值。
   - 拒绝解构剩余元素（`...rest`）、计算属性名（`{ [k]: v }`）以及动态数组 `T[]` 解构（`cap.unsupported-syntax`）。
4. **模块再导出与命名空间导入**：
   - **模块再导出**：支持 `export { a, b as c } from "./sub.ts"`、`export type { T } from "./types.ts"` 与本文件 `export { a, b as c }`；依赖图自动纳入值再导出边并按 `graph.cycle` 拦截循环再导出；符号表与合并器沿再导出链解析最终声明 ID（含跨模块重命名）。明确拒绝 `export * from "..."`（`cap.unsupported-syntax`）。
   - **命名空间导入**：支持 `import * as mod from "./mod.ts"`（含项目模块与 `@tynel/*` 标准库模块）上的静态成员访问 `mod.fn(...)` / `mod.CONST`；将命名空间标识符当作裸值传递/赋给变量时按 `cap.unsupported-syntax` 拒绝。

## 2. 负向边界与诊断

- 模板插值传入对象/数组/函数/联合 → `cap.bad-type`。
- 调用点实参展开 `fn(...xs)`、解构剩余元素 `const { a, ...rest } = o` / `const [x, ...xs] = t`、动态数组解构 `const [a] = numArr`、`export * from "./sub.ts"`、命名空间对象作为值传递 → `cap.unsupported-syntax`。
- 循环再导出（`a.ts` 再导出 `b.ts` 且 `b.ts` 再导出 `a.ts`）→ `graph.cycle` / `module.reexport-cycle`。
- 默认导入 `import foo from "./sub.ts"` 保持拒绝（`cap.unsupported-syntax`）。

## 3. 验收标准

- 新增模板插值（含求值顺序、`-0`/`±Infinity`/`NaN`/`boolean`）、默认与剩余参数（含副作用惰性求值、前参引用、箭头函数）、对象与元组解构（含嵌套、重命名、默认值、参数解构）端到端测试及负例，输出与 Node 22 逐字节一致。
- 新增跨模块再导出链、纯类型再导出、循环再导出与命名空间导入（含 `tynel run` / `tynel dump modules` / `tynel doc` / `tynel lsp`）CLI 与单元测试。
- Go Fork 重编通过、`--test-fork`、全量 43 包 `go test -count=1`、`./bridge/tsgo/check`、`./bridge/go/check` 与 `git diff --check` 全绿。
