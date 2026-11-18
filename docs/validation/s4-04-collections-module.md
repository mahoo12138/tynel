# S4.4 验收：`@tynel/collections` 基础切片

> 验证日期：2026-11-18（本地实际运行时间，不是 Git 提交时间）
> 目标：darwin/arm64
> 关联：[Stage 4 计划](../plans/stage-4.md)、[S4.4 实施规格](../specs/s4-04-collections-module/spec.md)、[S4.4 任务清单](../specs/s4-04-collections-module/tasks.md)、[兼容性矩阵](../language/compatibility.md)、[Runtime ABI v1](../reference/runtime-abi.md)

## 1. 范围

本轮实现并验证 Tynel 首个多态标准库模块 `@tynel/collections`：

- `compiler/natives`：新增 `EffectAlloc` / `EffectRead` / `EffectMutate` 副作用标签，扩展 `Binding` 的 `TypeParams` / `ParamSpecs` / `ResultSpec` 与零依赖 `TypePattern` 解析器，保留既有 `50` 项绑定不变并追加 `17` 项 `tynel.collections.*` 绑定（总计 `67` 项），同步 `compiler/natives/testdata/native-abi-v1.json` 与 `natives_test.go`；
- `compiler/nir`：新增 `TypeKindList = "list"` 与 `Expr.TypeArgs`（仅 `OpNative` 允许），在 `types.go` / `codec.go` / `verify.go` 支持 `list` 元素的 `TypePattern` 校验与 `===` / `!==` 引用身份比较；
- `compiler/stdlib`：新增 `declarations/collections.d.ts`（采用模块内未导出 `unique symbol` 的不变品牌接口 `List<T>`，并在 `listSet` / `listPush` / `arrayAppend` 元素参数采用 `NoInfer<T>`），注册 `18` 项导出（`1` 个 `TypeOnly` 类型 + `17` 个原生函数），并在 `stdlib_test.go` 双向核对泛型声明（含 `NoInfer<...>` 解包）；
- `bridge/tsgo/_adapter` 与 `compiler/frontend` / `compiler/merge` / `compiler/capability` / `compiler/lower`：识别 `@tynel/collections.List<T>` 归一化为 `KindList = "list"`，补充两趟参数化推导 `InferNativeTypeParams`、`valueAs` 参数装箱（保留可选属性补齐与可空联合包装）与用户泛型函数内的二次单态化；未指定实参且无上下文类型的 `listNew()` / `listFromArray([])` 按 `cap.bad-type` 拒绝；
- `bridge/go/support` 与 `bridge/go/gc`：新增集合长度、索引、切片区间共享边界辅助与 `tynelCollectionsArrayRange`；`tynel_bridge.go` 按 `*struct { items []T }` 布局和 `(nativeID, elemTypeID)` 惰性生成 `16` 类静态类型 Go IR 集合辅助函数（无 `any` 装箱，`listPop` / `listClear` 以 `clear` 清理槽位指针，越界/非法长度/空弹出退出 `6`）。

## 2. Native ABI 与 NIR 形状

```zsh
# 查看 Native ABI 快照中的绑定总计数（期望 67 项）。
go run ./cmd/tynel dump natives | grep -c '"id": "tynel\.'

# 导出 collections.ts 经过验证的 NIR 类型表与多态 OpNative 节点。
go run ./cmd/tynel dump nir tests/source/testdata/collections.ts
```

`collections.ts` 中 `listNew<number>()` 降成的 NIR 类型条目与 `OpNative` 节选：

```json
{
  "id": 9,
  "kind": "list",
  "element": 1
}
```

```json
{
  "op": "native",
  "function": "tynel.collections.list_new",
  "typeArgs": [
    1
  ],
  "type": 9
}
```

## 3. 原生执行、Bridge 夹具、GC 压力与 Node 22 对照

```zsh
# 验证独立手工 NIR 原生夹具（第 21 项覆盖 native-collections.nir.json）。
./bridge/go/build && ./bridge/go/check

# 验证 collections 正向回归、Node v22.14.0 ESM loader 逐字节对照与 GOGC=1 指针压力测试。
go test -p 1 -count=1 -v ./tests/source -run 'TestPrograms/collections$|TestNodeReference/collections$|TestGCVisibleCollections$'
```

实际验证结果：

