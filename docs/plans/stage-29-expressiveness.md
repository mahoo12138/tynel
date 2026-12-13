# Stage 29 计划：模块顶层控制流、自动访问器、块级标签、枚举增强与生成器表达式

- **目标**：在 **严格保持 NIR Schema 7 (`tynel-nir/7`) 与 Runtime ABI v4 (`tynel-runtime-abi/4`) 零改动**、零 `any`/`as`/`<T>x`/`x!`/`var` 红线的前提下，分 3 个 Wave 消化语法盘点中的高价值、低风险剩余语法缺口，并补齐 Stage 28 Wave 2 的 3 条对象字面量成员盘点状态同步。
- **双端与双检查器约束**：所有 Wave 必须同时通过 GoFork / C99 (`TYNEL_BACKEND=c99`) 以及默认 (`tsgo + sema`) / `TYNEL_CHECKER=sema` Parity 验证，并保持 `go run ./tools/grammar-inventory --check` 全绿。

## Wave 1（`S29.1`）：模块顶层控制流 + 非循环标签语句 + 对象字面量成员盘点同步

1. **Stage 28 Wave 2 盘点状态同步（3 条 Form）**：
   - `method-decl.object-literal`
   - `get-accessor.object-literal`
   - `set-accessor.object-literal`
2. **模块顶层控制流（6 条 Form）**：
   - `if-stmt.module-top-level`
   - `do-stmt.module-top-level`
   - `while-stmt.module-top-level`
   - `for-stmt.module-top-level`
   - `for-in.module-top-level`
   - `for-of.module-top-level`
   - 保持模块级 `let` 禁止策略（`cap.module-let`），仅允许在模块顶层控制流块与 `for` 初始化器中使用块级 `const`/`let`。
   - 模块初始化期 TDZ 检查（`checkModuleConstTDZ`）覆盖顶层控制流与标签/块语句。
3. **非循环标签语句（1 条 Form）**：
   - `labeled-stmt.block-or-if`：支持 `label: { ... break label; }` 与 `label: if (...) { ... break label; }`（含多层堆叠标签），在 Lowering 阶段复用 1-shot `OpWhile(true) { ...; OpBreak }` 零 NIR 变更实现。
   - 严格拒绝指向非循环标签的 `continue label;`（`cap.bad-label` / `lower.bad-label`），并确保循环/switch 内嵌带标签块中的无标签 `break;` 仍跳出外层循环/switch 而非标签块。

## Wave 2（`S29.2`）：TS 4.9 Auto-Accessor + 生成器函数表达式

1. **自动访问器（`AccessorKeyword`）**：
   - 支持类实例与静态 `accessor x: T = init` / `static accessor y: T = init`，在前端/Lowering 去糖为隐藏私有 backing field 与对应 getter/setter 方法。
2. **生成器函数表达式（`func-expr.generator`）**：
   - 支持 `function*() { ... }` 与 `async function*() { ... }`，复用现有生成器/异步生成器状态机 Lowering 通道。

## Wave 3（`S29.3`）：枚举增强

1. **const enum 与计算枚举成员（`enum-decl.const-or-computed`、`enum-member.computed`）**：
   - 支持 `const enum` 与常量折叠/计算初始化器枚举成员。
2. **块级局部枚举（`enum-decl.local-block`）**：
   - 支持函数与块作用域内的局部 `enum` 声明与成员读取。
