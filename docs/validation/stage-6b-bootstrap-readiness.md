# Stage 6B 综合验收报告：自举前置——语言完备化与工程级标准库

> 日期：2026-11-30
> 阶段范围：`S6B.0`–`S6B.13`（全部 14 个工作包）
> 关联文档：[ADR 0006](../decisions/0006-bootstrap-readiness-language-and-stdlib.md)、[Stage 6B 实施计划](../plans/stage-6b.md)、[S6B.13 规格说明](../specs/s6b-13-bootstrap-touchstone/spec.md)

## 1. 阶段交付总览

Stage 6B 在 Stage 6 工具链基线（`64d12a9`，NIR schema 3、9 个标准库模块、111 项 Native ABI 绑定、44 个测试包）基础上，零破坏地演进至 **NIR schema 4**、**12 个内置标准库模块（`tynel-stdlib/1`）**、**196 项 Native ABI 绑定（`tynel-native-abi/1`）**与 **48 个全绿 Go 测试包**：

| 波次 | 工作包 | 核心交付 | 提交 |
| --- | --- | --- | --- |
| 准备 | `S6B.0` | ADR 0006 与 Stage 6B 14 包实施计划 | 已合入基线 |
| Wave A | `S6B.1` | NIR schema 4 + `legacy.go` 升级、对象字段与数组下标原位写入 | `42f6d1e` |
| Wave A | `S6B.2` | 变量取负 `-x`、取余 `%`、32 位位运算及复合赋值 | `0c52007` |
| Wave A | `S6B.3` | 模块可读 `Globals` 与函数内/跨模块读取 `const` | `a0950cc` |
| Wave A | `S6B.4` | `TypeTable` ID 化 Facts、递归对象/接口与泛型接口/泛型别名 | `01a56e3` |
| Wave A | `S6B.5` | 字面量类型、多成员判别联合、`typeof`/tag 缩窄与 `switch` | `4e6866c` |
| Wave A | `S6B.6` | 模板插值、默认/剩余参数、对象/元组解构、`export ... from`、`import * as` | `c660b54` |
| Wave A | `S6B.7` | `void` 匿名函数与词法闭包捕获（`OpClosure` + 堆单元装箱） | `0b7dea7` |
| Wave B | `S6B.8` | `@tynel/collections` 完整化（`Map<K, V>`、`Set<T>`、回调稳定排序） | `2085267` |
| Wave B | `S6B.9` | `@tynel/text` 工程化（数字互转、`split`/`replace`、`StringBuilder`、UTF-8 换算） | `897df85` |
| Wave B | `S6B.10` | `@tynel/bytes`、`@tynel/fs` 二进制/`realpath`/`makeTempDir`、`@tynel/crypto` SHA-256 | `28c7a8d` |
| Wave B | `S6B.11` | `@tynel/json` 零反射严格 RFC 8259 UTF-16 解析与确定性序列化 | `03e809f` |
| Wave B | `S6B.12` | `@tynel/io` stdin 读取与 `@tynel/process` `args`/`getEnv`/`envKeys`/`cwd`/`exec` | `eaa6086` |
| Wave C | `S6B.13` | 纯 Tynel 自举试金石（NIR 校验器 + 迷你 TS 前端美化器）、Go 差分与全仓综合验收 | 本次待提交 |

## 2. 纯 Tynel 自举试金石实证（`tests/bootstrap/`）

两组纯 Tynel 编译器核心子系统均使用真实 `./bin/tynel build` 编译为独立原生 Mach-O 可执行文件，并在 `GOGC=1 GOMAXPROCS=1` 激进 GC 下通过差分验收：