- `./bridge/go/check` 第 `21` 项 `PASS native collections 多态 List<T> 与数组辅助语义` 通过（覆盖 `List<number>` / `List<string>`、扩容、弹出清空、数组快照/拼接/ECMA-262 切片与 `===` / `!==`）；
- `TestPrograms/collections` 编译执行输出与 `TestNodeReference/collections`（`Node v22.14.0` + `@tynel/collections` ESM hook）逐字节一致，覆盖全部 `17` 个函数、`string` / 可选属性对象 / 可空联合 / 元组 / 函数值 / 嵌套 `List<List<number>>` 元素、独立副本隔离、用户泛型包装与从左到右求值顺序；
- `TestGCVisibleCollections`（`GOGC=1`、`GOMAXPROCS=1`）经 `600` 轮 `listPush` 扩容、`listPop` / `listClear` 清理与 `arrayConcat` / `arraySlice` 分配后稳定输出 `190180`。

## 4. 负向诊断、多文件与运行时数据错误用例

```zsh
# 检查 @tynel/collections 的 7 项编译期负向源码与能力用例。
go test -p 1 -count=1 -v ./tests/source -run 'TestErrors/collections-'

# 验证跨模块 import type { List }、缺失 type 拒绝与 16 项运行时数据错误退出 6 边界。
go test -p 1 -count=1 -v ./cmd/tynel -run 'TestStdlibCollectionsMultiFileCLI|TestCollectionsDataErrorsExit6'
```

实际结果：

| 用例 | 退出状态 | 阶段 / 来源 | 诊断或行为 |
| --- | --- | --- | --- |
| `errors/collections-untyped-list.ts` | 3 | `capability` | `cap.bad-type`：无上下文 `listNew()` 推断出不可落盘元素类型 |
| `errors/collections-empty-array.ts` | 3 | `capability` | `cap.bad-type`：无上下文 `listFromArray([])` 推断出 `never` 元素 |
| `errors/collections-bad-arg.ts` | 1 | `frontend` | `TS2345`：`List<number>` 收到 `string` 实参直接指出类型不匹配 |
| `errors/collections-forge-list.ts` | 1 | `frontend` | `TS2741`：用 `{}` 伪造 `List<number>` 因缺少唯一符号品牌拒绝 |
| `errors/collections-print-list.ts` | 3 | `capability` | `cap.bad-console-call`：`console.log(list)` 拒绝打印 `List<number>` |
| `errors/collections-method.ts` | 1 | `frontend` | `TS2339`：拒绝 `list.push(...)` 方法语法 |
| `errors/collections-function-value.ts` | 3 | `capability` | `cap.unsupported-syntax`：原生函数 `listPush` 禁止直接作一等函数值 |
| 多文件跨 `@tynel/collections` / `text` / `io` | 0 | `cli` / `runtime` | 导出 `second\n1\nfirst\n3\nthird\n`；`import { List }` 漏写 `type` 报 `module.type-import` 退出 `1` |
| `listGet`/`listSet`/`listPop`/`listWithCapacity`/`arrayFilled`/`arrayRange` 非法参数 | 6 | `runtime` | 越界、负值、小数、`NaN`、超上限（`> 1 << 26`）与空 `listPop` 均写 `"tynel: 数据错误：..."` 到 stderr 并退出 `6` |

## 5. 全量验收命令与结果

```zsh
# 检查代码格式、空白字符与文档站内相对链接。
gofmt -l compiler internal cmd bridge/go/support bridge/go/gc bridge/tsgo/_adapter bridge/tsgo/consumer tests
git diff --check

# 严格串行重编并验证 bridge、前端适配消费者与全量 23 个 Go 包。
./bridge/go/build && ./bridge/go/check && ./tools/toolchain/prep --frontend-only && ./bridge/tsgo/check && go test -p 1 -count=1 ./compiler/... ./cmd/... ./internal/... ./tests/...
```

实际结果：

- `gofmt -l` 与 `git diff --check` 无输出，文档相对链接检查通过；
- `./bridge/go/check` 全部 `21` 项检查通过；
- `./tools/toolchain/prep --frontend-only && ./bridge/tsgo/check` 全部通过；
- 全量 `23` 个 Go 测试包（`compiler/*`、`cmd/tynel`、`internal/*`、`tests/*`）全部通过。
