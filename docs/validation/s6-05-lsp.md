# S6.5 验收记录：Language Server Protocol（`tynel lsp`）

> 实际验证时间：2026-11-28（Asia/Shanghai）
> 关联规格：[S6.5 实施规格](../specs/s6-05-lsp/spec.md) · [任务清单](../specs/s6-05-lsp/tasks.md) · [Stage 6 实施计划](../plans/stage-6.md) · [ADR 0005](../decisions/0005-developer-tooling-and-package-boundary.md)

## 1. 验证环境与代码身份

- 宿主机：`darwin/arm64`（macOS，Apple Silicon）
- 工具链：隔离 Go SDK `go version go1.27.3 darwin/arm64`，`tynel-toolchain/1`（`overlay` 模式），前端 `microsoft/typescript-go` `typescript/v7.0.2`（提交 `2bd066d8…`）
- 基线提交：`ba42069`（S6.4 基线，含本次 S6.5 工作区全部改动）

## 2. 关键实现摘要

1. 扩展前端隔离适配层 `bridge/tsgo/_adapter`（`adapter.go`、`lsp.go`、`lsp_test.go`）并由 `./tools/toolchain/prep --frontend-only` 同步：
   - 新增 `Options.AllowEmptySource`（默认保持 `false` 不破坏现有契约）与 `userFiles`/`paths` 追踪，支持编辑器新建与全删空缓冲区；
   - 基于上游 `internal/ls` 封装纯值型 `DiagnosticsForFile`、`FactsForFile`、`Hover`、`Definition`、`References`、`DocumentSymbols`、`Completions`（支持 `import ... from "@tynel/...` 模块路径与导出补全）、`PrepareRename` 与 `Rename`（强制拦截内置 `@tynel/*` 标准库、`.d.ts` 声明符号与保留字/非法标识符）。
2. 在 `bridge/tsgo/consumer`（`main.go`、`serve.go`、`serve_test.go`）交付 `-serve` 常驻 stdio NDJSON 会话，并在 `internal/host/session.go`（配套 `session_test.go`）管理常驻子进程：
   - 每次 `sync` 关闭旧 `tyneladapter.Session` 释放内存，延迟构建统一程序视图并合并输出 TypeScript + `capability` + `modules` 三源诊断与 `format`；
   - `internal/host.Session` 捕获管道/EOF 异常并自动重启 `consumer -serve`、递增 `RestartCount()` 并重放最近工作区快照，保障前端崩溃后无感恢复。
3. 新增 `internal/lsp`（`protocol.go`、`transport.go`、`position.go`、`workspace.go`、`server.go`、`position_test.go`）与 `cmd/tynel/lsp_cmd.go`（接入 `main.go`、`help.go`，配套 `lsp_cmd_test.go`）：
   - 实现标准 `Content-Length` stdio JSON-RPC 2.0（LSP 3.17）传输、`ByteOffsetToUTF16Position` / `UTF16PositionToByteOffset` / `LineColToLSPRange` 双向 UTF-8 ↔ UTF-16 换算、`didOpen`/`didChange`/`didSave`/`didClose` 同步与 `textDocument/publishDiagnostics` 推送、`formatting`（直接复用 `compiler/format`），以及 `internal/archtest` 分层依赖守卫（继续保证根模块零 `typescript-go` 导入）。

## 3. 执行命令与实测结果

```zsh
# 同步 _adapter 新增 LSP 查询与单测至 .work/frontend/typescript-go
./tools/toolchain/prep --frontend-only

# 运行 Fork 内部包单测与全量 41 个 Go 包测试（含 internal/lsp、internal/host、internal/archtest 与 cmd/tynel/lsp_cmd_test.go）
./tools/test

# 运行 26 项独立 Go 桥接回归与 TypeScript 前端回归（含 tyneladapter/lsp_test.go 与 consumer/serve_test.go）
./bridge/go/check
./bridge/tsgo/check

# 构建最新 tynel 二进制
./tools/build
```