1. **纯 Tynel NIR Schema 4 校验与符号分析器**（[`tests/bootstrap/nir_checker/main.ts`](../../tests/bootstrap/nir_checker/main.ts)）：
   - 综合运用 `Map<K, V>`、`Set<T>`、`List<T>`、判别联合、`switch`、递归遍历、词法闭包、模板插值、模块只读 `const`、`@tynel/json`、`@tynel/fs`、`@tynel/io`、`@tynel/crypto`、`@tynel/process`。
   - 对 `./bin/tynel dump nir` 产出的 5 份仓库真实 NIR Schema 4 样本（`add.ts`、`discriminated-ast-32.ts`、`closures-and-void-fn.ts`、`json.ts`、`io-process.ts`），与 Go 版 `nir.DecodeBytes` + `nir.Verify` 在合法性、`schemaVersion`、`entry`、`typeCount`、`globalCount`、`funcCount` 及规范 JSON SHA-256 上 **100% 逐项一致**；对 4 份畸形 NIR 样本（非法版本、缺失入口、重复函数、悬空类型引用）与 Go 版同步拒绝。
2. **纯 Tynel 迷你 TS 词法/递归下降分析与美化打印器**（[`tests/bootstrap/mini_ts/main.ts`](../../tests/bootstrap/mini_ts/main.ts)）：
   - 综合运用递归判别联合 `Expr`/`Stmt` AST、`List<T>`、`Map<K, V>`、`StringBuilder`、词法闭包、`switch`、`@tynel/text`、`@tynel/json`、`@tynel/crypto`。
   - 对含递归函数、`if/else`、`while`、赋值、运算符优先级、一元 `-`/`!` 与字符串字面量的 `.ts` 样本完成解析、规范化美化打印与二次解析往返，实测 `ok: true, idempotent: true, stmtCount: 7, tokenCount: 87`，并正确拒绝未闭合字符串与非法语法。

## 3. 全仓实测门禁结果

| 验证项 | 命令 | 实测结果 |
| --- | --- | --- |
| 纯 Tynel 自举试金石差分 | `go test -v -count=1 ./tests/bootstrap` | **通过**（`TestBootstrapNIRCheckerDifferential` 9/9 + `TestBootstrapMiniTSParserAndPrettyPrinter` 通过） |
| 全仓测试入口 | `./tools/test` | **48/48 个 Go 测试包全绿**（含 `cmd/tynel`、18 个 `compiler/*`、11 个 `internal/*`、14 个 `runtime/*`、`tests/{bootstrap,native,source}`、`tools/independent`）+ **Go Fork 内部单测 9/9 通过** |
| 全量 `runtime/...` 四目标交叉编译 | `GOOS={darwin,linux,windows} GOARCH={arm64,amd64} CGO_ENABLED=0 go build ./runtime/...` | **4/4 目标、全部 14 个运行时包通过**（`darwin/arm64`、`linux/arm64`、`linux/amd64`、`windows/amd64`） |
| 前端桥接门禁 | `./bridge/tsgo/check` | **全部通过** |
| 后端桥接门禁 | `./bridge/go/check` | **26/26 通过** |
| 独立运行验收 | `./tools/independent-run --out /tmp/tynel-s6b-13-independent` | 4 份示例载荷（`add`/`choices`/`collatz`/`quote`）均完成 SHA-256 核对与传输；因当前执行环境位于嵌套 macOS 沙箱内，`sandbox-exec` 报 `Operation not permitted` 按预期退出 `3`（未降级为普通运行；需在未嵌套沙箱的宿主终端复验） |
| 格式与空白检查 | `git diff --check` | **0 问题** |

## 4. 架构红线与自举门禁结论

- **零破坏与零违规**：保持零用户业务 `.go` 源码生成、零 JS 引擎嵌入、`typescript-go` 严格隔离在 `bridge/tsgo`、零上游 Go `src/runtime` / `cmd/link` / `cmd/asm` 补丁、零 `any`、零反射、全部运行时对象对 Go GC 可见。
- **自举就绪结论**：Stage 6B 全部 14 个工作包（`S6B.0`–`S6B.13`）均已实现并通过实证验收，**满足进入 Stage 7（编译器核心自举）的前置门禁条件**。
