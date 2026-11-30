# S6B.6 验证报告：模板字符串插值、默认/剩余参数、解构与模块转发

> 日期：2026-11-30  
> 任务编号：`S6B.6`  
> 关联规格：[docs/specs/s6b-06-syntax-and-modules/spec.md](../specs/s6b-06-syntax-and-modules/spec.md)  
> 关联计划：[docs/plans/stage-6b.md](../plans/stage-6b.md)

## 1. 交付范围与实现摘要

1. **模板字符串插值（`` `...${expr}...` ``）**
   - 前端提取 `TemplateExpression`（`TemplateHead` / 表达式 / `TemplateMiddle` / `TemplateTail`）；能力层限定插值类型为 `string | number | boolean`，拒绝对象/数组/函数/联合/void（`cap.bad-type` / `cap.void-value`）。
   - 运行时新增 `tynelrt.NumberToString(float64) String` 与支持层 `tynelNumberToString`，严格对齐 ECMA-262 `ToString(number)`（`-0 → "0"`、`+Infinity → "Infinity"`、`-Infinity → "-Infinity"`、`NaN → "NaN"`、有限数最短可回读十进制）。
   - NIR schema 4 新增 `OpToString = "toString"` 表达式与 Go Fork `cmd/compile/internal/tynel` 降低；降低器严格从左到右求值并拼接，布尔值经 `OpSelect` 转 `"true"` / `"false"`。
2. **默认参数与尾部剩余参数**
   - 前端提取参数 `HasDefault`、`Body`（默认值初始化表达式）、`Rest` 及变长 `Arity`，覆盖顶层函数与箭头函数/函数表达式。
   - 能力层校验默认参数类型、剩余参数 `T[]` 形状，拒绝调用点展开 `fn(...xs)`（`cap.unsupported-syntax`）以及泛型函数默认/剩余参数（`cap.unsupported-parameter`）。
   - 降低器将带默认值的参数按 `T | undefined` 编码并在函数入口以 `OpSelect` 惰性求值（省略或显式传 `undefined` 时触发，且可引用前置参数）；尾部剩余参数在调用点从左到右求值并打包为 `OpArray<T>`。
3. **基础对象解构与定长元组解构**
   - 支持局部 `const`/`let` 解构与顶层/匿名函数参数解构（对象同名、重命名、嵌套、可选属性默认值；定长元组普通、空槽跳过 `[, second]`、嵌套）。
   - 能力层明确拒绝解构剩余元素 `...rest`、计算属性名、动态数组 `T[]` 解构与 `var` 解构（`cap.unsupported-syntax`）。
4. **模块再导出与命名空间导入**
   - 支持 `export { a, b as c } from "./sub.ts"`、`export type { T } from "./types.ts"`、本文件 `export { a, b as c }` 与 `import * as mod from "./mod.ts"`（覆盖项目模块与 `@tynel/*` 标准库模块）。
   - `compiler/modules` 与 `compiler/merge` 递归解析跨模块重命名再导出链并检测循环再导出（`module.reexport-cycle`），将命名空间成员访问静态绑定到目标声明或标准库绑定；能力层拒绝 `export * from` 与命名空间作为一等值（`cap.unsupported-syntax`），`import * as console from "./logger.ts"` 正确调用模块成员而不冒充内置 `console`。

## 2. 实测验证结果

| 验证项 | 命令 | 结果 |
| --- | --- | --- |
| Go Fork 重编与内部单测 | `./tools/toolchain/build-fork && ./tools/toolchain/build-fork --test-fork` | 通过（9/9 Fork 单测全绿，`cmd/compile/internal/tynel`，0 条 `src/runtime` 补丁） |
| 前端适配与前端包单测 | `go test -count=1 ./compiler/frontend` 与 `tyneladapter` 单测 | 通过 |
| `runtime/...` 与 `compiler/...` 全量单测 | `go test -count=1 ./runtime/... ./compiler/...` | 通过（29 个包全绿，含新增 `TestNumberToString`） |
| `internal/toolchain` 与黄金快照 | `go test -count=1 ./internal/toolchain` | 通过（已刷新 `toolchain.golden.json` `runtime.sha256`） |
| S6B.6 新增单文件正负端到端用例 | `go test -count=1 ./tests/source` | 通过（含 `template-interpolation`、`default-rest-params`、`destructuring`、`stdlib-namespace-usage`、`default-parameter`、`stdlib-namespace` 及 6 项 `cap-*` 负例，全包通过） |
| S6B.6 跨模块再导出与命名空间 CLI 测试 | `go test -count=1 ./cmd/tynel -run "TestReexport|TestDefaultParameter|TestMissingExport|TestDumpToolchain"` | 通过（含 `TestReexportAndNamespaceImportsCLI`、`TestReexportCycleRejectedCLI`、`TestDefaultParameterWorksAcrossModules`） |
| 原生后端回归 | `go test -count=1 ./tests/native` | 通过 |
| `bridge/tsgo` 门禁 | `./bridge/tsgo/check` | 全部通过（含 `namespace-console` 输出 `101` 验证） |
| `bridge/go` 门禁 | `./bridge/go/check` | 26/26 PASS |
| 格式与空白检查 | `git diff --check` | 通过（无尾随空白与冲突标记） |

## 3. 架构红线核查

- 零用户业务 `.go` 源码生成、零 JS 引擎嵌入。
- `typescript-go` 内部句柄严格隔离在 `bridge/tsgo` 内。
- 上游 Go `src/runtime`、`cmd/link`、`cmd/asm` 零补丁，保持 `tynel-native-abi/1`（111 项绑定）零破坏。
- 本机环境未安装 `node`，`TestNodeReference` 按既有策略自动跳过，所有正例输出均对照 ECMA-262 规则与多组实测用例锁定。
