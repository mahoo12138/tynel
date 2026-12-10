# Tynel 语言级一致性测试套件（Conformance Suite）

本目录是独立于实现细节的 **Tynel 语言级一致性测试套件（Conformance Suite）**，覆盖 13 个核心语言与运行时域：

```text
tests/conformance/
├── lexical/        词法、数值字面量、UTF-16 字符串与位模式边界
├── expressions/    求值顺序、短路、三元式、展开、解构与运算符
├── control-flow/   分支、循环、标签跳转、switch 穷尽性与提前返回
├── types/          判别联合、缩窄、satisfies、unknown 与永久安全拒绝红线
├── generics/       泛型函数/类单态化、上下文推导与约束
├── classes/        继承、super、#private、访问器、static {} 与 Stage 23 一等类/new.target
├── exceptions/     try/catch/finally/throw、Error 子类与未捕获退出码 8
├── async/          async/await、Promise 组合原语与异步异常传播
├── concurrency/    @tynel/async TaskGroup 与 @tynel/sync Channel/Mutex/Atomic happens-before
├── memory/         引用身份、GOGC=1 指针可见性、越界退出码 6 与 using LIFO 释放
├── modules/        多文件拓扑初始化顺序、import type 与 export * as ns
├── stdlib/         @tynel/math、@tynel/text、@tynel/collections、@tynel/json 契约
└── backends/       GoFork vs C99 双后端同 NIR 等价与 FeatureMatrix 显式构建前拒绝
```

## 每条用例的强制契约（`case.json`）

每条一致性用例位于 `<category>/<case-name>/case.json`，必须显式声明：

| 字段 | 含义 |
| --- | --- |
| `id` / `category` / `entry` | 唯一用例标识、所属域及入口 `.ts` 文件 |
| `specRef` | 指向仓库内真实语言规范/语义文档的路径（由测试套件校验文件存在） |
| `compile` | 预期编译结果：`ok` / `source-error` / `capability-error` / `sema-error` |
| `expectedDiagCode` | 编译失败时的精确诊断码或能力码（如 `cap.any`、`TS2322`） |
| `expectedExitCode` | 预期退出码（`0` 成功、`1` 源码/语义错误、`3` 能力限制、`6` 运行时数据错误、`8` 未捕获异常） |
| `expectedStdout` | 预期逐字节标准输出 |
| `expectedEffects` | 预期副作用发生顺序（逐行按序匹配，用于锁死求值序、初始化序、LIFO 释放与短路跳过） |
| `backends` | 各后端适用状态（`gofork` / `c99`：`supported` 或 `unsupported`），`unsupported` 时必须声明 `backendRejectDiag` |
| `nodeReference` | Node.js 参考策略：`exact`、`spelling`（仅归一 `+Inf`/`-Inf`）或 `diverges`（带 `reason` 说明 Tynel 有意偏离） |
| `checkerModes` | 适用的检查器模式（`default` / `sema`） |

## 差分仲裁原则

1. **完整 2×2 全链路矩阵（双 Checker × 双 Backend）**：每条一致性用例强制声明 `checkerModes: ["default", "sema"]` 与 `backends: { "gofork", "c99" }`。运行器会分别保留 `default` 与 `TYNEL_CHECKER=sema` 产出的两份独立 NIR（均经 `nir.Verify` 校验），并分别在 `gofork` 与 `c99` 上独立构建运行（共 4 条全链路），强制断言全部 2×2 受支持单元的退出码、标准输出与副作用顺序逐字节完全一致。
2. **Node.js 仅作参考，不作规范裁判**：对于 `nodeReference.mode` 为 `diverges` 的用例（例如数组越界退出码 `6`、未捕获异常退出码 `8`、永久拒绝 `any`/`as`/`==`、`@tynel/*` 标准库等），一律以 Tynel 语言规范与本套件预期为准。
3. **显式拒绝契约**：若某后端声明为 `unsupported`，运行器强制断言该后端在构建前以退出码 `3` 和预期诊断码显式拒绝。

## 运行方式

```bash
go test -v -count=1 ./tests/conformance/...
```
