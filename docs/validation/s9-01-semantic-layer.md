# 节点 S9.1 验证报告：Tynel 自有语义层 `compiler/sema` 核心引擎

## 1. 交付摘要

本节点新建独立语义层包 `compiler/sema`（零 `bridge/tsgo` 依赖、零 Go 编译器内部对象依赖），直接消费 `compiler/frontend.Facts`、`compiler/source.Snapshot` 与 `compiler/diagnostic`，落地 Tynel 自有类型系统与模块语义校验核心：

- **类型求值与子类型引擎（`compiler/sema/types.go`）**：
  - 实现 `Evaluator`：`Resolve`（带环保护的 `KindRef`/`KindNamed` 展开）、`Evaluate`（交叉类型 `A & B` 扁平化合并与属性冲突检测、联合去重与 `never` 吸收）、`KeyOf`（`keyof T`）、`IndexAccess`（`T[K]`）以及 `Partial`/`Required`/`Readonly`/`Pick`/`Omit`/`Record` 内置工具类型求值；
  - 实现协归纳结构子类型判定 `AssignableTo(src, dst)`（支持 `never`、字面量向宽基元赋值、对象宽度子类型与可选属性、数组/List/Set/Promise 协变、Map 键不变值协变、Tuple 逐位协变、函数参数逆变与返回值协变、联合分配律及递归 `KindRef` 协归纳）；
  - 实现类型缩窄与差集代数 `Narrow(base, target)` 与 `Exclude(base, excluded)`。
- **独立模块语义校验器（`compiler/sema/check.go`）**：
  - 实现 `Check(snap, facts)`，产出统一 `sema.*` 源码诊断（`sema.type-mismatch`、`sema.arg-count`、`sema.immutable-assign`、`sema.intersection-conflict`、`sema.missing-return`、`sema.unknown-property`）；
  - 覆盖别名交叉冲突检查、非泛型具名调用实参数量与类型可赋值性检查、不可变 `const` 赋值与自增拦截、函数 `return` 类型一致性（含 `async` 函数解包 `Promise<T>`）、非 `void` 函数全路径返回覆盖以及对象属性访问检查。

## 2. 验证命令与结果

| 验证项 | 命令 | 结果 |
| --- | --- | --- |
| 独立语义层单元测试 | `go test -v -count=1 ./compiler/sema` | PASS（3/3 组：`TestStructuralSubtypingAndRecursiveTypes`、`TestAdvancedTypeEvaluation`、`TestSemaCheckDiagnostics`） |
| 全量编译器包回归 | `go test -count=1 ./compiler/...` | PASS（20/20 包通过） |
