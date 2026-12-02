# S9.1 规格说明：Tynel 自有语义层 `compiler/sema` 核心引擎

## 1. 目标

新建独立包 `compiler/sema`，不依赖 `bridge/tsgo` 或 Go Fork，直接消费 `compiler/frontend.Facts` 与 `compiler/source.Snapshot`，提供可独立测试的类型检查与语义分析核心：

1. **类型规范化与求值（`EvaluateType`）**：解析 `KindRef`、`KindNamed`、交叉类型 `A & B` 扁平化合并（检测冲突属性）、联合类型去重与 `never` 吸收。
2. **结构子类型判定（`AssignableTo`）**：支持标量、字面量、结构对象（含可选属性与宽度子类型）、数组/元组/集合/Promise、函数逆变参数与协变返回值、联合类型以及 `KindRef` 递归类型协归纳。
3. **联合差集与缩窄辅助（`NarrowType` / `ExcludeType`）**：为 `S9.2` 用户类型守卫 `x is T` 与控制流缩窄提供类型代数运算。
4. **模块语义校验（`Check`）**：
   - 拦截非法 `any`、冲突交叉类型、重复声明；
   - 校验 `const` / `readonly` 不可变绑定不被赋值（基于 `Facts` 引用与写操作）；
   - 校验调用实参数量与类型可赋值性（支持可选/默认/剩余参数与泛型替换）；
   - 校验函数声明返回值与 `return` 语句类型一致性，以及非 `void` 函数全路径返回覆盖。

## 2. 诊断码约定

所有独立语义诊断均使用 `diagnostic.Source` 类别（退出码 `1`）与 `sema.*` 错误码：

- `sema.type-mismatch`：赋值、传参或返回值类型不满足 `AssignableTo`
- `sema.arg-count`：调用实参数量不在形参 `[min, max]` 区间内
- `sema.immutable-assign`：对 `const` 绑定或只读属性写入
- `sema.intersection-conflict`：交叉类型合并时同名属性类型冲突
- `sema.missing-return`：非 `void` 函数存在未返回路径
- `sema.unknown-property`：访问对象类型上不存在的属性
