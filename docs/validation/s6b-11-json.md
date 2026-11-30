# S6B.11 验证报告：`@tynel/json` 严格解析与确定性序列化

> 日期：2026-11-30
> 关联规格：[S6B.11 规格说明](../specs/s6b-11-json/spec.md)、[Stage 6B 实施计划](../plans/stage-6b.md)

## 1. 交付摘要

- **第 12 个内置标准库模块 `@tynel/json`**（[`compiler/stdlib/declarations/json.d.ts`](../../compiler/stdlib/declarations/json.d.ts)）：共 `17` 项导出（`8` 项 `TypeOnly` 类型：`JsonNull`、`JsonBool`、`JsonNumber`、`JsonString`、`JsonArray`、`JsonObject`、`JsonValue`、`JsonResult<T>` + `9` 项原生函数：`jsonNull`、`jsonBool`、`jsonNumber`、`jsonString`、`jsonArray`、`jsonObject`、`parseJson`、`stringifyJson`、`stringifyJsonPretty`）。
- **Native ABI v1 零破坏扩充**：从 `179` 项增至 **`188`** 项（`direct=112`、`object=33`、`collection=37`、`jsonFactory=6`），新增 `PatternJsonValue` 并刷新 `native-abi-v1.json`、`stdlib-v1.json` 与 `toolchain.golden.json`。
- **零反射 UTF-16 运行时**（[`runtime/json/json.go`](../../runtime/json/json.go)）：手写严格 RFC 8259 UTF-16 递归下降解析器（`MaxDepth = 1024`、精确 0-based `offset` 与 1-based `line`/`column`、重复键后写覆盖、保留代理对与孤立代理项）与确定性序列化器（UTF-16 码元升序键排序、不转义 `<` / `>` / `&`、`-0` 输出 `"0"`、拒绝 `NaN`/`±Infinity`/循环引用/非法 `indent` 并返回扁平 `JsonResult`）。
- **Go Fork 后端与集合联合重装箱**：在 `toolchain/go/overlay/cmd/compile/internal/tynel/{types.go,natives.go,lower.go,collections.go}` 实现 `JsonValue` 判别联合与 `*tynelJsonValue` 双向静态转换（含 `depth > 1024` 环保护），并补齐 `map_get` 对联合值类型（如 `Map<string, JsonValue>` 返回 `JsonValue | undefined`）的超联合重装箱。

## 2. 实测验证结果

| 验证项 | 命令 | 结果 |
| --- | --- | --- |
| 运行时单测 | `go test -count=1 ./runtime/...` | **14/14 包通过**（含 `runtime/json` 全套 RFC 8259、行列偏移、深度上限、循环图、非有限数与孤立代理项单测） |
| 四目标交叉编译 | `GOOS={darwin,linux,windows} GOARCH={arm64,amd64} CGO_ENABLED=0 go build ./runtime/json` | **4/4 目标通过**（`darwin/arm64`、`linux/arm64`、`linux/amd64`、`windows/amd64`） |
| Go Fork 内部单测 | `./tools/toolchain/build-fork && ./tools/toolchain/build-fork --test-fork` | **9/9 通过**（含 `188` 项 Native ABI 完备性与互斥断言） |
| 全仓 Go 测试套件 | `go test -count=1 ./compiler/... ./internal/... ./runtime/... ./cmd/... ./tests/...` | **46/46 包通过**（含 `tests/source/testdata/json.ts`、负向 `json-print.ts`/`json-bad-arg.ts` 与 `TestGCVisibleJson`） |
| 真实 JSON + 激进 GC 压测 | `GOGC=1 GOMAXPROCS=1 ./bin/tynel run tests/source/testdata/gc-visible-json.ts -- toolchain/go/patches/manifest.json` | **通过**，确定性输出 `1020`（12 轮真实仓库 JSON 解析/AST 遍历/紧凑与缩进重序列化往返逐字节一致） |
| 前端桥接门禁 | `./bridge/tsgo/check` | **全部通过** |
| 后端桥接门禁 | `./bridge/go/check` | **26/26 通过** |
| 格式与空白检查 | `git diff --check` | **0 问题** |

## 3. 架构红线核查

- 零 `any`、零反射（`reflect`）、零 `unsafe`（`runtime/json` 仅依赖 Go 标准库与 `runtime/tynelrt`）。
- 零上游 Go `src/runtime`、`cmd/link`、`cmd/asm` 补丁，零业务 `.go` 源码生成。
- `node` 未安装在当前宿主机，`TestNodeReference` 按既有规则跳过，已同步补齐 `tests/source/reference.json` 与 `tests/source/source_test.go` 中的 Node 22 `@tynel/json` ESM 映射桩。
