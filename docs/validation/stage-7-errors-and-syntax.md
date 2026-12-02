# Stage 7 综合验收报告：错误模型与核心 TypeScript 语法补齐

> 日期：2026-12-02
> 阶段范围：`S7.0`–`S7.7`（全部 8 个工作包）
> 关联文档：[ADR 0007](../decisions/0007-defer-bootstrap-and-language-completeness-roadmap.md)、[Stage 7 实施计划](../plans/stage-7.md)、[错误模型 RFC](../language/semantics/errors.md)、[S7.7 规格说明](../specs/s7-07-toolchain-and-stage7-acceptance/spec.md)

## 1. 阶段交付总览

Stage 7 在 Stage 6B 基线（`b540983`，NIR schema `4`、12 个标准库模块、196 项 Native ABI 绑定、48 个测试包）之上，零破坏地演进至 **NIR schema `5`**，补齐了语言级错误模型（受控栈展开与内置 `Error`）、静态面向对象（`class`、单继承、`super`、`abstract`、`instanceof`）、高频日常语法（数组/对象/调用点展开、`in` 缩窄、`enum`、函数重载、`export default`、`export * from`）以及全套开发者工具链适配，继续保持 **12 个标准库模块 / 196 项 Native ABI 绑定**向后兼容与 **48 个全绿 Go 测试包**：

| 波次 | 工作包 | 核心交付 | 提交 |
| --- | --- | --- | --- |
| 准备 | `S7.0` | ADR 0007、路线图修订、Stage 7 实施计划与错误模型 RFC | `239c1df` |
| Wave A | `S7.1` | NIR schema `5`（`OpThrow`/`OpTry`）、内置 `Error`、`try`/`catch`/`finally`/`throw` 与未捕获异常退出码 `8` | `219faa9` |
| Wave A | `S7.2` | 自定义错误子类型捕获、跨模块/跨闭包/跨循环展开、`.ts` 源码栈回溯与 `GOGC=1` 压测 | `5c4d1f8` |
| Wave B | `S7.3` | `class` 基础：构造函数、参数属性、实例/静态字段与方法、`private`/`protected`/`readonly`、`implements` | `610b33f` |
| Wave B | `S7.4` | `class` 单继承、`abstract`、方法重写、`super(...)`/`super.m()`、静态虚表派发与 `instanceof`（含 `Error` 子类化） | `35dd9dc` |
| Wave C | `S7.5` | 数组/元组/对象展开（`[...xs]`、`{...a, ...b}`）、调用点展开 `fn(...args)` 与静态字符串键 `in` 缩窄 | `b4b1eaf` |
| Wave C | `S7.6` | 确定性数字/字符串 `enum`（含 `switch` 穷尽）、函数/方法重载、`export default` / 默认导入与 `export * from` | `d606ea7` |
| 综合收口 | `S7.7` | 工具链适配（`docgen` `class`/`enum`/`default`、`debuginfo`/`profile` 类与异常闭包符号还原、`testrunner` 未捕获异常 `StatusException`）、文档刷新与全仓综合验收 | 本次提交 |

## 2. S7.7 工具链适配要点

- **`tynel doc`（`compiler/docgen`）**：新增 `KindClass`（`"class"`）与 `KindEnum`（`"enum"`），`ExtractSourceModule` 支持提取公开导出的 `class`（含 `abstract`、`extends`、字段/静态字段/构造器/方法）、`enum`（含数字/字符串常量成员值）与 `export default` 规范签名。
- **`tynel debug` 与 `tynel profile`（`internal/debuginfo`）**：`ClassifySymbol` 剥离 `try`/`catch`/`finally` 内部闭包的 `.funcN` 后缀，将 Stage 7 类合成符号 `$cls$<id>$<Class>$ctor`/`init`/`static$<m>`/`vcall$<m>`/`<m>` 还原为 `<Class>.constructor` / `<Class>.<method>`，并将 `_tynel_err_*` 等内部辅助函数归类为 `KindTynelRuntime`。
- **`tynel test`（`internal/testrunner`）**：新增 `StatusException = "exception"`，识别未捕获语言级异常退出码 `tynelrt.ExitUncaughtError`（`8`），提取 `Uncaught ...` 摘要消息，与断言失败（`7`）、数据错误（`6`）及崩溃清晰区分。
- **`tynel fmt` 与 `tynel lsp`**：端到端验证 `fmt`（幂等格式化）、`doc`、`test`、`debug` 与 `profile` 完整覆盖包含 Stage 7 全套语法的多模块工程。

## 3. 全仓实测门禁结果

| 验证项 | 命令 | 实测结果 |
| --- | --- | --- |
| 全仓测试入口（含 Go Fork 单测） | `./tools/test` | **48/48 个 Go 测试包全绿**（含 `cmd/tynel`、18 个 `compiler/*`、11 个 `internal/*`、14 个 `runtime/*`、`tests/{bootstrap,native,source}`、`tools/independent`）+ **Go Fork 内部单测 9/9 通过**（说明：本机未安装 `node`，`TestNodeReference` 与专项内 Node 实时差分自动跳过，其余所有原生构建与运行断言均逐字节通过） |
| Stage 7 工具链端到端验证 | `tynel fmt` / `doc` / `test` / `build --debug` + `debug inspect` / `build --profile=cpu` + `profile`（多模块 Stage 7 工程） | **全部通过**（`doc` 正确提取 `enum`/`class`/`default`；`test` 区分 `passed` 与 `exception` 退出码 `8`；`debug inspect` 还原 `Rect.constructor`、`Rect.area`、`runCheck`） |
| 4 平台纯 Go 运行时交叉编译 | `GOOS={darwin,linux,windows} GOARCH={arm64,amd64} CGO_ENABLED=0 go build ./runtime/...` | **4/4 目标、全部 14 个运行时包通过**（`darwin/arm64`、`linux/arm64`、`linux/amd64`、`windows/amd64`） |
| Go Fork 后端桥接门禁 | `./bridge/go/check` | **26/26 通过** |
| TypeScript 前端桥接与外部消费者门禁 | `./bridge/tsgo/check` | **全部通过** |
| 独立运行验收 | `./tools/independent-run --out /tmp/tynel-s7-07-independent` | 4 份示例载荷（`add`/`choices`/`collatz`/`quote`）均完成 SHA-256 核对与传输；因当前执行环境位于嵌套 macOS 沙箱内，`sandbox-exec` 报 `Operation not permitted` 按预期退出 `3`（未降级为普通运行；需在未嵌套沙箱的宿主终端复验；`./tools/clean-build` 亦需在有网络与干净已提交工作树的宿主终端按需复验） |
| 格式与空白检查 | `git diff --check` | **0 问题** |

## 4. 架构红线与阶段收口结论

- **架构红线全部守住**：零生成用户业务 `.go` 源码，零内置 JS 引擎，`typescript-go` 严格隔离于 `bridge/tsgo`，零上游 Go `src/runtime` / `cmd/link` / `cmd/asm` 补丁，零 `any`、零 `reflect` / `unsafe.Pointer`，全部异常对象、类实例与闭包环境 100% 对 Go GC 可见（`GOGC=1` 压测全绿），`tynel-stdlib/1`（12 模块 / 196 项绑定）100% 向后兼容。
- **阶段结论**：Stage 7（`S7.0`–`S7.7`）已全部实现并通过综合验收，可正式转入 **Stage 8（并发模型与通用生态标准库：`Promise<T>`、`async`/`await`、结构化并发与 `@tynel/net`/`@tynel/regex`/`@tynel/encoding`）**。
