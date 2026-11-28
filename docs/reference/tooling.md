# Tynel 开发者工具链参考

本页集中说明 Stage 6 交付的 Tynel 开发者工具链命令、输入输出契约、架构隔离边界与退出规则。所有工具统一收敛于单个 `tynel` 二进制入口下，沿用[诊断协议](diagnostics.md)的 0–5 退出码分类与[命令行参考](cli.md)的路径基准，不依赖宿主 Node.js、`tsserver`、Prettier 或未声明的宿主 Go 安装。

## 命令总览

| 命令 | 职责 | 核心输入与输出 | 成功退出码 |
| --- | --- | --- | --- |
| `tynel init [目录] [--name <包名>]` | 初始化项目 | 生成 `tynel.json`（schema 1）与 `src/main.ts`；已存在时退出 `4` 不覆写 | `0` |
| `tynel pkg lock\|verify\|list\|cache` | 包依赖与锁文件管理 | 解析 `path` / `archive` 依赖、校验 semver 与 SHA-256、维护 `tynel.lock` 与 `.work/pkg/` | `0` |
| `tynel fmt [<file.ts\|目录>...] [--check] [--diff] [--stdin] [--json]` | 代码格式化 | 规范 2 空格 / LF 排版，带语法二次校验、原子写回与差异门禁 | `0` |
| `tynel doc [<file\|dir>...\|--stdlib\|@tynel/<mod>]` | API 文档生成 | 从 JSDoc、`frontend.Facts` 与 `compiler/stdlib` 输出确定性 Markdown / JSON | `0` |
| `tynel test [<file.ts\|目录>...]` | 原生测试运行器 | 编译 `*.test.ts` 与 `@tynel/test`，隔离进程运行并按用例设超时 | `0` |
| `tynel lsp [--root <目录>]` | LSP 3.17 语言服务器 | 通过 stdio JSON-RPC 提供实时诊断、悬停、跳转、引用、符号、补全、重命名与格式化 | `0`（经 `shutdown`+`exit`） |
| `tynel build` / `run --debug` | 受控调试构建 | 传递 `-gcflags=all=-N -l` 与 `tyneldebug`，保留 DWARF 形参、局部变量与 `.ts` 行号 | `0` |
| `tynel debug inspect\|lines\|stack\|dap` | DWARF 检查与调试 | 解析 Mach-O / ELF / PE 调试段、还原栈地址或启动 stdio DAP 服务 | `0` |
| `tynel build` / `run --profile=cpu\|mem` | 受控性能采样 | 以 `-tags tynelprof` 按需链接 `runtime/prof`，写出标准 `.pprof` 文件 | `0` |
| `tynel profile <file.pprof>` | 性能热点归因 | 纯 Go 解码 `.pprof`，按 `user` / `runtime` / `go-runtime` 归因至 `.ts` 函数与源码行 | `0` |
| `tynel dump targets` | 分级目标矩阵导出 | 输出 Tier 1 与 Tier 2 支持清单及实机可运行标记的 JSON 快照 | `0` |

## 项目清单与包管理（`tynel init`、`tynel pkg`）

`tynel.json` 与 `tynel.lock`（均为 `schemaVersion: 1`）构成 Tynel 原生包与供应链契约，不兼容 npm、`package.json`、`node_modules` 或公网在线注册表：

- **依赖来源**：支持本地路径（`path`）与离线 `.tar.gz` 归档（`archive` + `sha256` 解包至 `.work/pkg/` 内容寻址缓存）；
- **显式导出边界**：被依赖包必须在 `exports` 中显式映射导出路径（如 `"."` 或 `"./math"`），拒绝越出包根的 `../`、符号链接逃逸、依赖环与版本约束冲突；
- **构建身份接入**：项目锁定后生成的 `lockSha256` 以及外部包的逻辑路径（如 `pkg/<name>@<version>/<rel>.ts`）一并进入 `build.Identity` schema v4，既保证目录搬移后的确定性复现，又能在构建启动前核验磁盘文件哈希。

```zsh
# 初始化项目并生成/核验供应链锁文件。
./bin/tynel init demo-app
./bin/tynel pkg lock --root demo-app
./bin/tynel pkg verify --root demo-app
./bin/tynel pkg list --root demo-app --json
```

## 代码格式化器（`tynel fmt`）

`tynel fmt` 由 `bridge/tsgo/_adapter/format.go` 提供的 AST 增量编辑引擎与 `compiler/format` 驱动，遵循单次前端进程批量处理，不改动有语法错误的源文件：

- **格式化规范**：2 空格缩进、LF 换行、移除 BOM、规范空行并保留用户注释与模板/普通字符串内容；
- **安全门禁**：每份输入经过语法检查后先在内存格式化、再做二次语法自检与同目录原子临时文件替换；出现任意语法错误即整批退出 `1` 且零磁盘改写；
- **门禁模式**：支持 `--check`（发现未规范文件退出 `1`）、`--diff`（纯 Go LCS 统一差异输出）、`--stdin` 与 `--json`。

```zsh
# CI 门禁检查格式差异并在通过后原地格式化。
./bin/tynel fmt --check --diff src/
./bin/tynel fmt src/
```

## 原生测试运行器（`tynel test` 与 `@tynel/test`）

`tynel test` 在真实原生编译与子进程隔离执行下验证用户测试，不使用解释器或模拟器：

- **测试发现**：递归扫描目标路径下的 `*.test.ts`，识别全部导出无参 `void` 函数 `export function test*(): void`；
- **断言标准库**：通过 `@tynel/test` 提供 `assert`、`assertTrue`、`assertFalse`、`assertEqualNumber`、`assertEqualString`、`assertEqualBool`、`assertNotEqualNumber`、`assertNotEqualString`、`assertApprox` 与 `fail`；断言失败时以专用退出码 `7` 终止当前测试子进程而不干扰同批其余用例；
- **按身份缓存与超时隔离**：每个测试文件按 `build.Identity` v4 缓存在 `.work/test-cache/` 并仅单次编译，逐用例通过独立子进程执行（默认超时 `--timeout 30s`），支持 `--filter`、`--fail-fast` 与 `--json`。

