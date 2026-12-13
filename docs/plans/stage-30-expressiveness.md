# Stage 30 计划：元属性（`import.meta` / `new.target`）、`debugger`、标准库调用展开与静态 JSON 导入属性

- **目标**：在 **严格保持 NIR Schema 7 (`tynel-nir/7`) 与 Runtime ABI v4 (`tynel-runtime-abi/4`) 零改动**、零 `any`/`as`/`<T>x`/`x!`/`var` 红线的前提下，分 3 个 Wave 消化语法盘点中所有零 NIR 成本的高价值剩余项，将 `GrammarForm` 的 `deferred` 项从 5 条压降至 3 条，并同步消化 3 个 `deferred` parse-tree 节点。
- **双端与双检查器约束**：所有 Wave 必须同时通过 GoFork / C99 (`TYNEL_BACKEND=c99`) 以及默认 (`tsgo + sema`) / `TYNEL_CHECKER=sema` Parity 验证，并保持 `go run ./tools/grammar-inventory --check` 全绿。

## Wave 1（`S30.1`）：`import.meta`、构造器外 `new.target` 与 `debugger` 语句

1. **元属性增强（`meta-prop.import-meta-or-outside-ctor`）**：
   - 支持构造器外普通函数/方法中的 `new.target`：在非构造器上下文直接编译期折叠为 `undefined`（`OpUndefined`）。
   - 支持 `import.meta.url`、`import.meta.filename`、`import.meta.dirname`：在编译期按当前模块路径静态折叠为只读 `OpString` 常量（`url` 为 `file://` URI，`filename` 为绝对路径，`dirname` 为所在目录路径）；裸 `import.meta` 作为运行期对象传递或访问未知属性仍显式拒绝。
2. **`debugger` 语句（`DebuggerStatement`）**：
   - 在模块顶层、函数体与控制流块中允许 `debugger;` 语句，在 Lowering 阶段降为空操作（no-op，预留后续与 `tynel debug` 断点集成）。

## Wave 2（`S30.2`）：标准库原生调用点展开（`spread.generic-or-stdlib-call`）

1. **标准库与原生可变参数调用点展开（`SpreadElement`）**：
   - 支持 `Math.max(...xs)`、`Math.min(...xs)`、`Math.hypot(...xs)`、`console.log(...args)` 以及定长元组/数组展开传入标准库原生函数（如 `Math.pow(...pair)`、`String.fromCharCode(...codes)` 等）。
   - 保持严格从左到右求值顺序与零 NIR 变更，在 GoFork 与 C99 双后端保持行为一致。

## Wave 3（`S30.3`）：ES2025 静态 JSON 导入属性（`ImportAttributes` / `ImportAttribute`）

1. **静态 JSON 模块导入（`with { type: "json" }`）**：
   - 支持 `import data from "./data.json" with { type: "json" }`（模块图解析 JSON 依赖，编译期解析并生成强类型只读常量对象/数组/原始值，不修改 NIR Schema 与 Runtime ABI）。
   - 保持未知导入属性类型（如非 `json`）及不支持的断言形式显式按能力规则拒绝。
