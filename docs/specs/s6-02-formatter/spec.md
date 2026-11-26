# S6.2 实施规格：代码格式化器（`tynel fmt`）

> 状态：已实现并验证（2026-11-26）
> 关联：[Stage 6 计划](../../plans/stage-6.md)、[ADR 0005](../../decisions/0005-developer-tooling-and-package-boundary.md)、[任务清单](./tasks.md)、[S6.2 验收记录](../../validation/s6-02-formatter.md)、[CLI 参考](../../reference/cli.md)

## 1. 背景与目标

在完成 S6.1（`tynel.json` / `tynel.lock` 与 `tynel init` / `tynel pkg`）后，用户项目仍缺少统一、确定性的 TypeScript 源码格式化工具。手工排版不仅增加协作摩擦，也让后续 S6.5（`tynel lsp` 的 `textDocument/formatting`）缺少可复用的格式化内核。

代码库审计确认：锁定的前端源码树 `microsoft/typescript-go`（`typescript/v7.0.2`）已内置完整的语法解析器（`internal/parser`）与基于 AST 增量编辑区间的格式化器（`internal/format` + `internal/ls/lsutil`）。利用该能力封装在隔离适配层 `bridge/tsgo/_adapter` 内，并由 `compiler/format` 统一承担快照预算校验、行尾与文件尾规范化、统一差异（Unified Diff）生成、目录发现与事务性原子写盘，能够同时满足以下四项工程要求：

1. **完整保真与严格幂等**：仅通过 AST 感知的空白编辑（`TextChange`）重排缩进与间距，100% 保留单行注释、块注释、JSDoc、中文 UTF-8 字符、emoji、数字字面量、字符串字面量与模板字符串内容，满足 `fmt(fmt(x)) == fmt(x)`；
2. **语法错误零破坏与语义等价**：任何包含语法诊断的文件在内存阶段即被拦截并定位行列（退出 `1`），批量模式下任一目标文件存在语法错误则整批拒绝写盘；格式化前后 `tynel check` 与生成的 NIR 语义严格等价；
3. **守住前端隔离红线**：`typescript-go` 内部包调用严格留在 `bridge/tsgo/_adapter`，通过纯数据批量接口经 `bridge/tsgo/consumer -format` 与 `internal/host` 暴露，根模块继续保持零 `typescript-go` 依赖（由 `internal/archtest` 守卫）；
4. **直接服务 CI 与后续 LSP**：支持文件/目录递归、`--check`、`--diff`、`--stdin` 与 `--json` 模式，单次子进程调用即可批量格式化多文件。

## 2. 规范格式约定（Tynel Canonical Style）

固定采用与仓库 `examples/*.ts` 及 `tynel init` 模板一致的规范格式，不提供碎片化风格开关：

- **缩进**：2 个半角空格（`IndentSize = 2`，`TabSize = 2`，`ConvertTabsToSpaces = true`，`IndentStyle = Smart`）；
- **换行与尾空白**：统一使用 LF（`\n`）行尾；自动剥离 UTF-8 BOM；剥离非多行模板字面量内的行尾多余空白；非空文件固定以单个 `\n` 结尾，纯空白或空文件归一化为空内容 `""`；
- **空格规则**：
  - 逗号分隔符后、经典 `for` 语句分号后、控制流关键字（`if` / `for` / `while`）后、二元运算符两侧保留单个空格；
  - 类型注解冒号前不留空格、冒号后留单个空格（如 `x: number`）；
  - 非空花括号内侧保留单个空格（如 `import { add } from "@tynel/math"`、`{ x: 1 }`），空花括号紧凑写为 `{}`；
  - 匿名 `function` 关键字后保留单个空格（如 `function (x: number): number { ... }`），具名函数名与参数左括号之间不留空格（如 `function add(a: number)`）；
  - 函数体与控制流块的左花括号保持同行（K&R / One True Brace Style）。

## 3. 分层架构与接口设计

### 3.1 `bridge/tsgo/_adapter/format.go` 与 `consumer -format`

- 在 `tyneladapter` 包新增纯数据接口：
  - `Format(fileName string, source []byte) ([]byte, []Diagnostic, error)`；
  - 使用 `parser.ParseSourceFile` 解析源码；若 `sf.Diagnostics()` 非空，立即转换并返回语法 `[]Diagnostic`（含精确 UTF-8 字节偏移 `Start` 与 `Length`）；
  - 无语法错误时应用规范 `FormatCodeSettings` 执行 `format.FormatDocument`；生成新文本后立即做二次语法自检，确认格式化未引入任何语法错误（否则按内部错误中止，绝不返回损坏源码）。
- 在 `bridge/tsgo/consumer` 新增 `-format <request.json>` 批量模式：一次进程调用处理多个 `{path, source}` 输入，返回对应的 `{path, formatted, diagnostics}` JSON 数组。
- 在 `internal/host.Host` 新增 `FormatBatch`，实现 `compiler/format.Engine` 接口。

