# S6.2 验收记录：代码格式化器（`tynel fmt`）

> 实际验证时间：2026-11-26（Asia/Shanghai）
> 关联规格：[S6.2 实施规格](../specs/s6-02-formatter/spec.md) · [任务清单](../specs/s6-02-formatter/tasks.md) · [Stage 6 实施计划](../plans/stage-6.md) · [ADR 0005](../decisions/0005-developer-tooling-and-package-boundary.md)

## 1. 验证环境与代码身份

- 宿主机：`darwin/arm64`（macOS，Apple Silicon）
- 工具链：隔离 Go SDK `go version go1.27.3 darwin/arm64`，`tynel-toolchain/1`（`overlay` 模式），前端 `microsoft/typescript-go` `typescript/v7.0.2`（提交 `2bd066d8…`）
- 基线提交：`30a1438`（S6.1 基线，含本次 S6.2 工作区全部改动）

## 2. 关键实现摘要

1. 在隔离适配层 `bridge/tsgo/_adapter/format.go` 实现 `tyneladapter.Format`（及 `format_test.go`）：
   - 先用 `parser.ParseSourceFile` 拦截语法错误并返回带精确 UTF-8 字节跨度的 `[]Diagnostic`；
   - 无语法错误时应用 Tynel 2 空格规范 `lsutil.FormatCodeSettings` 执行 `format.FormatDocument`（增量空白编辑，100% 保留单行/块注释、JSDoc、中文 UTF-8、emoji、字符串与模板字面量），并在返回前执行二次语法自检，守住零破坏底线；
   - 通过 `bridge/tsgo/consumer -format` 与 `internal/host.FormatBatch` 以单次进程调用完成多文件批量格式化，`internal/archtest` 继续确认根模块零 `typescript-go` 导入。
2. 新增 `compiler/format` 包（`format.go`、`diff.go`、`discover.go`、`format_test.go`）：
   - 统一执行 `source.DefaultLimits()`（1 MiB / 10 万行）与 UTF-8 编码校验、BOM 剥离、CRLF/CR 到 LF 归一化以及文件末尾单 `\n` 规范化；
   - 实现无外部依赖的纯 Go LCS 行级统一差异生成器 `UnifiedDiff`、自动跳过 `.d.ts`/`.git`/`.work`/`out`/`bin`/`node_modules` 的目标发现器 `DiscoverTargets`，以及保留文件权限的同目录原子替换 `WriteAtomic`。
3. 新增 `cmd/tynel/fmt.go` 并接入 `main.go`（可注入 `stdin`）与 `help.go`：
   - 支持默认批量事务性写回、`--check`、`--diff`、`--check --diff`、`--stdin`、`--json` 以及 `tynel.json` 项目目录无参自动发现；同批文件只要任一存在语法错误即整批不写盘。

## 3. 执行命令与实测结果

```zsh
# 同步新增的 format.go / format_test.go 至 .work/frontend/typescript-go
./tools/toolchain/prep --frontend-only

# 运行 Fork 内部包单测与全量 37 个 Go 包测试（含 compiler/format 与 cmd/tynel/fmt_test.go）
./tools/test

# 运行 26 项独立 Go 桥接回归与 TypeScript 前端回归（含 tyneladapter 单测）
./bridge/go/check
./bridge/tsgo/check

# 构建最新 tynel 二进制
./tools/build
```

实测结果：

| 检查项 | 实际结果 | 备注 |
| --- | --- | --- |
| `./tools/toolchain/prep --frontend-only` | PASS（退出 `0`） | 同步 `tyneladapter` 格式化源码与单测 |
| Fork 内部包单测（`cmd/compile/internal/tynel`） | PASS（8/8） | 无回归 |
| 全量 Go 测试（`./tools/test`） | PASS（37/37 个包） | 含 `compiler/format`、`internal/archtest` 与 12 份语法语料幂等/NIR 等价测试 |
| `./bridge/go/check` | PASS（26/26） | 无回归 |
| `./bridge/tsgo/check` | PASS（全部通过） | 含 `tyneladapter` 新增格式化单测 |
| `./tools/build` | PASS（退出 `0`） | 生成 `bin/tynel` |

### 实机 CLI 端到端烟测

```zsh
# 初始化项目并写入未规范源码，依次验证 --check --diff、写回格式化、二次 --check 幂等与运行
SMOKE=.work/validation/s6-02-smoke
rm -rf "$SMOKE" && mkdir -p "$SMOKE"
./bin/tynel init "$SMOKE/fmt-app"
printf '// 中文注释 😀\nimport {writeStdoutLine} from "@tynel/io";\nfunction add(a :number,b:number):number{return a+b;}\nwriteStdoutLine("ok");\n' > "$SMOKE/fmt-app/src/main.ts"
./bin/tynel fmt --check --diff "$SMOKE/fmt-app" || true
./bin/tynel fmt "$SMOKE/fmt-app"
./bin/tynel fmt --check "$SMOKE/fmt-app"
./bin/tynel run --root "$SMOKE/fmt-app"
rm -rf "$SMOKE"
```

实测输出：

```text
已初始化 Tynel 项目 fmt-app（/Users/mahoo/Projects/tynel/.work/validation/s6-02-smoke/fmt-app）
  清单  tynel.json
  入口  src/main.ts
--- a/.work/validation/s6-02-smoke/fmt-app/src/main.ts
+++ b/.work/validation/s6-02-smoke/fmt-app/src/main.ts
@@ -1,4 +1,4 @@
 // 中文注释 😀
-import {writeStdoutLine} from "@tynel/io";
-function add(a :number,b:number):number{return a+b;}
+import { writeStdoutLine } from "@tynel/io";
+function add(a: number, b: number): number { return a + b; }
 writeStdoutLine("ok");
.work/validation/s6-02-smoke/fmt-app/src/main.ts
ok
```

## 4. 覆盖的正向与负向矩阵

- **正向覆盖**：12 份覆盖全语法特性语料（`add`、`choices`、`string`、`object`、`array`、`nullable`、`nullish`、`optional-chain`、`function-block`、`generic`、`labeled-loop`、`compound-assign`）经人为扰动后批量格式化，满足 `fmt(fmt(x)) == fmt(x)` 严格幂等、全部通过 `tynel check` 且剥离行列后的 NIR 100% 语义等价；覆盖 CRLF/BOM 清理、中文/emoji/注释保真、`--check`、`--diff`、`--stdin`、`--json` 与 `tynel.json` 自动发现。
- **负向覆盖**：语法错误源码退出 `1` 并输出精确行列诊断；同批 `[valid.ts, broken.ts]` 中任一文件语法错误时整批零写盘（`valid.ts` 与 `broken.ts` 字节均未改动）；非法 UTF-8、`.d.ts` 目标、缺失文件与非法选项组合（`--stdin` 混用路径或裸 `--json`）均按约定退出码拒绝。

## 5. 后续衔接

- `compiler/format` 与 `tyneladapter.Format` 已可直接供后续 **S6.5（`tynel lsp` `textDocument/formatting`）** 复用；
- 下一工作包为 **S6.3：原生测试运行器（`tynel test` 与 `@tynel/test`）**。
