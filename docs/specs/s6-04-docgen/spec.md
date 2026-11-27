# S6.4 实施规格：API 与标准库文档生成器（`tynel doc`）

> 状态：已实现并验证（2026-11-28）
> 关联：[Stage 6 计划](../../plans/stage-6.md)、[ADR 0005](../../decisions/0005-developer-tooling-and-package-boundary.md)、[任务清单](./tasks.md)、[S6.4 验收记录](../../validation/s6-04-docgen.md)、[CLI 参考](../../reference/cli.md)

## 1. 背景与目标

截至 S6.3 收口（`27ef109`），Tynel 已具备包管理、代码格式化与原生测试运行器，但项目与内置标准库尚无统一的离线 API 文档生成工具。

S6.4 在不依赖后端编译器、不外泄 `typescript-go` 内部句柄、不修改既有 `compiler/stdlib/declarations/*.d.ts` 与黄金快照的前提下，交付纯编译器包 `compiler/docgen` 与命令行入口 `tynel doc`：

1. 直接从 `frontend.Facts` 与源码 JSDoc（`/** ... */`）合成用户模块及 `tynel.json` 本地/归档依赖项目的导出 API 文档，严格屏蔽私有未导出声明；
2. 直接从 `compiler/stdlib`（全部 9 个 `@tynel/*` 模块）与 `compiler/natives`（111 项绑定的 `effect`、`targets` 与 `doc`）提取内置标准库完整参考；
3. 输出确定性、逐字节可复现的 Markdown 与 JSON（schema v1）文档，在任意错误下绝不产生残缺输出文件。

## 2. 包架构与文档 IR 契约（`compiler/docgen`）

`compiler/docgen` 只允许导入 Go 标准库与 `compiler/{diagnostic,frontend,natives,source,stdlib}`，不得反向依赖 `internal/*`、`cmd/*` 或下游语义/后端包，并由 `internal/archtest` 守卫。

### 2.1 文档 Schema v1（`model.go`）

- `Document`：`schemaVersion`（固定 `1`）、`kind`（`stdlib` 或 `project`）、`title`、可选的 `stdlibVersion`/`nativeABI`/`digest`（`stdlib` 模式）及 `modules`；
- `Module`：`name`、`kind`（`stdlib` 或 `source`）、`summary`、`description`、可选 `sha256` 及 `symbols`；
- `Symbol`：`name`、`kind`（`function`/`constant`/`variable`/`interface`/`type`）、`signature`、`summary`、`description`、`typeParams`、`params`（含 `name`/`type`/`optional`/`description`）、`returns`/`returnDoc`、`fields`（含 `name`/`type`/`readonly`/`optional`/`description`）、`valueType`、`constValue`、`examples`、`deprecated`、可选标准库元数据 `nativeId`/`effect`/`targets`/`typeOnly`，以及源码相对位置 `location`（`file`/`line`/`column`）。
- 确定性规则：`Finalize` 按 `Module.Name` 升序排列模块、按 `(Symbol.Name, Symbol.Kind)` 升序排列符号，空切片归一为 `[]`，JSON 序列化禁用 HTML 转义（`<T>` 原样保留）。

### 2.2 JSDoc 解析与防泄漏规则（`jsdoc.go`、`source.go`）

- 单趟正向词法注释扫描，跳过字符串、模板字面量与 `//` 行注释，仅识别 `/** ... */`（排除 `/**/` 与 `/***` 退化情况），提取正文首段为 `summary`、后续段落为 `description`（单段不重复填 `description`），并解析 `@param`、`@returns`/`@return`、`@example`、`@deprecated` 与 `@module`/`@packageDocumentation`；
- 文件顶层模块注释提取仅在明确标注 `@module`/`@packageDocumentation` 或紧跟 `import` / 另一段 JSDoc 时生效；位于私有未导出声明之前的注释绝不提升为模块文档或泄漏到公开输出；
- 针对前端 `facts.Declaration.Start` 对 `export const|let` 指向标识符的特征，提取前置 JSDoc 时向前越过 `const`/`let`/`var`/`export`/`declare` 修饰符以准确绑定注释；
- 仅遍历 `facts.Exports`，结合自主 `formatType` 展开具名泛型对象（如 `FsResult<string>`）与匿名对象属性结构，不泄漏本机磁盘绝对路径（位置路径使用相对项目展示根的斜杠路径）。

### 2.3 内置标准库提取（`stdlib.go`）

- 覆盖 `compiler/stdlib` 全部 9 个内置模块（`@tynel/collections`、`@tynel/fs`、`@tynel/io`、`@tynel/math`、`@tynel/path`、`@tynel/process`、`@tynel/test`、`@tynel/text`、`@tynel/time`）；
- 为每个 `ExportNative` 融合 `natives.Lookup` 的 `doc`、`effect` 与 `targets`；为 `ExportConstant` 解码数值/字符串常量值；将 `@tynel/collections` 的 `List<T>` 规范呈现为不透明动态列表接口 `export interface List<T>`，过滤内部 `_tynelListBrand` 私有符号。

## 3. CLI 契约（`tynel doc`）

```text
tynel doc [<file|dir>...|--stdlib|@tynel/<mod>] [--root <目录>] [--format=markdown|json] [-o <路径>]
```

- `--stdlib`：生成全部 9 个内置标准库模块参考（不启动前端宿主）；与位置参数或 `--root` 混用按用法错误退出 `2`；
- `@tynel/<mod>`：生成单个标准库模块文档（不启动前端宿主）；未知模块按源码错误 `doc.unknown-stdlib` 退出 `1`；与普通文件/目录或 `--root` 混用退出 `2`；
- 用户源码路径：省略路径且无 `--stdlib` 时自动使用 `--root` 或向上定位 `tynel.json`；目录发现跳过 `.d.ts`、`*.test.ts` 与 `.git`/`.work`/`out`/`bin`/`dist`/`node_modules`/`vendor`，发现 0 个文件退出 `2`；
- `-o <路径>`：原子写回目标文件；任一文件存在语法或类型错误时报告诊断并以退出码 `1` 失败，绝不生成或覆盖 `-o` 文件；
- `--format`：默认为 `markdown`，仅接受 `markdown` 或 `json`，其余值退出 `2`。

## 4. 验收标准

### 正向验收
1. `compiler/docgen` 单测全绿，覆盖 JSDoc 解析（含中文与字符串干扰）、`formatType`、私有注释防泄漏、9 个标准库与 111 项原生绑定覆盖、零 `_tynelListBrand` 泄漏及目录发现过滤；
2. `tynel doc --stdlib` 与 `tynel doc @tynel/<mod>` 重复生成 Markdown 与 JSON 逐字节一致，`<T>` 不被 HTML 转义；
3. 多模块与含本地 `path` 依赖的项目经 `tynel doc` 生成 Markdown 与 JSON 文档：自动跳过 `*.test.ts`，私有声明零泄漏，项目整体搬移到新路径后输出仍逐字节一致。

### 负向验收
1. 存在 TypeScript 语法或类型错误的文件在带 `-o <path>` 时退出 `1` 且不写出/污染输出文件；
2. 未知 `@tynel/<mod>` 退出 `1` 且不写出 `-o` 文件；
3. 无效 `--format`、`--stdlib` 混用路径或 `--root`、无 `.ts` 空目录等非法参数按用法错误退出 `2`。
