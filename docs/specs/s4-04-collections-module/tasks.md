# S4.4 `@tynel/collections` 基础切片任务清单

- [x] 1. `compiler/natives`：新增 `EffectAlloc` / `EffectRead` / `EffectMutate`，扩展 `Binding` 的 `TypeParams` / `ParamSpecs` / `ResultSpec` 与零依赖 `TypePattern` 解析器，注册 17 条 `tynel.collections.*` 绑定（总计 67 条），更新 `native-abi-v1.json` 与 `natives_test.go`。
- [x] 2. `compiler/nir`：新增 `TypeKindList = "list"` 与 `Expr.TypeArgs`（仅 `OpNative`），扩展 `codec.go` / `types.go` / `verify.go`（含 `===` / `!==` 引用相等），并在 `verify_test.go` 覆盖正反向校验。
- [x] 3. `compiler/stdlib`：新增 `declarations/collections.d.ts`（唯一符号不变品牌 `List<T>`、`listSet`/`listPush`/`arrayAppend` 的 `NoInfer<T>` 与 17 个函数），在 `stdlib.go` 注册 `@tynel/collections`（1 个 `TypeOnly` 类型导出 + 17 个原生导出），升级 `stdlib_test.go` 校验泛型原生声明。
- [x] 4. `compiler/frontend` 与 `bridge/tsgo/_adapter`：新增 `KindList = "list"`、`facts.go` 识别 `@tynel/collections.List<T>`、泛型统一与替换补全、`validate.go` 与 `merge.go` 支持带泛型返回的 `DeclStdlib`。
- [x] 5. `compiler/capability` 与 `compiler/lower`：补齐 `KindList` 声明 / 形状 / 引用相等检查、多态标准库绑定实参推导（含容器实参与返回类型兜底，拒绝未定 `unknown`/`never`/`void`）与单态化实例化（支持嵌套于用户泛型函数中）。
- [x] 6. `bridge/go/support` 与 `bridge/go/gc`：抽提共享整数/切片区间校验辅助并实现 `tynelCollectionsArrayRange`；在 `tynel_bridge.go` 实现 `list` 结构体布局及 16 个按元素类型特化的静态 Go IR 辅助函数（含 `clear` 清空弹出/清空槽位），重编 `./bridge/go/build`。
- [x] 7. 测试与验收：补齐 `bridge/go/testdata/native-collections.nir.json`、`tests/source/testdata/collections.ts`（含 Node 22 对照）、`GOGC=1` 指针压力测试（`gc-visible-collections.ts`）、负向错误用例与 `cmd/tynel/stdlib_test.go` 多文件与退出 `6` 边界测试。
- [x] 8. 文档与收口：同步 `stage-4.md`、矩阵/语义/参考文档及新建 `docs/validation/s4-04-collections-module.md`，通过格式化、空白、相对链接与全量串行测试。