### 3.2 `compiler/format` 包

职责与边界（仅依赖标准库、`compiler/diagnostic`、`compiler/source`、`compiler/pipeline`）：

- **输入校验与归一化**：通过 `source.New(path, raw, source.DefaultLimits())` 检查文件大小（≤ 1 MiB）、行数（≤ 10 万行）与合法 UTF-8 编码，剥离 BOM，将输入行尾统一归一化后送入 `Engine`；如返回语法诊断，通过 `Snapshot.MapDiagnostics` 映射为 1 起始行列；
- **目录与项目发现（`DiscoverTargets`）**：
  - 显式传入文件路径时要求 `.ts` 后缀（拒绝 `.d.ts` 与非 `.ts` 文件，报 `fmt.invalid-target` 退出 `2`）；
  - 传入目录路径时按字典序递归收集普通 `.ts` 文件（跳过 `*.d.ts` 以及 `.git`、`.work`、`out`、`bin`、`dist`、`node_modules` 目录）；
  - 未传任何路径且未使用 `--stdin` 时，若当前工作目录或上级存在 `tynel.json`，自动格式化该项目根目录；否则报 `cli.missing-argument`（退出 `2`）；
- **统一差异生成（`UnifiedDiff`）**：纯 Go LCS 行级差异算法，输出标准 `--- a/<path>` / `+++ b/<path>` / `@@ ... @@` 块（上下各保留 3 行上下文），不依赖宿主外部 `diff` 命令；
- **事务性批量写盘（`WriteAtomic`）**：仅当整批文件全部通过语法校验后，才对 `Changed == true` 的文件使用同目录临时文件 + `Sync` + `Rename` 原子替换并保留原文件权限位。

### 3.3 CLI 契约：`tynel fmt`

```text
tynel fmt [<file.ts|目录>...] [--check] [--diff] [--stdin] [--json]
```

模式行为与退出码：

| 组合 | 写盘 | 标准输出 / 诊断输出 | 退出码 |
| --- | --- | --- | --- |
| 默认（文件/目录） | 原子写回有变化的文件 | 输出已格式化的文件路径（`--json` 输出结构化摘要） | 全部合法：`0`；语法错：`1` |
| `--check` | 不写盘 | 列出未规范文件路径（`--json` 输出 `unformatted` 列表） | 全部已规范：`0`；存在未规范或语法错：`1` |
| `--diff` | 不写盘 | 输出所有需调整文件的统一 diff | 全部合法：`0`；语法错：`1` |
| `--check --diff` | 不写盘 | 输出统一 diff | 全部已规范：`0`；存在未规范或语法错：`1` |
| `--stdin` | 不写盘 | 标准输出写出格式化后的完整源码（配合 `--diff` 输出 `<stdin>` diff；配合 `--check` 在未规范时退出 `1`） | 合法（且未触发 `--check` 不一致）：`0`；否则 `1` |

参数约束：

- `--stdin` 不能与文件/目录路径参数同时出现（报 `cli.unexpected-argument` 退出 `2`）；
- `--stdin` 与 `--json` 同时出现且未带 `--check` 时报 `cli.bad-flag`（退出 `2`，避免源码字节与 JSON 信封混用标准输出）。

## 4. 验收标准

### 正向验收
1. `compiler/format` 单测覆盖：行尾/BOM/空文件归一化、多行与单行注释保真、中文与 emoji UTF-8 保真、Unified Diff 生成、目录递归过滤与原子写盘；
2. 语料库幂等与语义等价测试：对 `examples/` 与 `tests/source/testdata/` 中代表性合法 `.ts` 程序（覆盖变量、函数、箭头/匿名函数、对象、数组、元组、可空联合、`??`、`?.`、泛型、循环与标签、复合赋值、多模块导入导出与标准库调用）执行格式化，验证：
   - 严格幂等：`fmt(fmt(src)) == fmt(src)`；
   - 语义等价：格式化后的代码通过 `tynel check` 且降低生成的 NIR（除源码行列号移动外语义结构一致）无错误；
3. CLI 全模式集成测试：默认写回、`--check`（退出 `1` → 写回后退出 `0`）、`--diff`、`--check --diff`、`--stdin`、`tynel.json` 项目无参自动发现、`--json` 报告。

### 负向验收
1. 语法错误文件退出 `1`，精确定位行列，磁盘原文件字节与修改内容 100% 未变；批量模式下 `[valid.ts, broken.ts]` 同批执行时 `valid.ts` 也保持未改写；
2. 非 UTF-8 字节或超出 `source.DefaultLimits()` 的输入退出 `1` 且不写盘；
3. 非 `.ts` 文件、`.d.ts` 文件、不存在路径、`--stdin` 混用路径参数等按对应退出码（`2` 或 `4`）拒绝；
4. `internal/archtest` 确认 `compiler/format` 单向依赖与根模块零 `typescript-go` 导入。