```zsh
# 按名称过滤并以机器可读 JSON 输出原生测试报告。
./bin/tynel test --root demo-app --filter math --json
```

## 文档生成器（`tynel doc`）

`tynel doc` 从前端导出事实（`frontend.Facts`）、源码 `/** ... */` JSDoc 与内置标准库契约合成确定性 Markdown 与 JSON 文档，严格屏蔽未导出私有符号及 `*.test.ts`：

- **用户项目模式**：支持显式文件/目录或在 `tynel.json` 项目下无参运行，解析 `@module`、`@param`、`@returns`、`@example` 与 `@deprecated` 标签，并在存在语法或类型错误时退出 `1`（若指定 `-o` 则绝不写出残缺文件）；
- **标准库模式**：`tynel doc --stdlib` 与 `tynel doc @tynel/<mod>` 直接从 `compiler/stdlib` 与 `compiler/natives` 生成全部 9 个模块或单个模块的导出签名、Native ABI 副作用标签（`pure`/`io`/`process`/`alloc`/`read`/`mutate`/`clock`）及多目标平台声明。

```zsh
# 导出全部内置标准库 JSON 文档与用户项目 Markdown 文档。
./bin/tynel doc --stdlib --format=json -o out/stdlib.json
./bin/tynel doc --root demo-app -o out/api.md
```

## 语言服务器（`tynel lsp`）

`tynel lsp` 通过 stdio `Content-Length` JSON-RPC 2.0 协议实现 LSP 3.17 子集，并在架构上守住 `typescript-go` 不越出 `bridge/tsgo` 的隔离线：

- **常驻会话架构**：`internal/lsp` 与 `internal/host.Session` 通过 NDJSON 管道驱动 `bridge/tsgo/consumer -serve` 常驻子进程，合并 TypeScript 诊断、原生能力检查与跨模块诊断，并在子进程意外退出时自动重建会话与内存缓冲区重放；
- **UTF-8 / UTF-16 双向坐标**：`internal/lsp` 集中处理编辑器的 UTF-16 code unit 行列号与后端 UTF-8 字节偏移的双向换算；
- **核心能力**：`textDocument/didOpen|didChange|didSave|didClose`、实时 `publishDiagnostics`、`hover`、`definition`（含跨项目文件与 `@acme/*` 本地包导出文件）、`references`、`documentSymbol`、`completion`（含 `@tynel/*` 导入）、`prepareRename`/`rename`（拒绝重命名 `@tynel/*` 标准库与关键字），以及复用 `compiler/format` 的 `formatting`。

## 受控调试与性能分析（`--debug`、`--profile`、`tynel debug`、`tynel profile`）

整个调试与采样体系严格遵守 [ADR 0004](../decisions/0004-go-toolchain-fork-boundary.md) 零上游 Go `src/runtime` 补丁与默认构建零开销原则：

- **受控构建模式**：
  - 默认构建关闭优化禁止标签与采样子系统，产物不含 `runtime/pprof` 或 `runtime/prof` 符号，保持原有 Mach-O 动态库白名单；
  - `--debug` 传入 `-gcflags=all=-N -l` 与 `-tags tyneldebug`，并在 Go Fork `types.go` / `inject.go` 中保留具名 `.ts` 形参与源码声明行号，配置字段 `debug: true` 独立进入 `build.Identity` v4；
  - `--profile=cpu|mem` 传入 `-tags "tynelprof tynelprof_cpu|mem"`，条件链接隔离包 `runtime/prof` 与 `bridge/go/support/prof_{cpu,mem}.go`，在程序正常返回、触发状态 `6` 数据错误或调用 `@tynel/process` `exit()` 前通过 `tynelrt.RunExitHooks()` 刷盘 `.pprof`；`run --profile-out <路径>` 透传 `TYNEL_PROFILE_OUT`。
- **检查、栈还原与分析工具**：
  - `tynel debug inspect <产物> [--all] [--require-debug] [--json]`：校验 Mach-O / ELF / PE 头、DWARF 行号段、`.ts` 源文件、函数与形参/局部变量；
  - `tynel debug lines <产物> [--file <路径>] [--all] [--json]`：输出原生机器指令地址与 `.ts` 行列映射；
  - `tynel debug stack <产物> [<pc|symbol+off>...] [--input <文件>] [--base <hex>] [--json]`：基于符号表与 DWARF 还原偏移后的崩溃栈地址；
  - `tynel debug dap [--debugger <路径>]`：面向编辑器的 stdio Debug Adapter Protocol 最小适配器；
  - `tynel profile <file.pprof> [--sample <类型>] [--top <N>] [--binary <产物>] [--user-only] [--lines] [--json]`：无外部依赖纯 Go 解码 gzip/protobuf `.pprof` 文件，计算 `flat` / `cum` 占比并区分 `user`、`runtime` 与 `go-runtime`。

## 明确非目标

以下能力明确不在 Stage 6 工具链契约之内：

- npm、`package.json`、`node_modules`、Yarn/pnpm 工作区、公网包注册表或发布鉴权；
- VS Code / IntelliJ 独立插件安装包或打包商店分发（仅交付标准 stdio `tynel lsp` 与 `tynel debug dap` 服务端）；
- 上游 Go `src/runtime`、`cmd/link`、`cmd/asm` 补丁，或引入 Node.js / Prettier / ESLint 等未声明外部运行时。
