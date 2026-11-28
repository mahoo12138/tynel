# S6.5 实施规格：Language Server Protocol（`tynel lsp`）

> 状态：已实现并验证（2026-11-28）
> 关联：[Stage 6 计划](../../plans/stage-6.md)、[ADR 0005](../../decisions/0005-developer-tooling-and-package-boundary.md)、[任务清单](./tasks.md)、[S6.5 验收记录](../../validation/s6-05-lsp.md)、[CLI 参考](../../reference/cli.md)

## 1. 背景与目标

截至 S6.4 收口（`ba42069`），`tynel check`、`fmt`、`test` 与 `doc` 均通过一次性前端子进程执行，无法满足编辑器键入时的内存未保存缓冲区增量同步与低延迟语义交互需求。

S6.5 在严守 [ADR 0005](../../decisions/0005-developer-tooling-and-package-boundary.md) 前端隔离红线（`internal/archtest` 继续确保仓库根 Go 模块零 `typescript-go` 导入）的前提下，打通标准 LSP 3.17 stdio 服务：

1. 在隔离适配层 `bridge/tsgo/_adapter/lsp.go` 复用上游 `internal/ls` 暴露纯值型语义查询接口（Diagnostics、Facts、Hover、Definition、References、DocumentSymbol、Completion、PrepareRename、Rename），不外泄任何上游指针；
2. 在 `bridge/tsgo/consumer -serve` 实现单行 JSON-RPC 常驻会话（每次 `sync` 关闭旧会话释放内存，合并产出 TS + `capability` + `modules` 实时诊断并内置 `format`），由 `internal/host.Session` 管理子进程生命周期与崩溃自动重启重放；
3. 新增 `internal/lsp` 实现标准 `Content-Length` stdio 传输、UTF-8 ↔ UTF-16（含中文与 emoji 代理对）双向坐标换算、LSP 3.17 生命周期与核心语言能力，并在 `cmd/tynel` 交付 `tynel lsp [--root <目录>]`。

## 2. 分层架构与协议边界

```text
编辑器 / 客户端 ◀══ stdio JSON-RPC 2.0 (LSP 3.17 Content-Length) ══▶ cmd/tynel lsp
                                                                          │
                                                                    internal/lsp
                                                                          │
                                                                 internal/host.Session
                                                                 （纯 Go 数据 + 崩溃重放）
                                                                          │
                                                                  stdio NDJSON 管道
                                                                          │
                                                            bridge/tsgo/consumer -serve
                                                                          │
                                                         bridge/tsgo/_adapter (tyneladapter)
```

- 前端子进程构建提示仅写入 `stderr`，绝不污染 `stdout` 的 `Content-Length` 帧流；
- 根模块仅通过 `internal/host` 消费纯数据结构体，无任何 `typescript-go` 导入；
- `textDocument/formatting` 直接复用 `compiler/format.FormatFiles` 与 `host.Session.FormatBatch`。

## 3. LSP 3.17 能力矩阵与生命周期契约

| 能力 / 方法 | 行为摘要 |
| --- | --- |
| `initialize` / `initialized` | 返回 `positionEncoding: "utf-16"`、全/增量文本同步（`openClose` + `Incremental`）及全部已实现能力声明；未 `initialize` 前其余请求返回 JSON-RPC `-32002`（`ServerNotInitialized`） |
| `shutdown` / `exit` | `shutdown` 后关闭常驻后端会话并返回 `null`，后续非 `exit` 请求返回 `-32600`（`InvalidRequest`）；`exit` 按是否已 `shutdown` 返回退出码 `0` 或 `1` |
| `textDocument/didOpen\|didChange\|didSave\|didClose` | 维护未保存内存缓冲区快照与增量编辑，向 `consumer -serve` 执行 `sync` 并实时推送 `textDocument/publishDiagnostics` |
| 三源合并诊断 | 同步合并 TypeScript 诊断（`tynel-ts`）、原生能力检查（`tynel-capability`）与跨模块符号表诊断（`tynel-modules`），在修复后自动推送空数组清空旧诊断 |
| `textDocument/hover` | 返回 Markdown 签名与注释说明，范围采用 UTF-16 坐标 |
| `textDocument/definition` | 支持同文件、跨文件与 `tynel.json` 本地包 `.ts` 跳转定义，过滤虚拟 `/__tynel__/stdlib/` 内部声明路径 |
| `textDocument/references` | 跨工作区 `.ts` 文件查找引用，按 `(File, Line, Character)` 确定性排序 |
| `textDocument/documentSymbol` | 返回层级 `DocumentSymbol` 树 |
| `textDocument/completion` | 在 `import ... from "<前缀>` 内补全 9 个 `@tynel/*` 模块与已声明工作区包名；在语句/花括号内复用 TS 语义补全 `@tynel/*` 导出与本地符号 |
| `textDocument/prepareRename` & `rename` | 仅允许重命名工作区用户 `.ts` 符号；对 `@tynel/*` 标准库、`.d.ts` 声明文件符号与 JS/TS/Tynel 保留字或非法标识符安全拒绝 |
| `textDocument/formatting` | 复用 `compiler/format` 规范 2 空格格式化；源码含语法错误时返回空编辑列表且绝不破坏文本 |

错误处理与韧性：

- 帧解析异常或畸形 JSON 返回标准 `-32700`（`ParseError`），服务端不崩溃并继续处理后续帧；
- 未知方法返回 `-32601`（`MethodNotFound`），参数无效或重命名校验被拒返回 `-32602`（`InvalidParams`）；
- `internal/host.Session` 检测子进程意外终止时自动重启 `consumer -serve`、递增 `RestartCount()` 并重放未保存缓冲区状态。

## 4. 验收标准

### 正向验收
1. `bridge/tsgo/_adapter/lsp_test.go`、`bridge/tsgo/consumer` `-serve` 测试、`internal/lsp` 坐标/传输单测（覆盖中文、emoji 代理对 `😀`、中文/空格 URI 编解码）与 `internal/host` 崩溃恢复测试全部通过；
2. 端到端 stdio JSON-RPC 回归测试覆盖：`initialize` → `didOpen`（`TS2322`）→ 含中文/emoji 行 `didChange` 增量编辑（精准 UTF-16 `cap.any` 与 `module.type-import` 实时诊断）→ `tynel.json` 本地包跨文件 `definition`/`hover`/`references`/`documentSymbol` → `@tynel/*` 模块与导出 `completion` → `prepareRename`/`rename` → `formatting` → `shutdown`/`exit`（退出码 `0`）；
3. `internal/archtest`、8 项 Go Fork 单测、全量 41 个 Go 包、`./bridge/go/check` 与 `./bridge/tsgo/check` 全绿。

### 负向验收
1. 未初始化请求返回 `-32002`；`shutdown` 后请求返回 `-32600`；未知方法返回 `-32601`；畸形 JSON 帧返回 `-32700` 且后续请求继续正常响应；
2. 对 `@tynel/math` 符号 `abs` 执行 `prepareRename`/`rename` 被安全拒绝；重命名为保留字 `const` 按 `-32602` 拒绝；
3. 强杀 `consumer -serve` 子进程后下一次请求无感恢复（`FrontendRestarts() >= 1`）并基于未保存缓冲区返回正确结果；`tynel lsp extra` 按用法错误退出 `2`。
