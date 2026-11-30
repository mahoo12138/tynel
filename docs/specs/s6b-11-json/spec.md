# S6B.11 规格说明：`@tynel/json` 严格解析与确定性序列化

> 状态：已定稿（2026-11-30）
> 关联决策：[ADR 0006](../../decisions/0006-bootstrap-readiness-language-and-stdlib.md)、[Stage 6B 实施计划](../../plans/stage-6b.md)

## 1. 目标与边界

建立第 `12` 个内置标准库模块 **`@tynel/json`**（零 `any`、零反射、零 `unsafe`、零 `src/runtime` 补丁、零业务 `.go` 源码生成），使纯 Tynel 程序能够严格解析与确定性序列化任意 RFC 8259 JSON 文档（包括仓库真实 `tynel.json`、`dump facts`、`dump nir` schema 4 样本）。

- **零破坏兼容**：`tynel-stdlib/1` 从 `11` 模块扩充至 `12` 模块；`tynel-native-abi/1` 从 `179` 项扩充至 `188` 项（新增 `@tynel/json` 9 项绑定）；既有 11 个模块与 179 项绑定零改动。
- **无异常显式结果模型**：所有解析与序列化错误（畸形 JSON、尾部垃圾、`NaN`/`Infinity`、非法缩进、嵌套深度超限或循环引用）均返回扁平 `JsonResult<T>`，绝不 panic 或静默丢字段。

## 2. 模块导出契约（`compiler/stdlib/declarations/json.d.ts`）

共 `17` 项导出（`8` 项 `TypeOnly` 类型 + `9` 项原生函数）：

- **判别联合 AST 模型**：
  - `JsonNull`: `{ readonly kind: "null"; }`
  - `JsonBool`: `{ readonly kind: "boolean"; readonly value: boolean; }`
  - `JsonNumber`: `{ readonly kind: "number"; readonly value: number; }`
  - `JsonString`: `{ readonly kind: "string"; readonly value: string; }`
  - `JsonArray`: `{ readonly kind: "array"; readonly items: List<JsonValue>; }`
  - `JsonObject`: `{ readonly kind: "object"; readonly entries: Map<string, JsonValue>; }`
  - `JsonValue`: `JsonNull | JsonBool | JsonNumber | JsonString | JsonArray | JsonObject`
  - `JsonResult<T>`: `{ readonly ok: boolean; readonly value: T; readonly errorMessage: string; readonly offset: number; readonly line: number; readonly column: number; }`
- **6 项构造工厂（统一返回 `JsonValue`，便于构造异构数组/对象）**：
  - `jsonNull(): JsonValue` (`tynel.json.null`)
  - `jsonBool(value: boolean): JsonValue` (`tynel.json.bool`)
  - `jsonNumber(value: number): JsonValue` (`tynel.json.number`)
  - `jsonString(value: string): JsonValue` (`tynel.json.string`)
  - `jsonArray(items: List<JsonValue>): JsonValue` (`tynel.json.array`)
  - `jsonObject(entries: Map<string, JsonValue>): JsonValue` (`tynel.json.object`)
- **3 项解析与序列化原语**：
  - `parseJson(input: string): JsonResult<JsonValue>` (`tynel.json.parse`)
  - `stringifyJson(val: JsonValue): JsonResult<string>` (`tynel.json.stringify`)
  - `stringifyJsonPretty(val: JsonValue, indent: number): JsonResult<string>` (`tynel.json.stringify_pretty`)

## 3. 精确语义规范

1. **严格 RFC 8259 解析（`parseJson`）**：
   - 基于 UTF-16 码元序列（`tynelrt.String.Units()`）手写递归下降解析器，不依赖 Go `encoding/json` 反射。
   - 空白仅限 `0x20`、`0x09`、`0x0A`、`0x0D`；解析完根节点后若存在非空白尾部字符则报错。
   - 字符串严格校验转义（`\"`、`\\`、`\/`、`\b`、`\f`、`\n`、`\r`、`\t`、`\uXXXX`），拒绝未转义控制字符（`< 0x20`），保留 UTF-16 代理对与孤立代理项。
   - 数字严格遵循 RFC 8259（禁止前导零、禁止 `+1`、禁止 `.5`/`1.`、禁止 `NaN`/`Infinity`）；溢出至 `±Infinity` 返回 `ok: false`。
   - 重复对象键按后写入覆盖前值（与 JS `JSON.parse` / `Map.set` 一致）。
   - 最大嵌套深度 **`1024`**；任何错误均返回 `ok: false`、安全零值 `JsonNull`、精确 0-based UTF-16 `offset` 与 1-based `line`/`column` 及可读 `errorMessage`。
2. **确定性序列化（`stringifyJson` / `stringifyJsonPretty`）**：
   - 对象键按 UTF-16 码元字典序严格升序排列，保证跨运行/跨插入顺序输出确定。
   - 字符串仅转义 `"`、`\`、`\b`、`\f`、`\n`、`\r`、`\t` 与 `< 0x20` 控制字符（`\u00xx`），**不把 `<`、`>`、`&` 转义成 `\u003c`**。
   - 数值格式化遵循 ECMA-262（`-0` 输出 `"0"`）；遇到 `NaN` / `±Infinity` 返回 `ok: false`。
   - 嵌套深度超过 `1024`（含用户构造的循环引用图）返回 `ok: false`。
   - `stringifyJsonPretty` 要求 `indent` 为 `[0, 16]` 整数（`indent === 0` 等价于紧凑换行/无缩进前缀，非法 `indent` 返回 `ok: false`）。

## 4. 验收标准

- 正向：解析并确定性重序列化所有 JSON 类型、转义字符、中文/emoji/孤立代理项、嵌套结构与仓库真实 `tynel.json` / NIR JSON；工厂函数与 `switch (v.kind)` 判别缩窄端到端通过；`GOGC=1 GOMAXPROCS=1` 压测通过。
- 负向：畸形 JSON、尾部垃圾、深度 > 1024、`NaN`/`Infinity` 序列化、循环 `JsonArray` 序列化均返回 `JsonResult` 错误；`console.log(jsonNull())` 被 `cap.bad-console-call` 拒绝；非法实参被 TS2345 拒绝；四目标 `CGO_ENABLED=0` 交叉编译通过。
