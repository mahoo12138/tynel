# S9.2 验证记录：用户类型守卫 `x is T` 与增强控制流缩窄

## 验证目标

验证 Tynel 在前端事实层、独立语义层 `compiler/sema`、能力白名单与原生降低全链路中对用户类型守卫（`x is T`）与增强控制流缩窄的完整支持：

1. `bridge/tsgo/_adapter/facts.go` 通过 `GetTypePredicateOfSignature` 提取函数与类方法的类型谓词（`kind`、`parameterName`、`parameterIndex`、`type`），写入 `frontend.Declaration.TypePredicate` 并由 `frontend.Validate` 与 `frontend.Combine` 保持一致与重映射安全。
2. `compiler/sema/check.go` 实现类型守卫签名校验（`sema.invalid-type-predicate`）与流敏感类型缩窄引擎：支持用户类型守卫调用 `isFoo(x)`、取反 `!cond`、逻辑短路 `&&` / `||`、三元式 `? :`、`typeof`、空值判等、判别联合字段判等以及提前 `return`/`throw` 后的后续语句缩窄。
3. `compiler/capability` 放行 `x is T` 布尔类型守卫，并按退出码 `3`（`cap.unsupported-syntax`）明确拒绝尚未纳入运行时子集的 `asserts` 断言谓词。
4. 端到端编译为原生可执行文件，在 `GOGC=1 GOMAXPROCS=1` 激进 GC 模式下输出与预期逐字节一致。

## 验证命令与结果

| 检查项 | 命令 | 结果 |
| --- | --- | --- |
| 前端适配层同步 | `./tools/toolchain/prep --frontend-only` | PASS |
| 编译器全包单元测试 | `go test -count=1 ./compiler/...` | PASS（20/20 包，含 `TestSemaTypeGuardsAndFlowNarrowing`） |
| 端到端类型守卫与 GC 压力测试 | `go test -v -count=1 ./tests/source -run TestS92` | PASS（`TestS92TypeGuardsAndNarrowing`，1.82s） |

## 覆盖场景

- 判别联合用户类型守卫：`isDog(p): p is Dog`、`isCat(p): p is Cat`、否定分支 `!isCat(p)`、三元式与 `&&` 短路缩窄。
- 标量联合用户类型守卫：`isString(v): v is string`、`isNumber(v): v is number`。
- 可空类实例类型守卫：`isBox(b: Box | null): b is Box`。
- 类方法类型守卫：`Classifier.isDogMethod(p: Pet): p is Dog`。
- 负面用例：`asserts x is number` 断言谓词被能力层按退出码 `3` 拒绝；不合法谓词目标类型被 `compiler/sema` 报 `sema.invalid-type-predicate`。
