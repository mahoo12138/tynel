# S9.3 验证记录：高级类型演算与内置工具类型

## 验证目标

验证 Tynel 在不改动 NIR Schema 6 协议的前提下，全面开放以下 TypeScript 高级类型演算与内置工具类型，并在 `GOGC=1 GOMAXPROCS=1` 下通过原生编译与运行验收：

1. **对象交叉类型展平（`A & B`、嵌套 `A & B & C`）**：`compiler/frontend.Facts.FlattenIntersection` 负责将对象交叉类型展平为规范化 `KindObject`（同名属性检查冲突、合并可选/必填属性），`SameTypeSubst`、`compiler/capability` 与 `compiler/lower` 均按展平后的静态对象布局处理并降低为 NIR Schema 6 `TypeKindObject`。
2. **`keyof T` 与索引访问 `T[K]`**：完整支持对象键联合推导与索引属性提取。
3. **内置工具类型**：完整支持 `Partial<T>`、`Required<T>`、`Readonly<T>`、`Pick<T, K>`、`Omit<T, K>`、`Record<K, V>`。
4. **泛型约束（`T extends Base`、`T extends Base & Named`）与默认类型参数（`<T = number>`）**：`bridge/tsgo/_adapter/facts.go` 为 `KindTypeParameter` 提取 `Constraint` 字段，`compiler/capability` 沿约束校验泛型函数体内的属性访问，`compiler/lower` 在单态化期间按具体类型实参替换并降低为 `OpGetField`。

## 验证命令与结果

| 检查项 | 命令 | 结果 |
| --- | --- | --- |
| 前端适配层同步 | `./tools/toolchain/prep --frontend-only` | PASS |
| 编译器全包单元测试 | `go test -count=1 ./compiler/...` | PASS（20/20 包） |
| 端到端高级类型与 GC 压力测试 | `go test -v -count=1 ./tests/source -run TestS93` | PASS（`TestS93AdvancedTypesAndUtilities`，1.38s） |
