# S6B.13 规格说明：纯 Tynel 自举试金石与 Stage 6B 综合验收

> 状态：已定稿（2026-11-30）
> 关联决策：[ADR 0006](../../decisions/0006-bootstrap-readiness-language-and-stdlib.md)、[Stage 6B 实施计划](../../plans/stage-6b.md)

## 1. 目标与边界

用纯 Tynel 编写并原生编译运行两组真实的编译器核心子系统试金石程序，与 Go 参考实现及仓库真实夹具逐条差分，同时执行 Stage 6B 全仓门禁验证与文档收口，作为进入 Stage 7 编译器自举的实证门禁。

## 2. 纯 Tynel 自举试金石套件（`tests/bootstrap/`）

### 2.1 试金石一：纯 Tynel NIR Schema 4 校验与符号分析器（`tests/bootstrap/nir_checker/main.ts`）

综合运用 Stage 6B 全部核心能力：`Map<K, V>`、`Set<T>`、`List<T>`、判别联合、`switch`、递归遍历、词法闭包、模板插值、模块只读 `const`、`StringBuilder`、`@tynel/json`、`@tynel/fs`、`@tynel/crypto`、`@tynel/process`、`@tynel/io`。

- 输入：通过命令行参数指定 NIR JSON 文件路径（或从 stdin 读取）。
- 校验规则：
  1. 严格 RFC 8259 JSON 解析（`parseJson`）；
  2. `schemaVersion` 必须为 `1`–`4` 整数；
  3. `types` 表 ID 唯一且 `>= 10`，`kind` 属于合法集合，复合类型引用指向内置类型或表内已有类型；
  4. `globals` 名称唯一且类型引用有效；
  5. `functions` 非空、函数名唯一、`entry` 必须命中已声明函数、形参名唯一、递归遍历语句/表达式统计 `stmtCount` 并校验函数调用/全局变量引用存在。
- 输出：经 `stringifyJson` 确定性序列化的 JSON 摘要（含 `ok`、`schemaVersion`、`entry`、`typeCount`、`globalCount`、`funcCount`、`stmtCount`、`canonicalSha256`、`errors`）。

### 2.2 试金石二：纯 Tynel 迷你 TS 词法/递归下降分析与美化打印器（`tests/bootstrap/mini_ts/main.ts`）

综合运用递归判别联合 AST（`Expr` / `Stmt`）、`List<T>`、`Map<K, V>`、`StringBuilder`、词法闭包、`switch`、`@tynel/text`、`@tynel/json`、`@tynel/crypto`、`@tynel/fs`、`@tynel/process`。

- 输入：通过命令行参数指定 `.ts` 文件（或 stdin）。
- 功能：词法扫描 → 递归下降解析（支持 `function`、`const`/`let`、`if`/`else`、`while`、`return`、运算符优先级、一元 `-`/`!`/`~`、函数调用、数字/布尔/字符串字面量）→ `StringBuilder` 规范化美化打印 → 二次解析验证幂等性（`astJson1 === astJson2`）→ 输出确定性 JSON 摘要（含 `ok`、`idempotent`、`tokenCount`、`stmtCount`、`astSha256`、`prettySha256`、`error`）。

## 3. Go vs Tynel 差分与全仓综合门禁

1. **差分测试（`tests/bootstrap/bootstrap_test.go`）**：
   - 使用 `./bin/tynel build` 将两组纯 Tynel 试金石编译为原生可执行文件；
   - 使用 `./bin/tynel dump nir` 对仓库真实夹具（`add.ts`、`discriminated-ast-32.ts`、`closures-and-void-fn.ts`、`json.ts`、`io-process.ts`）生成真实 NIR Schema 4 JSON，同时喂给 Go 版 `nir.DecodeBytes` + `nir.Verify` 与原生编译的纯 Tynel NIR 校验器，断言有效性、入口名、类型数、全局槽位数、函数数与规范 SHA-256 逐项一致；
   - 构造畸形 NIR 样本（非法 `schemaVersion`、缺失 `entry`、重复函数名、悬空类型引用），断言 Go 版与纯 Tynel 版同步拒绝；
   - 对纯 Tynel 迷你 TS 分析器运行正向（含幂等往返校验）与负向（语法错误）用例，并在 `GOGC=1 GOMAXPROCS=1` 激进 GC 下压测通过。
2. **全仓门禁**：
   - `go test -count=1 ./compiler/... ./internal/... ./runtime/... ./cmd/... ./tests/...` 全绿（47 个包）；
   - `./tools/toolchain/build-fork --test-fork`（9/9）全绿；
   - 全部 14 个 `runtime/...` 包四目标 `CGO_ENABLED=0` 交叉编译全绿；
   - `./bridge/tsgo/check` 与 `./bridge/go/check` 全绿；
   - `./tools/clean-build` 与 `./tools/independent-run` 验证；
   - 刷新兼容矩阵、操作支持表、语义索引、路线图与 `docs/validation/stage-6b-bootstrap-readiness.md`。
