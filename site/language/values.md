# 类型系统与值模型

Tynel 拥有独立于前端的语义引擎 `compiler/sema`（可通过 `TYNEL_CHECKER=sema` 切换独立模式），与 `tsgo` 类型检查器协同或独立验证结构子类型、控制流缩窄、求值顺序与副作用边界。

## 标量与字符串

- **`number`**：统一使用 IEEE 754 binary64（`float64`），严格遵守 `-0`、`NaN` 与 `±Infinity` 比较规则；算术与位运算均按源码从左到右求值。
- **`boolean`**：编译为原生 `bool`，条件表达式与 `!` 运算符只接受 `boolean`，不执行数字或字符串真假隐式转换。
- **`string`**：采用 UTF-16 code unit 语义（`"😀".length === 2`），与 ECMA-262 及 `@tynel/text` 保持一致；`+` 只允许两个 `string` 或两个 `number`，拼接数字请使用模板字面量 `` `count = ${n}` ``。

## 对象、数组与元组

- **对象与接口**：接口和对象类型别名在降低阶段展开为固定形状（支持可选属性 `prop?: T` 与字段读写），结构相同的形状在 NIR 类型表中自动去重；`===` 比较引用身份。
- **数组与元组**：数组元素访问在运行时检查整数性与越界（越界按数据错误退出 `6`，不产生 `undefined`）；元组支持具名成员 `[x: number, y?: string]`，常量索引越界在编译期拒绝。
- **泛型集合**：需要动态扩容的切片或映射容器由 `@tynel/collections` 提供无 `any` 装箱的单态化 `List<T>` 及内置 `Map` / `Set`。

## 联合类型、缩窄与空值运算

- 支持 `T | null`、`T | undefined` 与多成员判别联合（Discriminated Unions）。
- 物理表示采用 `tag int32` + 成员 payload，`unwrap` 前强制标签校验。
- 控制流缩窄与空值运算符（`??`、`?.`、`?.[]`、`?.()`）均保证左侧只求值一次。

## 泛型、高级类型与类模型

- **泛型与类型演算**：支持型变感知 `infer`、条件类型（含分布规则）、映射类型、模板字面量类型、`typeof` 类型查询、多态 `this` 类型、递归类型以及防止发散的类型求值预算。
- **一等类与构造器**：自 NIR Schema 7 / Runtime ABI v4 起，类声明与类表达式统一具备一等构造器类型（`TypeKindConstructor`），支持 `extends` 继承链、`#private` 字段、`static { ... }` 初始化块、`new.target` 与 `instanceof`。
