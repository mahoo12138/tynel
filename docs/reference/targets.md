# Tynel 分层跨平台目标支持参考

本页记录 Stage 6 S6.7 建立的分级跨平台支持契约（[ADR 0005](../decisions/0005-developer-tooling-and-package-boundary.md)）、`tynel dump targets` 机器可读清单、全量 `runtime/...` 包跨平台审计结论以及 Tier 2 目标与宿主实机运行的明确边界。

## 两级目标平台矩阵

单一真相源由零依赖叶包 `compiler/natives` 与锁文件 `tools/toolchain/go.lock.json` 共同维护，CLI 通过 `tynel dump targets` 对外暴露确定性 JSON：

| 目标 | 分级 | 验证状态 | 可执行格式 | `cgoEnabled` | `tynel build` / `build-ir` | `tynel run` | 实机运行范围说明 |
| --- | --- | --- | --- | --- | --- | --- | --- |
| `darwin/arm64` | Tier 1 | `compile-and-run-verified` | Mach-O (`arm64`) | `"0"` | 支持 | 支持 | 主开发与实机运行验证平台；仅链接 `libSystem` 与 `libresolv` |
| `linux/arm64` | Tier 2 | `cross-compile-verified` | ELF64 (`EM_AARCH64`) | `"0"` | 支持 | 拒绝（退出 `3`） | 已验证纯 Go 交叉编译、ELF 头、零 `DT_NEEDED` 与 DWARF；尚未在 Linux ARM64 真机实测 |
| `linux/amd64` | Tier 2 | `cross-compile-verified` | ELF64 (`EM_X86_64`) | `"0"` | 支持 | 拒绝（退出 `3`） | 已验证纯 Go 交叉编译、ELF 头、零 `DT_NEEDED` 与 DWARF；尚未在 Linux x86_64 真机实测 |
| `windows/amd64` | Tier 2 | `cross-compile-verified` | PE32+ (`AMD64`) | `"0"` | 支持 | 拒绝（退出 `3`） | 已验证纯 Go 交叉编译、PE32+ 头与 DWARF；尚未在 Windows x86_64 真机实测 |

规则与防伪约束：

- 请求 `darwin/arm64` 以外的已登记 Tier 2 目标执行 `tynel build --target=<t>` 或 `tynel build-ir --target=<t>` 时，`internal/build` 将真实目标纳入 `build.Identity` v4（区分 `identity.hash`、`identity.artifactSha256`、`tools.buildTag` 与 `toolchain.target`），由 `internal/backend/gofork` 仅切换受控编译环境中的 `GOOS`/`GOARCH`（宿主 `go`/`compile`/`link`/`asm`/`toolexec` 工具保持在 `darwin/arm64` 执行）并强制 `CGO_ENABLED=0`；
- 请求 `tynel run --target=<非本机 Tier 2>` 明确以 `diagnostic.Capability` / `target.not-host-runnable` 退出 `3`，提示改用 `tynel build --target=<t>`；
- 请求未登记目标（例如 `freebsd/amd64` 或任意未知平台）一律在前端或后端启动前以 `diagnostic.Capability` / `target.unsupported` 退出 `3`；
- 在未实际接入对应目标操作系统硬件或 CI 运行器前，锁文件与代码禁止将任何 Tier 2 目标标记为 `hostRunnable: true` 或 `compile-and-run-verified`。

```zsh
# 导出分级跨平台目标契约清单（JSON）。
./bin/tynel dump targets

# 同一源码生成四个目标的原生二进制。
./bin/tynel build examples/stdlib/main.ts --root examples/stdlib --target=darwin/arm64 -o out/stdlib-darwin-arm64
./bin/tynel build examples/stdlib/main.ts --root examples/stdlib --target=linux/arm64 -o out/stdlib-linux-arm64
./bin/tynel build examples/stdlib/main.ts --root examples/stdlib --target=linux/amd64 -o out/stdlib-linux-amd64
./bin/tynel build examples/stdlib/main.ts --root examples/stdlib --target=windows/amd64 -o out/stdlib-windows-amd64.exe
```

