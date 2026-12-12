# Web Playground

Tynel 内置一个单文件自包含的本地 Web Playground（`cmd/tynel-playground`），启动后在本地监听 HTTP 服务并自动打开浏览器，支持在线编写 Tynel 代码、实时编译运行以及与原生进程的标准输入输出交互。

## 构建与启动

在仓库根目录使用隔离 Go 工具链编译并启动：

```bash
# 构建单文件二进制（前端页面已通过 go:embed 内嵌）
./.work/toolchain/go1.27.3-sdk-darwin-arm64/bin/go build -trimpath -o ./bin/tynel-playground ./cmd/tynel-playground

# 启动并自动打开浏览器（默认监听 127.0.0.1:8765）
./bin/tynel-playground
```

### 启动参数

| 参数 | 默认值 | 说明 |
| --- | --- | --- |
| `--addr` | `127.0.0.1:8765` | HTTP 监听地址（支持 `:0` 分配随机端口） |
| `--no-open` | `false` | 仅启动监听，不自动唤起系统浏览器 |
| `--tynel` | 自动探测 | 手动指定 `tynel` 编译器路径（默认查找 `bin/tynel` 或 `PATH`） |
| `--timeout` | `60s` | 单次编译与运行会话的最大超时上限 |

## 核心功能

- **TypeScript / Tynel 语法高亮**：零外部 CDN 依赖的内置词法高亮层，覆盖关键字、类型、函数、注释、字符串与模板插值，支持 `Tab` 两空格缩进与 `Cmd/Ctrl + Enter` 快捷运行。
- **多文件标签页**：顶部标签栏支持切换文件、点击 `+` 弹窗新建 `.ts` 文件与删除文件，入口文件带绿色标记；点击运行或检查时会将整个多文件工作区写入临时目录交由 `tynel` 编译。
- **实时流式交互控制台**：
  - 通过 SSE 实时输出编译状态、`stdout` 与 `stderr`（自动清洗临时目录前缀，保留精确的 `main.ts:行:列` 诊断）。
  - 程序运行期间，底部输入栏实时写入子进程 `stdin`（适用于 `@tynel/io` 的 `readStdinLine()`），右侧 `EOF` 按钮可关闭标准输入流（适用于 `readStdinAll()`）。
  - 支持随时点击「停止」终止编译或长驻进程。
- **内置预设示例**：开箱提供 `Hello World`、`交互式输入 (stdin)`、`多文件模块`、`Collatz 序列` 与 `读取全部输入 (EOF)` 5 个可直接运行的示例。

## 架构说明

Playground 服务端完全基于 Go 标准库实现，零第三方依赖：

- `GET /`：返回内嵌单页应用
- `GET /api/info`：返回当前 `tynel version` 与预设列表
- `POST /api/check`：接收 `{ files, entry }`，调用 `tynel check`
- `POST /api/fmt`：调用 `tynel fmt --stdin` 格式化当前活动文件
- `POST /api/run`：创建运行会话并返回 `sessionId`
- `GET /api/sessions/{id}/events`：SSE 实时流式推送 `status` / `stdout` / `stderr` / `done`
- `POST /api/sessions/{id}/stdin` · `/eof` · `/stop`：交互输入、关闭流与中断进程
