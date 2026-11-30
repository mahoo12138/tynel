# S6B.8 验证报告：`@tynel/collections` 完整化

- 日期：2026-11-30
- 对应规格：[docs/specs/s6b-08-collections-complete/spec.md](../specs/s6b-08-collections-complete/spec.md)
- 对应计划：[docs/plans/stage-6b.md](../plans/stage-6b.md)

## 1. 实现范围摘要

1. **标准库与 Native ABI 契约扩展（`tynel-stdlib/1`、`tynel-native-abi/1`）**
   - `@tynel/collections` 新增不透明名义品牌类型 `Map<K, V>`（键约束单一具体标量 `string | number | boolean`）与 `Set<T>`，导出总数由 18 增至 41。
   - 新增 21 项多态集合原生绑定（总数由 111 增至 132）：
     - `Map<K, V>`（9）：`mapNew`、`mapSet`、`mapGet`（返回 `V | undefined`）、`mapHas`、`mapDelete`、`mapSize`、`mapClear`、`mapKeys`、`mapValues`。
     - `Set<T>`（7）：`setNew`、`setAdd`、`setHas`、`setDelete`、`setSize`、`setClear`、`setValues`。
     - 列表与数组工具（5）：`listReverse`、`listSlice`、`listExtend`、`listSort`、`arraySort`。
   - 同步刷新 `compiler/natives/testdata/native-abi-v1.json`、`compiler/stdlib/testdata/stdlib-v1.json` 与 `internal/toolchain/testdata/toolchain.golden.json`。
2. **前端、NIR、能力检查与降低**
   - `bridge/tsgo/_adapter/facts.go` 扩展 `stdlibCollectionType` 识别 `List<T>`、`Map<K, V>`、`Set<T>` 并同步前端适配包副本。
   - `compiler/natives/pattern.go` 与 `compiler/frontend/generics.go` 新增 `map<K,V>`、`set<T>`、`optional<T>`（对含 `undefined` 的联合值去重展开）、`fn(...)=>R` 模式解析与推断。
   - `compiler/capability/capability.go` 强制校验 `Map` 键与 `Set` 元素为单一具体标量（拒绝 `string | number` 等多成员联合键与对象/数组键），支持 `===`/`!==` 引用身份比较，拒绝 `console.log(m/s)`。
3. **运行时与 Go Fork 静态 IR 后端（零 `any`、零反射、零 `unsafe`）**
   - `runtime/collections/collections.go` 实现 ECMA-262 `SameValueZero` 键规范化（`KeyNumber`、`NormNumberKey`、`KeyString` 无损 UTF-16 编码）与零反射 `StableSort`。
   - `toolchain/go/overlay/cmd/compile/internal/tynel/{types.go,collections.go,goir_adapter.go,lower.go}` 为 `Map<K, V>` 与 `Set<T>` 生成全静态 GC 可见具名结构体（`index map[goKey]int` + `keys`/`vals`/`alive`/`size` 维护插入顺序，删除与清空均执行 `clear(...)` 释放槽位引用），并为 `listSort` / `arraySort` 生成基于原生 Go 闭包的稳定回调排序。

## 2. 验证命令与结果

| 检查项 | 命令 | 结果 |
| --- | --- | --- |
| 编译器全量单测 | `go test -count=1 ./compiler/...` | PASS（19/19 包） |
| 运行时单测 | `go test -count=1 ./runtime/...` | PASS（11/11 包，含 `SameValueZero`、UTF-16 孤立代理项与 `StableSort` 单测） |
| 四目标交叉编译 | `GOOS=... GOARCH=... CGO_ENABLED=0 go build ./runtime/collections`（`darwin/arm64`, `linux/arm64`, `linux/amd64`, `windows/amd64`） | PASS（4/4 目标） |
| Go Fork 重编与单测 | `./tools/toolchain/build-fork && ./tools/toolchain/build-fork --test-fork` | PASS（9/9，含 132 绑定完整分派校验） |
| 前端适配与桥接门禁 | `./tools/toolchain/prep --frontend-only && ./bridge/tsgo/check && ./bridge/go/check` | PASS |
| 全量仓库测试 | `go test -count=1 ./compiler/... ./internal/... ./runtime/... ./cmd/... ./tests/...` | PASS（43 个有测试包全绿，含 `TestPrograms/collections-complete`、6 项负向用例与 `TestGCVisibleCollectionsComplete`） |
| 激进 GC 压力测试 | `TestGCVisibleCollectionsComplete`（`GOGC=1 GOMAXPROCS=1`） | PASS（输出 `13676`，与独立 Python 验算一致） |
| 补丁与格式检查 | `git diff --check` | PASS（零告警） |

> 注：本机测试环境未安装 `node` 可执行文件，`TestNodeReference` 按设计自动跳过；`collections-complete.ts` 与 `gc-visible-collections-complete.ts` 已在 `tests/source/source_test.go`、`tests/source/reference.json` 中补齐完整 Node 22 `@tynel/collections` 打桩配置，待有 Node 22 环境时自动参与逐字节对照。