实测结果：

| 检查项 | 实际结果 | 备注 |
| --- | --- | --- |
| `./tools/toolchain/prep --frontend-only` | PASS（退出 `0`） | 同步 `lsp.go` 与 `lsp_test.go` |
| Fork 内部包单测（`cmd/compile/internal/tynel`） | PASS（8/8） | 无回归 |
| 全量 Go 测试（`./tools/test`） | PASS（41/41 个包） | 新增 `internal/lsp`，含 `host.Session` 与 `tynel lsp` 端到端及崩溃恢复回归 |
| `./bridge/go/check` | PASS（26/26） | 无回归 |
| `./bridge/tsgo/check` | PASS（全部通过） | 含 `tyneladapter` LSP 单测与 `consumer -serve` 单测 |
| `./tools/build` | PASS（退出 `0`） | 生成 `bin/tynel` |

### 实机 CLI 端到端烟测

```zsh
# 启动真实 ./bin/tynel lsp --root .work/validation/s6-05-smoke，通过 Content-Length stdio 发送
# initialize -> initialized -> didOpen -> hover -> formatting -> shutdown -> exit，校验响应与退出码 0
python3 - <<'PY'
import json, pathlib, shutil, subprocess

smoke = pathlib.Path(".work/validation/s6-05-smoke")
shutil.rmtree(smoke, ignore_errors=True)
(smoke / "src").mkdir(parents=True)
(smoke / "tynel.json").write_text('{"schemaVersion":1,"name":"lsp-smoke","version":"0.1.0","entry":"src/main.ts"}\n')
main_ts = (smoke / "src" / "main.ts").resolve()
main_ts.write_text('export function add(a: number, b: number): number { return a + b; }\n')

proc = subprocess.Popen(["./bin/tynel", "lsp", "--root", str(smoke)], stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=subprocess.PIPE)
# ...依次发送 initialize / initialized / didOpen / hover / formatting / shutdown / exit...
PY
```

实测结果：真实 `./bin/tynel lsp` 进程返回 `positionEncoding: "utf-16"`、空诊断通知、Markdown 悬停签名为 ```` ```typescript ```` 与 2 空格格式化 `TextEdit`，并在收到 `shutdown` 与 `exit` 后以状态码 `0` 正常退出。

## 4. 覆盖的正向与负向矩阵

- **正向覆盖**：`initialize`/`initialized` 握手与能力宣告；`didOpen` 触发内存 `TS2322` 实时诊断；含中文与 emoji（`/* 中文 😀 */ const escapeVal: any`）行增量编辑精确计算 UTF-16 `character=18` 触发 `cap.any`；`module.type-import` 实时模块诊断；修复后自动推送空数组清空诊断；`tynel.json` 本地包跨文件 `definition`、`hover`、`references`、`documentSymbol`；`@tynel/*` 导入路径与成员 `completion`；用户符号跨包 `prepareRename`/`rename`；`formatting` 复用 `compiler/format`；`shutdown` 后 `exit` 退出 `0`。
- **负向与韧性覆盖**：未 `initialize` 前请求返回 `-32002`；`shutdown` 后请求返回 `-32600`；未知方法返回 `-32601`；畸形 `Content-Length` 头与非法 JSON 帧返回 `-32700` 且服务持续响应；`@tynel/math` 标准库 `abs` 重命名被 `-32602` 安全拒绝；重命名为保留字 `const` 被 `-32602` 拒绝；强杀底层 `consumer -serve` 进程后下一次请求自动重启恢复并重放未保存缓冲区（`FrontendRestarts() >= 1`）；`tynel lsp extra` 退出 `2`、缺失 `--root` 退出 `4`。

## 5. 后续衔接

- Stage 6 工具链前五个工作包（`S6.1`–`S6.5`）已全部落地并验证通过；
- 下一工作包为 **S6.6：调试信息、符号检查与性能分析（`--debug`、`--profile`、`tynel debug`、`tynel profile`）**。
