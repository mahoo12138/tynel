# S6.4 验收记录：API 与标准库文档生成器（`tynel doc`）

> 实际验证时间：2026-11-28（Asia/Shanghai）
> 关联规格：[S6.4 实施规格](../specs/s6-04-docgen/spec.md) · [任务清单](../specs/s6-04-docgen/tasks.md) · [Stage 6 实施计划](../plans/stage-6.md) · [ADR 0005](../decisions/0005-developer-tooling-and-package-boundary.md)

## 1. 验证环境与代码身份

- 宿主机：`darwin/arm64`（macOS，Apple Silicon）
- 工具链：隔离 Go SDK `go version go1.27.3 darwin/arm64`，`tynel-toolchain/1`（`overlay` 模式），前端 `microsoft/typescript-go` `typescript/v7.0.2`（提交 `2bd066d8…`）
- 基线提交：`27ef109`（S6.3 基线，含本次 S6.4 工作区全部改动）

## 2. 关键实现摘要

1. 新增零后端、`typescript-go` 零导入的纯编译器包 `compiler/docgen`（`model.go`、`jsdoc.go`、`source.go`、`stdlib.go`、`discover.go`、`render.go`、`docgen_test.go`）：
   - 建立文档 IR schema v1 与确定性排序 `Finalize`（按模块名及 `(Symbol.Name, Symbol.Kind)` 升序，禁用 JSON HTML 转义以保留 `<T>`）；
   - 实现词法安全的 JSDoc 扫描与解析器（跳过字符串/模板字面量干扰，解析 `@param`、`@returns`/`@return`、`@example`、`@deprecated` 与 `@module`/`@packageDocumentation`，回溯 `export const`/`let` 前缀，并防止私有声明前方注释泄漏为模块文档）；
   - 从 `frontend.Facts` 仅提取 `Exports` 公开声明（结合完整 `formatType` 展开具名泛型与匿名对象属性结构，并融合接口 `readonly` 与字段级 JSDoc）；
   - 从 `compiler/stdlib`（全部 9 个 `@tynel/*` 模块）与 `compiler/natives`（111 项绑定的 `effect`/`targets`/`doc`）合成完整标准库参考（过滤 `_tynelListBrand`）；
   - 实现跳过 `.d.ts` 与 `*.test.ts` 的 `DiscoverSourceFiles`、原子写回 `WriteAtomic` 以及确定性 GFM Markdown / JSON 渲染器。
2. 在 `internal/archtest/arch_test.go` 中为 `compiler/docgen` 增补反向依赖禁令。
3. 在 `cmd/tynel/doc_cmd.go`（接入 `main.go` 与 `help.go`，配套 `doc_cmd_test.go`）交付 `tynel doc` CLI，支持 `--stdlib`、`@tynel/<mod>`、`--root`（及 `tynel.json` 自动根定位）、`--format=markdown|json` 与 `-o <路径>`；报错或存在语法/类型错误时不生成任何输出文件。

## 3. 执行命令与实测结果

```zsh
# 运行 Fork 内部包单测与全量 40 个 Go 包测试（含 compiler/docgen、internal/archtest 与 cmd/tynel/doc_cmd_test.go）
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
| Fork 内部包单测（`cmd/compile/internal/tynel`） | PASS（8/8） | 无回归 |
| 全量 Go 测试（`./tools/test`） | PASS（40/40 个包） | 新增 `compiler/docgen`，含 `TestDoc*` 端到端与搬移一致性测试 |
| `./bridge/go/check` | PASS（26/26） | 无回归 |
| `./bridge/tsgo/check` | PASS（全部通过） | 无回归 |
| `./tools/build` | PASS（退出 `0`） | 生成 `bin/tynel` |

### 实机 CLI 端到端烟测

```zsh
# 校验 --stdlib JSON 重复生成逐字节一致、单模块 Markdown、项目导出与私有过滤，以及报错不产出 -o
rm -rf .work/validation/s6-04-smoke && mkdir -p .work/validation/s6-04-smoke
./bin/tynel doc --stdlib --format=json -o .work/validation/s6-04-smoke/stdlib1.json
./bin/tynel doc --stdlib --format=json -o .work/validation/s6-04-smoke/stdlib2.json
diff -u .work/validation/s6-04-smoke/stdlib1.json .work/validation/s6-04-smoke/stdlib2.json
./bin/tynel doc @tynel/test
./bin/tynel init .work/validation/s6-04-smoke/doc-app
printf '/**\n * 计算加倍结果\n * @param x 输入数值\n * @returns 加倍后的数值\n */\nexport function doubleVal(x: number): number {\n  return hiddenStep(x);\n}\nfunction hiddenStep(n: number): number { return n * 2; }\n' > .work/validation/s6-04-smoke/doc-app/src/api.ts
./bin/tynel doc .work/validation/s6-04-smoke/doc-app
printf 'export function broken( {\n' > .work/validation/s6-04-smoke/broken.ts
(! ./bin/tynel doc .work/validation/s6-04-smoke/broken.ts -o .work/validation/s6-04-smoke/nope.md)
test ! -e .work/validation/s6-04-smoke/nope.md
rm -rf .work/validation/s6-04-smoke
```

实测输出摘要（与 `diff -u` 空差异、退出码 `0` 一致）：

```text
# Tynel 标准库模块 @tynel/test
- 标准库契约：`tynel-stdlib/1`
- Native ABI：`tynel-native-abi/1`
...（10 个导出断言原语均附 Native ID、副作用 process 与签名参数列表）...
# doc-app API 参考
## 模块 `src/api.ts`
- `doubleVal`: `function` · 位置：`src/api.ts:6:1`（未输出 hiddenStep）
/Users/mahoo/Projects/tynel/.work/validation/s6-04-smoke/broken.ts:2:1: error TS1005: '}' expected.
...（退出 1，且 .work/validation/s6-04-smoke/nope.md 未被创建）
```

## 4. 覆盖的正向与负向矩阵

- **正向覆盖**：`compiler/docgen` 覆盖 JSDoc 全部标签（含中文/emoji 与字符串中 `/**` 干扰）、私有注释不升格为模块说明、完整 `formatType`（具名泛型与匿名对象展开）、全部 9 个 `@tynel/*` 模块与 111 项原生绑定覆盖且无 `_tynelListBrand` 泄漏；CLI 端到端验证 `--stdlib` Markdown/JSON、单模块 `@tynel/collections` 与 `@tynel/math`、多模块与跨包 `tynel.json` 项目跳过 `*.test.ts`、私有声明零泄漏、子目录无参自动发现，以及项目整体搬移到另一目录后 Markdown 与 JSON 均逐字节一致。
- **负向覆盖**：TypeScript 语法错误或类型错误在配合 `-o <路径>` 时按退出码 `1` 失败且绝不创建或覆盖输出文件；未知标准库模块 `@tynel/unknown` 退出 `1` 且不生成输出文件；无效 `--format=html`、`--stdlib` 混用路径或 `--root`、`@tynel/*` 与普通文件混用、空目录无 `.ts` 文件均按用法错误退出 `2`。

## 5. 后续衔接

- Stage 6 工具链前四个工作包（`S6.1`–`S6.4`）已全部落地并验证通过；
- 下一工作包为 **S6.5：Language Server Protocol（`tynel lsp`）**。
