# S7.6 规格：`enum`、函数重载与模块默认导出/`export *`

## 1. 背景与目标

本节点属于阶段七（S7.6），在既有 NIR Schema 5、零生成业务 `.go` 源码与零上游 runtime 补丁的前提下，补齐三组高频 TypeScript 工程语法与模块系统能力：

1. **确定性数字与字符串 `enum`**：支持顶层 `enum`（含 `export enum`、跨模块命名/命名空间/`export *` 导入），成员在编译期折叠为确定性 `number` 或 `string` 常量，可用于类型注解与穷尽 `switch`。
2. **函数重载（含类方法重载）**：支持同文件内多条重载签名搭配单一实现体，实现体提供唯一 NIR 函数体，调用点按前端解析到的窄化返回类型自动完成联合拆箱/重装箱。
3. **模块默认导出、默认导入与 `export * from`**：支持 `export default`（具名/匿名函数、具名/匿名类、任意表达式及已有声明引用）、`import Foo from`、混合导入 `import Foo, { bar } from`、`export { default as Foo } from`、`export { a as default }`，以及 `export * from` barrel 再导出。

## 2. 设计边界与非目标

### 2.1 `enum` 边界
- **支持**：
  - 顶层 `enum Name { ... }` 与 `export enum Name { ... }`。
  - 数字成员：默认从 `0` 起步自动递增；支持显式数字字面量及一元 `+`/`-` 数字字面量（如 `-1`），后续无初始值成员继续 `+1` 递增。
  - 字符串成员：显式字符串字面量或无插值模板字面量初始化。
  - 成员访问 `Color.Red` 与命名空间访问 `ns.Color.Red`：编译期直接折叠为 `OpNumber` / `OpString`，零运行时对象分配。
  - 作为类型注解、函数参数/返回值、对象字段与穷尽 `switch` 判别值。
- **明确拒绝（`Capability` 退出 3）**：
  - `const enum`（本阶段不开放内联擦除语义差异）。
  - 非常量/运行时计算初始化表达式（如 `A = compute()`、`A = x + 1`）与计算成员名。
  - 反向映射索引（`Color[0]`）。
  - 将 `enum` 标识符本身当作运行时对象值传递或打印（`const c = Color`、`console.log(Color)`）。
  - 局部块内 `enum` 声明。

### 2.2 函数重载边界
- **支持**：
  - 同文件内多条非 ambient 重载签名 + 单一实现体（普通函数、导出函数、默认导出函数，以及类实例/静态方法）。
  - 调用点返回类型为实现体联合返回类型的成员或子联合时，在降低阶段通过 `OpUnwrap` / `rewrapUnion` 精确转换，保持运行时标签安全。
- **保持不变**：
  - `declare function ...` 等无实现体的 ambient 声明继续按 `cap.unsupported-declaration` 拒绝。

### 2.3 模块默认导出与 `export * from` 边界
- **支持**：
  - `export default function foo(...) { ... }`、`export default function(...) { ... }`。
  - `export default class Foo { ... }`、`export default class { ... }`。
  - `export default expr;`（若 `expr` 为指向本地类/枚举/函数/常量的标识符则直接绑定该声明，否则合成为模块初始化顺序中的 `$default` 只读常量）。
  - `import Foo from "./m.ts"`、`import Foo, { bar } from "./m.ts"`、`import Foo, * as ns from "./m.ts"`、`import type Foo from "./m.ts"`。
  - `export { default as Foo } from "./m.ts"` 与 `export { a as default }`。
  - `export * from "./sub.ts"`（支持传递展开与标准库模块，遵循 ESM 规则自动跳过 `default`、允许显式导出遮蔽通配导出、允许菱形指向同一目标、拒绝指向不同目标的歧义冲突）。
- **拒绝**：
  - `export = expr`（CommonJS 导出赋值）继续按 `cap.unsupported-syntax` 拒绝。
  - 同一模块重复 `export default` 由 TypeScript 前端报错（源码错误退出 1）。
  - `export *` 引入同名但指向不同目标的冲突按 `module.duplicate-export` 拒绝（源码错误退出 1）。

## 3. 架构改动清单

本节点**不修改** NIR Schema、Go Fork 后端或 `runtime/` 包：

1. **前端事实协议（`compiler/frontend/`）**：
   - `facts.go`：新增 `DeclEnum` 与 `EnumMember` 结构及 `Declaration.EnumMembers`。
   - `validate.go`：校验 `DeclEnum` 与 `EnumMembers`；允许 `Export{Name: "*", FromModule: ..., FromName: "*"}`；允许调用点 `call.Result` 为被调函数实现体 `callee.Result` 联合的成员或子联合。
2. **前端适配层（`bridge/tsgo/_adapter/`）**：
   - `facts.go`：新增 `declareEnum`；跳过非 ambient 无体函数/方法重载签名并用 `GetSignatureFromDeclaration` 提取实现体返回类型；支持 `export default`（函数/类/表达式）、默认与混合 `import`、`export * from`；在 `target()` 中为匿名默认导出返回 `"default"`。
3. **模块符号表与合并（`compiler/modules/`、`compiler/merge/`）**：
   - 展开 `export *`（跳过 `default`、支持传递与标准库、检测歧义冲突、显式导出优先）。
   - 合并 `DeclEnum`（保留 `EnumMembers`）并重写跨模块枚举引用与命名空间枚举访问。
4. **能力检查（`compiler/capability/`）**：
   - 放行 `DeclEnum` 与 `EnumDeclaration`，校验并拒绝 `const enum`、计算初始化器、反向映射 `E[0]`、裸枚举标识符作值。
   - 放行 `ImportKind == "default"`、`ExportDeclaration(op="star")` 与 `ExportAssignment(op="default")`，拒绝 `export =`。
5. **降低器（`compiler/lower/`）**：
   - `EnumDeclaration` 作为编译期声明在模块初始化中忽略；`Enum.Member` 与 `ns.Enum.Member` 直接降低为 `OpNumber` / `OpString`；`switch` 穷尽性识别枚举成员字面量。
   - `directCall` 与 `tryClassMethodCall` 在调用点返回类型窄于实现体返回类型时自动生成 `OpUnwrap` / `rewrapUnion`。

## 4. 验收标准

- 新增端到端测试套件覆盖数字/字符串 `enum`、跨模块 `enum`、`switch` 穷尽、函数/方法重载、`export default` / `import default` / 混合导入、`export * from` barrel 再导出、`GOGC=1` 压测及全部负向拒绝场景。
- 既有旧负向夹具（`default-export-anon`、`default-export-named`、`cap-export-star`）按新能力同步更新。
- 全量编译器、运行时、工具链、架构守护、源码集成、`./bridge/go/check`、`./bridge/tsgo/check`、4 目标 `CGO_ENABLED=0` 交叉编译与 `git diff --check` 全部通过。
