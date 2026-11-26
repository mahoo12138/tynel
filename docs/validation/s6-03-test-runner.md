# S6.3 验收记录：原生测试运行器（`tynel test` 与 `@tynel/test`）

> 实际验证时间：2026-11-26（Asia/Shanghai）
> 关联规格：[S6.3 实施规格](../specs/s6-03-test-runner/spec.md) · [任务清单](../specs/s6-03-test-runner/tasks.md) · [Stage 6 实施计划](../plans/stage-6.md) · [ADR 0005](../decisions/0005-developer-tooling-and-package-boundary.md)

## 1. 验证环境与代码身份

- 宿主机：`darwin/arm64`（macOS，Apple Silicon）
- 工具链：隔离 Go SDK `go version go1.27.3 darwin/arm64`，`tynel-toolchain/1`（`overlay` 模式），前端 `microsoft/typescript-go` `typescript/v7.0.2`（提交 `2bd066d8…`）
- 基线提交：`3f1e64c`（S6.2 基线，含本次 S6.3 工作区全部改动）

## 2. 关键实现摘要

1. 新增独立分层运行时包 `runtime/testrt`（`testrt.go`、`testrt_test.go`）并接入 `bridge/go/support/support.go`：
   - 定义专用断言失败退出码 `ExitAssertionFailed = 7`，与成功退出 `0`、编译器诊断 `1–5` 及运行时数据错误 `tynelrt.ExitData = 6` 严格区分；
   - 实现 10 个类型安全断言原语（`Fail`、`Assert`、`AssertTrue`、`AssertFalse`、`AssertEqualNumber`、`AssertNotEqualNumber`、`AssertApprox`、`AssertEqualString`、`AssertNotEqualString`、`AssertEqualBool`）及单测辅助 `CatchAssertionFailure`。
2. 在不改动既有 8 个标准库模块与 101 项绑定签名的前提下，保持 `tynel-stdlib/1` 与 `tynel-native-abi/1` 主版本不变，增补第 9 个内置模块 `@tynel/test`（`compiler/stdlib/declarations/test.d.ts`）与 10 项 `EffectProcess` 原生绑定（总计 111 项）：
   - 同步登记至 `compiler/natives`、`compiler/stdlib`、`toolchain/go/overlay/cmd/compile/internal/tynel/natives.go` 与 `tests/source`；
   - 重构筑 Go Fork 桥接工具链并刷新 `native-abi-v1.json`、`stdlib-v1.json` 与 `toolchain.golden.json` 黄金快照，`internal/archtest` 同步收紧为至少 10 个分层 `runtime/...` 包并禁止编译器前端/语义层反向依赖 `internal/testrunner`。
3. 新增 `internal/testrunner` 包（`discover.go`、`harness.go`、`runner.go`、`runner_test.go`）与 `cmd/tynel/test_cmd.go`（及 `test_cmd_test.go`）：
   - 递归发现 `*.test.ts`，通过项目/包感知解析器完成跨包依赖加载、TS 类型检查、能力检查与模块检查，并校验导出的无参 `void` 测试函数 `export function test*(): void`；
   - 单文件一次合并降低并由 `InjectDispatcher` 将原模块入口重命名为 `__tynel_suite_init`，注入经 `nir.Verify` 验证的 `main` 测试分派入口（按 `tynel.process.arg_at(0)` 分派至 `m0$<caseName>()`）；
   - 基于 NIR、依赖图、`lockSha256` 与后端工具链摘要将套件二进制缓存于 `.work/test-cache/<key>/suite`；逐用例在独立子进程与受控 `context.WithTimeout`（`WaitDelay: 100ms`）下隔离运行，支持 `--root`、`--filter`、`--timeout`、`--fail-fast` 与 `--json`。

## 3. 执行命令与实测结果

```zsh
# 重构筑 Go Fork 编译器桥接并同步前端声明库快照
./tools/toolchain/build-fork
./tools/toolchain/prep --frontend-only

# 运行 Fork 内部包单测与全量 39 个 Go 包测试（含 runtime/testrt、internal/testrunner 与 cmd/tynel/test_cmd_test.go）
./tools/test

# 运行 26 项独立 Go 桥接回归与 TypeScript 前端回归
./bridge/go/check
./bridge/tsgo/check

# 构建最新 tynel 二进制
./tools/build
```

实测结果：

