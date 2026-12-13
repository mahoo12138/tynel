# Stage 28 开发计划：高频 TypeScript 表达力补全（零 NIR / 零 ABI 改动）

> 状态：已完成（2026-12-13）  
> 适用基线：`tynel 0.1.0`（`tynel-lang/1.0` / NIR Schema 7 `tynel-nir/7` / Runtime ABI v4 `tynel-runtime-abi/4`）  
> 核心约束：全程保持 NIR Schema 7 与 Runtime ABI v4 零变更、GoFork 与 C99 双后端行为完全对齐、`default` 与 `TYNEL_CHECKER=sema` 双检查器一致，并通过 `grammar-inventory --check` 与全量回归测试。

## 1. 目标

在语言核心冻结（`planned` 缺口清零）的基线上，按收益和工程依赖次序收敛 `docs/language/grammar-inventory-ts702.md` 中日常编写业务代码与 `packages/tynel-ui` 最常命中的一批 `deferred` 语法形式，全部在前端适配层、`compiler/sema`、`compiler/capability` 与 `compiler/lower` 内完成降级。

## 2. 分波次实施计划

### Wave 1（`S28.1`）：声明、控制流与字符串索引（5 项 Form 收敛）

- [x] `for-stmt.omitted-cond`：支持省略条件/初始化/更新的 `for` 循环（含 `for (;;)`、`for (let i = 0; ; i++)`、`for (; cond; )`、表达式初始化与逗号分隔更新，适配层显式编码 `for:icu` 消除歧义，保留 `Op == ""` 向后兼容）。
- [x] `var-decl.uninitialized-local`：支持未初始化局部 `let x: T;`（修复 SEMA `DeclLet` 必然赋值追踪 `sema.definite-assignment`，Lowering 层在零 NIR 变更下为所有类型生成类型安全的零值占位，覆盖普通与闭包堆装箱变量）。
- [x] `var-decl-list.multi-non-using` & `var-stmt.multi-declarator`：支持普通语句与 `for` 初始化中的多变量声明（`const a = 1, b = 2;`、`let a = 1, b = 2;`、`for (let i = 0, j = 10; ...)`，含多个被闭包捕获循环变量的每轮独立复制）。
- [x] `elem-access.string-index`：支持字符串下标访问 `str[i]`（及 `str?.[i]`），复现 UTF-16 code unit 单码元访问并复用双后端已有的 `tynel.text.char_at` 原语。

### Wave 2（`S28.2`）：块内局部声明与对象字面量表达力（3 项）

- [x] `func-decl.nested`：块内嵌套 `function` 声明（支持作用域内词法提升、自递归/相互递归、闭包捕获、`async` 与默认参数）。
- [x] `class-decl.local-block`：块内局部 `class` 声明（复用 Stage 23 一等类值基础设施，含外层闭包捕获、访问器、静态成员与 `instanceof`）。
- [x] `object-lit.method-or-accessor`：对象字面量内联方法 `{ m() {} }` 与访问器 `{ get x() {} }` / `{ set x(v) {} }`（含 `this` 绑定与外层闭包捕获）。

### Wave 3（`S28.3`）：泛型参数与类型系统表达力（4 项）

- [x] `param.generic-optional-default-rest`：泛型函数/方法的可选、默认与 `...rest` 剩余参数（含显式类型实参 `fn<T>()` 与方法默认参数 `this` 上下文）。
- [x] `spread.generic-or-stdlib-call`：泛型函数与泛型类方法调用点展开 `fn(...args)`（支持元组展开至固定参数与数组展开至 `...rest`）。
- [x] `type-predicate.asserts-this`：`this is T` 与 `asserts this` / `asserts this is T` 接收者类型谓词（含 SEMA 接收者流敏感缩窄与继承树对象布局 `defByID` 修复）。
- [x] `CallSignature`（`{ (x: T): R }`）与 `ImportType`（`import("./mod").Foo`）。

## 3. 验收标准

1. 每项能力均补充正向执行测试、负向诊断测试与 GoFork/C99 差分测试，并通过 `default` 与 `TYNEL_CHECKER=sema` 双模式验证。
2. 同步更新 `tools/grammar-inventory/{forms.go,evidence.go,spec.go}` 并运行 `go run ./tools/grammar-inventory --write` 与 `--check`。
3. 零 NIR Schema 变更、零 Runtime ABI 变更、零回归。
