# CLI 与开发者工具链

Tynel 将日常开发所需的全部环节收敛到单一 `tynel` 可执行文件中，无需拼装多个第三方工具。

## 常用开发工作流

### 项目与依赖管理

```bash
# 初始化项目（生成 tynel.json 与 src/main.ts）
tynel init my-app --name my_app

# 生成或校验供应链锁文件 tynel.lock
tynel pkg lock
tynel pkg verify
tynel pkg list
```

### 格式化与静态检查

```bash
# 格式化当前项目全部 .ts 文件
tynel fmt

# CI 门禁模式：仅检查并输出 Unified Diff
tynel fmt --check --diff

# 静态类型检查 + 原生能力门禁 + NIR 验证
tynel check src/main.ts
tynel check --json src/main.ts
```

### 编译、运行与交叉构建

```bash
# 编译并立即执行，使用 -- 向程序透传命令行参数
tynel run src/main.ts -- --port 8080

# 生成原生可执行文件与构建记录（app.build.json）
tynel build src/main.ts -o out/app

# 纯 Go 交叉编译 Tier 2 目标平台
tynel build src/main.ts -o out/app-linux --target linux/amd64
tynel build src/main.ts -o out/app-win.exe --target windows/amd64
```

### 原生测试与文档生成

```bash
# 发现并独立子进程运行 *.test.ts 原生测试
tynel test
tynel test --filter math --timeout 5s --json

# 生成全部 17 个内置标准库或当前项目的 API 文档
tynel doc --stdlib -o docs/stdlib.md
tynel doc src/ --format=markdown
```

### IDE 语言服务（LSP）

```bash
# 启动 stdio JSON-RPC 2.0（LSP 3.17）服务器
tynel lsp --root .
```

支持未保存缓冲区实时诊断、悬停提示（hover）、跳转定义（definition）、引用查找（references）、文档符号、补全、安全重命名以及与 `tynel fmt` 一致的格式化。

### 调试与性能分析

```bash
# 调试构建（保留完整 DWARF、禁用内联）
tynel build src/main.ts -o out/app-debug --debug
tynel debug inspect out/app-debug
tynel debug lines out/app-debug

# CPU / 内存采样构建与热点归因（默认构建零采样开销）
tynel run src/main.ts --profile=cpu --profile-out out/cpu.pprof
tynel profile out/cpu.pprof --binary .work/run/app --user-only --lines
```

完整参数与退出码说明见 [命令行 API 参考](/reference/cli)。
