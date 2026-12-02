# Tynel 类型系统与独立语义层规范（RFC）

> 状态：已定稿（Stage 9 `S9.0`，2026-12-02）
> 关联：[语言宪章](../../../LANGUAGE.md)、[Stage 9 实施计划](../../plans/stage-9.md)

## 1. 设计目标

Tynel 长期采用 TypeScript 语法作为源码入口，但语言的类型规则、子类型判定、控制流缩窄与诊断边界必须由 Tynel 自己定义并可独立执行，而不把上游 `typescript-go` Checker 当作黑盒裁判。

独立语义层位于 `compiler/sema`，遵循以下原则：

1. **零上游依赖**：只依赖 `compiler/frontend`、`compiler/source`、`compiler/diagnostic`，不出现任何 `typescript-go` 内部对象。
2. **结构化与确定性**：类型等价与子类型关系采用协归纳（coinductive）算法处理 `KindRef` 递归类型，绝不陷入死循环。
3. **编译期完全消解**：高级类型（交叉类型 `A & B`、`keyof T`、`T[K]`、`Partial`/`Required`/`Pick`/`Record`/`Omit`/`Readonly`）全部在语义层求值为规范结构类型，不向 NIR 与后端泄漏任何额外运行时表示。

## 2. 子类型关系（`AssignableTo(src, dst)`）

1. **顶/底与标量**：
   - `never` 可赋值给任意类型；
   - 严禁 `any`（按能力与语义规则拒绝）；
   - `number`、`boolean`、`string`、`void`、`null`、`undefined` 按同类别匹配；带字面量标签的 `string`/`number`/`boolean` 可赋值给对应宽基元类型。
2. **结构对象子类型**：
   - 若 `dst` 为 `object`，`src` 必须为 `object`；
   - 对 `dst` 的每个属性 `p`：若 `p.Optional == false`，`src` 必须拥有同名必选属性且 `AssignableTo(src.p, dst.p)`；若 `p.Optional == true`，`src` 可省略该属性，或拥有同名属性且其类型可赋值给 `dst.p | undefined`。
3. **容器与异步类型**：
   - `array<T>`、`list<T>`、`set<T>`、`promise<T>` 对元素类型协变校验；
   - `map<K, V>` 对键类型不变、对值类型协变；
   - `tuple<[T0, T1, ...]>` 要求长度相等且逐位 `AssignableTo`。
4. **函数类型**：
   - 参数逆变（`AssignableTo(dst.param[i], src.param[i])`），返回值协变（`AssignableTo(src.result, dst.result)`）；
   - 允许 `src` 忽略末尾多余参数（与 TypeScript 回调习惯一致）。
5. **联合与交叉类型**：
   - `src = A | B` 可赋值给 `dst` 当且仅当每个成员都可赋值给 `dst`；
   - `src` 可赋值给 `dst = X | Y` 当且仅当存在某个成员满足 `AssignableTo(src, member)`；
   - 交叉类型 `A & B` 在求值阶段扁平化合并对象属性；若同一属性出现互不兼容的类型则报 `sema.intersection-conflict`。

## 3. 用户类型守卫（`x is T`）与控制流缩窄

- 声明形如 `function isKind(v: A | B): v is A` 的函数，前端提取类型谓词 `{ ParamName, ParamIndex, TargetType }`；
- 调用点位于 `if (isKind(x))` 或三元条件时，`then` 分支将 `x` 缩窄为 `TargetType`，`else` 分支将 `x` 缩窄为联合差集 `(A | B) \ TargetType`；
- 缩窄结果直接驱动 `compiler/lower` 生成 `OpUnwrap`，零额外运行时类型标签开销。

## 4. 穷尽性检查

- 对 `switch (x.tag)` 覆盖判别联合全部字面量分支时，语义层确认分支穷尽，允许函数体不附加多余的兜底 `return`；
- 若遗漏分支且缺少 `default`，返回非 `void` 的函数报告 `sema.missing-return` / `sema.non-exhaustive-switch`。
