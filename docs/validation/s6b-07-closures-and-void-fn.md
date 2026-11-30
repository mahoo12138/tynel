# S6B.7 验证报告：`void` 匿名函数与词法闭包捕获

> 任务：`S6B.7`（`void` 匿名函数与词法闭包捕获）
> 日期：2026-11-30
> 规格：[docs/specs/s6b-07-closures-and-void-fn/spec.md](../specs/s6b-07-closures-and-void-fn/spec.md)

## 1. 实现摘要

1. **NIR Schema 4 闭包原语（`compiler/nir/`）**：
   - 新增 `OpClosure = "closure"` 语句（`Name`、`Function`、`Type`、`Items`、`Pos`），允许出现在 `prelude` 块内，编解码与静态校验覆盖目标函数存在性、函数类型合法性、前置捕获参数与用户参数签名对齐及类型匹配。
   - 在 `compiler/nir/verify_test.go` 新增 `TestVerifyClosure` 正反向单测与编解码往返验证。
2. **Go Fork 原生闭包降低（`toolchain/go/overlay/cmd/compile/internal/tynel/`）**：
   - 借助 Go 1.27.3 `ir.NewClosureFunc`、`ir.NewClosureVar` 与 `ir.NewDecl(pos, ir.ODCL, ...)` 将 `OpClosure` 直接降低为原生 Go `func(...) ...` 值，与顶层函数、无捕获箭头共享完全一致的调用约定与 Go GC 指针可见性（零 `src/runtime` 补丁、零反射、零 `unsafe`、零业务 `.go` 源码生成）。
   - 为每个捕获项在 `closureStmt` 块内发出 `ODCL` 声明与单次赋值，确保在循环体内构造闭包时 Go 逃逸分析按当前循环深度判定为按值独立捕获，避免多轮迭代共享单一槽位。
3. **能力检查与降低器（`compiler/capability/`、`compiler/lower/`）**：
   - 放开 `void` 块体/表达式体箭头函数、`void` 匿名函数表达式以及词法闭包捕获，同时保留 `void` 函数值可选调用（`cap.unsupported-syntax`）、`void` 调用出现在值位置（`cap.void-value`）、函数值 `===`/`!==`（`cap.bad-type`）、`console.log(fn)`（`cap.bad-console-call`）与模块级 `let`（`cap.module-let`）等既有负边界。
   - 新增 `compiler/lower/closures.go` 实现 `collectBoxedDecls`、`analyzeCaptures`、`emitBoxedDecl`、`cloneBoxedForVar`、`mutableBoxedTarget`：被闭包捕获的可变 `let` 自动装箱为单字段对象堆单元 `$cell_<id> = { v: T }`；经典 `for (let i = ...)` 在每轮更新与 `continue` 前克隆新堆单元实现每轮独立环境；`for...of` 每轮自然绑定独立词法变量或堆单元；支持多层嵌套闭包穿透与泛型函数单态化内的闭包装箱。

## 2. 端到端与 GC 压测覆盖

- 新增综合端到端夹具 `tests/source/testdata/closures-and-void-fn.ts`（并接入 `cases.json` 与 `reference.json` 的 Node 22 对照）：覆盖 `void` 块体/表达式体箭头函数与函数表达式、高阶 `void` 回调、外层 `const`/形参/共享可变 `let` 捕获、多层嵌套闭包、经典 `for (let i = ...)`（含 `continue` 与循环体内修改）、`for...of`（`const`/`let`）、解构/默认/剩余参数与泛型函数闭包。
- 原 3 条能力拒绝用例（`function-capture`、`function-block-arrow`、`function-expression-capture`）在 `cases.json` 中转为可执行正向用例并加入 `reference.json` 的 Node 22 逐字节对照。
- 新增 `tests/source/testdata/gc-visible-closures.ts` 与 `TestGCVisibleClosures`（`GOGC=1 GOMAXPROCS=1` 激进 GC 下构造并多轮调用 400 个捕获对象、字符串与可变堆单元的闭包，验证输出 `269122`）。

## 3. 实测验证记录

| 检查项 | 命令 | 结果 |
| --- | --- | --- |
| Go Fork 构建与单测 | `./tools/toolchain/build-fork && ./tools/toolchain/build-fork --test-fork` | PASS（9/9） |
| 编译器、内部包、运行时、CLI 与端到端全量测试 | `go test -count=1 ./compiler/... ./internal/... ./runtime/... ./cmd/... ./tests/...` | PASS（全部 43 个包通过，含 `tests/source` 全部程序、负例、Node 22 对照与 `TestGCVisibleClosures`） |
| 前端桥接门禁 | `./bridge/tsgo/check` | PASS |
| 后端 Go 桥接门禁 | `./bridge/go/check` | PASS |
| 空白与格式检查 | `git diff --check` | PASS（无输出） |