## 分层 `runtime/...` 跨平台审计清单

仓库内全部 11 个 `runtime/...` 包均在隔离 Go 1.27.3 SDK、`CGO_ENABLED=0` 下针对 `darwin/arm64`、`linux/arm64`、`linux/amd64`、`windows/amd64` 四个目标验证零错误编译通过：

| 运行时包 | 对应模块 / 角色 | 跨平台实现方式 | 已知平台边界与差异 |
| --- | --- | --- | --- |
| `runtime/tynelrt` | 核心适配层（UTF-16、格式化、退出 `6`） | 100% 纯 Go，零 OS `syscall` 导入 | 所有四目标行为一致 |
| `runtime/math` | `@tynel/math` | 100% 纯 Go `math` 包与 binary64 语义补齐 | 所有四目标遵循 IEEE 754 binary64 |
| `runtime/text` | `@tynel/text` | 100% 纯 Go UTF-16 `[]uint16` 操作 | 所有四目标一致，包括代理对与空白码点 |
| `runtime/collections` | `@tynel/collections` | 纯 Go 值与范围检查原语 | 所有四目标一致 |
| `runtime/path` | `@tynel/path` | 有意维持纯词法 POSIX 路径语义 | `windows/amd64` 上同样按 `"/"` 与 `":"`（POSIX `SEP`/`DELIMITER`）词法处理，不转换为 Windows 反斜杠 `\` 或盘符模型 |
| `runtime/fs` | `@tynel/fs` | 错误分类拆分为 `errno_unix.go`（`//go:build unix`）、`errno_windows.go`（`//go:build windows` + 纯 Go `classifyWindowsErrno`）与 `errno_other.go` | Windows 下将常见 Win32 `errno`（如 `2/3` → `ENOENT`、`5/32` → `EACCES`、`80/183` → `EEXIST`、`145` → `ENOTEMPTY`、`267` → `ENOTDIR`、`87/123/161` → `EINVAL`）映射为与 POSIX 对齐的稳定 `code`；文件权限模型与文件占用锁语义随宿主文件系统变化 |
| `runtime/io` | `@tynel/io` | 纯 Go `os.Stdout`/`os.Stderr` 写入与换行 | 行尾输出保持统一 `\n`（LF） |
| `runtime/process` | `@tynel/process` | 纯 Go `os.Args` 与 `os.Exit` 包装 | 所有四目标退出码范围约束 `[0, 255]`（越限退出 `6`） |
| `runtime/time` | `@tynel/time` | 纯 Go `time` 单调时钟与公历 UTC 算法 | `windows/amd64` 的 `sleepMs` 与墙上时钟粒度受操作系统定时器分辨率影响 |
| `runtime/testrt` | `@tynel/test` | 纯 Go 断言与退出码 `7` 钩子 | 与 `tynel test` 当前仅在宿主运行 |
| `runtime/prof` | 按需 `--profile` | 仅在 `-tags tynelprof` 编译时通过 `runtime/pprof` 激活 | 默认构建零引入；采样行为随 Go 目标平台运行时而异 |

## 升级 Tier 2 至 Tier 1 的复评门槛

将 `linux/arm64`、`linux/amd64` 或 `windows/amd64` 从 Tier 2 提升为 Tier 1（`compile-and-run-verified`）前，必须先补充以下实证记录：

1. 在对应目标系统真实硬件或受控 CI 环境中执行同一套原生语言与全 9 模块标准库回归测试，确认输出、退出码 `6`/`7`、GC 压力行为与 `@tynel/fs` Win32/Linux 错误分类与规格一致；
2. 验证未安装宿主机 Go 或 Node.js 时生成二进制可脱离编译器独立启动，并记录该平台下的动态链接库清单（例如 Linux ELF 无外库或 Windows 系统基础 DLL）；
3. 更新 `tools/toolchain/go.lock.json` 与 `compiler/natives/targets.go`，并提交带实际验证日期的新验收报告。
