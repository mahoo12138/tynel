# 命令行 API 参考

```text
tynel [--diagnostics=human|json] <命令> [参数]
```

全局选项 `--diagnostics=human|json` 可放在子命令前后；设为 `json` 时，所有失败诊断以单个 JSON 信封写入 `stderr` 并隐藏进度文本。

## 用户命令一览

| 命令 | 语法 | 说明 |
| --- | --- | --- |
| `version` | `tynel version` | 输出编译器版本、目标平台、工具链、前端与 17 个标准库摘要 |
| `init` | `tynel init [目录] [--name <包名>]` | 初始化最小项目（`tynel.json` 与 `src/main.ts`） |
| `pkg` | `tynel pkg lock\|verify\|list\|cache [--root <目录>] [--json]` | 管理本地与归档包依赖、锁文件与内容寻址缓存 |
| `fmt` | `tynel fmt [<file\|dir>...] [--check] [--diff] [--stdin] [--json]` | 确定性格式化源码（2 空格缩进、LF 换行、语法错误时整批不写盘） |
| `doc` | `tynel doc [<file\|dir>...\|--stdlib\|@tynel/<mod>] [--format=markdown\|json] [-o <路径>]` | 生成项目或 17 个内置标准库的 API 文档 |
| `lsp` | `tynel lsp [--root <目录>]` | 启动 stdio JSON-RPC 2.0（LSP 3.17）语言服务器 |
| `test` | `tynel test [<file\|dir>...] [--filter <模式>] [--timeout <时长>] [--fail-fast] [--json]` | 编译并在独立子进程中运行 `*.test.ts` 原生测试 |
| `check` | `tynel check [<file.ts>] [--root <目录>] [--json]` | 类型检查、能力检查与 NIR 验证（不生成机器码） |
| `build` | `tynel build [<file.ts>] -o <路径> [--root <目录>] [--target <平台>] [--debug] [--profile=cpu\|mem]` | 编译生成原生可执行文件与 `<产物>.build.json` 构建记录 |
| `run` | `tynel run [<file.ts>] [--root <目录>] [--target <平台>] [--debug] [--profile=cpu\|mem] [--profile-out <路径>] [-- <参数...>]` | 编译并立即执行本次产物；`--` 后参数透传给被运行程序 |
| `debug` | `tynel debug inspect\|lines\|stack\|dap ...` | 检查 Mach-O / ELF / PE DWARF 信息、还原调用栈或启动 DAP 服务 |
| `profile` | `tynel profile <file.pprof> [--sample <类型>] [--top <N>] [--binary <产物>] [--user-only] [--lines] [--json]` | 纯 Go 解码 `.pprof` 并归因到 Tynel 函数与 `.ts` 源码行 |

## 开发与调试命令

| 命令 | 说明 |
| --- | --- |
| `tynel dump abi\|natives\|stdlib\|targets\|toolchain` | 输出 ABI、Native ABI、标准库、目标矩阵或工具链 JSON 快照 |
| `tynel dump facts\|nir\|graph\|modules\|init <file.ts> [--root <目录>]` | 输出前端事实、NIR、依赖图、模块符号表或初始化计划（JSON） |
| `tynel build-ir <NIR> -o <路径> [--target <平台>]` | 从固定 NIR JSON 回放生成原生产物，不读取 TypeScript 源码 |
| `tynel toolchain [which go\|compile\|link\|asm]` | 检查锁定工具链状态或解析具体工具绝对路径 |

## 跨平台目标矩阵

| 目标 | 分级 | 说明 |
| --- | --- | --- |
| `darwin/arm64` | Tier 1 | 实机编译、运行与全量测试验证 |
| `linux/amd64` | Tier 2 | 纯 Go `CGO_ENABLED=0` ELF 交叉构建与 CI 验证 |
| `linux/arm64` | Tier 2 | 纯 Go `CGO_ENABLED=0` ELF 交叉构建与 CI 验证 |
| `windows/amd64` | Tier 2 | 纯 Go `CGO_ENABLED=0` PE32+ 交叉构建与 CI 验证 |

## 配套 Playground 工具

```bash
./bin/tynel-playground [--addr 127.0.0.1:8765] [--no-open] [--tynel <路径>] [--timeout 60s]
```