| 检查项 | 实际结果 | 备注 |
| --- | --- | --- |
| `./tools/toolchain/build-fork` | PASS（退出 `0`） | 重构筑 `.work/bridge/compile` 与 `toolexec`（111 项原生绑定） |
| Fork 内部包单测（`cmd/compile/internal/tynel`） | PASS（8/8） | 76 直接 + 19 对象 + 16 集合 = 111 项绑定完备性与互斥性通过 |
| 全量 Go 测试（`./tools/test`） | PASS（39/39 个包） | 新增 `runtime/testrt` 与 `internal/testrunner`，含 `cmd/tynel` 端到端测试运行器回归 |
| `./bridge/go/check` | PASS（26/26） | 无回归 |
| `./bridge/tsgo/check` | PASS（全部通过） | 无回归 |
| `./tools/build` | PASS（退出 `0`） | 生成 `bin/tynel` |

### 实机 CLI 端到端烟测

```zsh
# 初始化项目并编写模块与 *.test.ts，依次验证首次原生编译运行、二次缓存复用与 --filter 筛选
rm -rf .work/validation/s6-03-smoke && mkdir -p .work/validation/s6-03-smoke
./bin/tynel init .work/validation/s6-03-smoke/test-app
mkdir -p .work/validation/s6-03-smoke/test-app/tests
printf 'export function hypotSq(a: number, b: number): number {\n  return a * a + b * b;\n}\n' > .work/validation/s6-03-smoke/test-app/src/calc.ts
printf 'import { assertEqualNumber, assertApprox, assertEqualString } from "@tynel/test";\nimport { hypotSq } from "../src/calc.ts";\n\nexport function testHypotSq(): void {\n  assertEqualNumber(hypotSq(3, 4), 25);\n  assertEqualString("tynel", "tynel");\n}\n\nexport function testApprox(): void {\n  assertApprox(0.1 + 0.2, 0.3, 1e-9);\n}\n' > .work/validation/s6-03-smoke/test-app/tests/calc.test.ts
./bin/tynel test .work/validation/s6-03-smoke/test-app
./bin/tynel test .work/validation/s6-03-smoke/test-app
./bin/tynel test --filter testApprox .work/validation/s6-03-smoke/test-app
rm -rf .work/validation/s6-03-smoke
```

实测输出：

```text
已初始化 Tynel 项目 test-app（/Users/mahoo/Projects/tynel/.work/validation/s6-03-smoke/test-app）
  清单  tynel.json
  入口  src/main.ts
  PASS  tests/calc.test.ts::testHypotSq (531ms)
  PASS  tests/calc.test.ts::testApprox (9ms)
ok: 1 个文件，2 个用例（通过 2，失败 0，编译失败 0，缓存复用 0，耗时 2259ms）
  PASS  tests/calc.test.ts::testHypotSq (3ms)
  PASS  tests/calc.test.ts::testApprox (3ms)
ok: 1 个文件，2 个用例（通过 2，失败 0，编译失败 0，缓存复用 1，耗时 1214ms）
  PASS  tests/calc.test.ts::testApprox (851ms)
ok: 1 个文件，1 个用例（通过 1，失败 0，编译失败 0，缓存复用 0，耗时 2238ms）
```

## 4. 覆盖的正向与负向矩阵

- **正向覆盖**：`runtime/testrt` 全部 10 个断言原语（含 `-0 === 0`、`NaN` 拒绝、浮点近似容差与 UTF-16 字符串比较）单测与端到端验证通过；跨包 `tynel.json` 本地 `path` 依赖测试发现与运行通过；二次运行命中 `.work/test-cache/`（`cached: true` / `缓存复用 1`）；`--filter` 子串筛选与 `--json` 结构化报告可精确解析；同一测试套件内用例断言失败（退出 `7`）、数组越界数据错误（退出 `6`）与正常通过用例实现子进程级故障隔离，汇总准确区分 `failed`、`data-error` 与 `passed`。
- **负向覆盖**：带形参或非 `void` 返回类型的 `test*` 函数报 `test.bad-signature`（归类为 `compile-error` 并退出 `1`）；无 `test*` 导出的测试文件报 `test.no-cases`；死循环用例在 `--timeout 150ms` 下被可靠强杀并标记为 `timeout`（退出 `1`）；`--fail-fast` 在首个失败后立即停止后续用例；空目录、`--filter` 零匹配（`test.no-match`）与非法 `--timeout` 参数均按用法错误退出 `2`。

## 5. 后续衔接

- `@tynel/test` 的声明与原生绑定契约已纳入 `compiler/stdlib` 与 `compiler/natives`，后续 **S6.4（`tynel doc --stdlib`）** 将一并生成全部 9 个标准库模块的参考文档；
- 下一工作包为 **S6.4：API 与标准库文档生成器（`tynel doc`）**。
