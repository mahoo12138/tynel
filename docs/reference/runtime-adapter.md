# Tynel Runtime 适配契约

本页说明 Tynel 如何在不修改上游 Go `src/runtime` 的前提下，将语言值模型（[Runtime ABI v1](runtime-abi.md)）与 8 个内置 `@tynel/*` 标准库模块建立在 Go 运行时之上，并规定包分层、GC 可见性、错误隔离、栈增长与动态库白名单边界。

## 分层包结构

Tynel Runtime 拆分为三层，所有业务逻辑均驻留在可直接执行 `go test` 的常规 Go 包中：

| 层级 | 目录与包名 | 构建标签 | 职责 |
| --- | --- | --- | --- |
| 极薄入口壳 | `bridge/go/support/support.go`（`package main`） | `//go:build tynelapp` | 声明 `type tynelString = tynelrt.String` 与 103 条单行转发函数，供 `cmd/compile/internal/tynel` 在 `LocalPkg` 查找符号 |
| 核心适配层 | `runtime/tynelrt`（`package tynelrt`） | 无 | `String`（UTF-16 布局）、binary64 格式化与受限输出、`ExitData = 6`、`DataError`、数组/集合/联合边界检查与单测钩子 |
| 原生域支持层 | `runtime/{math,text,io,process,collections,path,fs,time}` | 无 | 分别承载 8 个 `@tynel/*` 模块的运行时实现与独立单元测试 |

依赖方向由 [arch_test.go](../../internal/archtest/arch_test.go) 的 `TestRuntimePackagesStayIsolated` 与 `TestNoUpstreamRuntimePatches` 静态守卫：

- `runtime/...` 任意包只能依赖 Go 标准库与 `runtime/tynelrt`，不得反向导入 `compiler/...`、`internal/...`、`cmd/...`、`tools/...`、`typescript-go` 或 Go 编译器内部包；
- `runtime/tynelrt` 不得反向依赖任何 `runtime/<domain>` 子包；
- 按 [ADR 0004](../decisions/0004-go-toolchain-fork-boundary.md)，`toolchain/go/patches/manifest.json` 在没有新 ADR 批准前保持零 `src/runtime` 补丁。

## GC 可见性与写屏障

Tynel 复用 Go 的并发三色标记清除 GC，所有含指针的运行时值均通过标准 Go 类型表达，从而自动参与 Go 的 GC 指针位图与写屏障，无需自建阴影栈或手工注册根集合：

- **`tynelrt.String`**：结构体 `{ data *uint16; length int32 }`，`data` 是常规 Go 指针，切片副本（`CopyUnits` / `CopyRange`）独立分配且不暴露可变底层数组；
- **对象 / 元组 / 可空联合**：映射为具名字段的 `*struct{...}`，指针字段位置对 Go 编译器与 GC 完全透明；
- **数组与 `List<T>`**：数组映射为 `[]T`，`List<T>` 映射为 `*struct{ items []T }`；`listPop` 与 `listClear` 在缩减切片长度前经 Go IR `OCLEAR` 清零释放槽位，防止旧元素指针滞留底层数组而阻碍回收。

## 三层错误与故障隔离边界

| 类别 | 触发来源 | 进程退出状态 | 标准错误与行为契约 |
| --- | --- | ---: | --- |
| 受控运行时数据错误 | 数组越界/非整数索引、联合标签不符、`text.repeat` 非法次数、`process.argAt`/`exit` 越界、`collections` 非法容量/索引/空弹出、`time.sleepMs` 非法值 | `6`（`tynelrt.ExitData`） | 写出单行 `tynel: 数据错误：<原因>\n` 后立即 `os.Exit(6)`；不触发 Go panic、不打印 `goroutine` 栈追踪 |
| 显式失败结果值 | `@tynel/fs`（`ENOENT`/`EISDIR`/`EINVAL`/`EFBIG` 等）、`@tynel/time` 历法/RFC 3339 越界与格式错误 | 不终止进程 | 返回 `ok: false`、错误码/说明与非空安全零值结构体 |
| 非预期运行时故障 | 无限递归栈溢出、OOM 或编译器缺陷导致的底层运行时致命故障 | 非 `0` 且非 `6`（Go 默认 `2`） | 保留 Go runtime 致命诊断，不吞没为 `0`，也不伪装成退出 `6` 的数据错误 |

在 `go test ./runtime/...` 单测中，`tynelrt.CatchDataError` 仅拦截 `DataError` 内部哨兵并原样重抛任何普通 Go panic，确保单测不会掩盖真实空指针或越界缺陷。

## 栈增长、信号与动态库白名单

- **栈增长**：用户函数直接编译为 Go 函数，天然支持 Go 运行时的动态连续栈扩容（实测递归 `sum(20000)` 正常完成），不受 2 KiB 初始栈限制；无界无限递归触发 Go 运行时栈上限保护并按非 `6` 状态中止；
- **信号与退出**：Tynel 运行时层不安装自定义信号处理器，沿用操作系统与 Go 运行时默认信号行为；显式退出仅由 `@tynel/process.exit(0..255)` 与 `tynelrt.DataError`（退出 `6`）触发；
- **零 cgo 与 Mach-O 白名单**：`internal/build` 强制 `CGO_ENABLED=0` 与 `GOTOOLCHAIN=local`，`darwin/arm64` 原生产物经 `otool -L` 仅允许链接 `/usr/lib/libSystem.B.dylib` 与 `/usr/lib/libresolv.9.dylib`，无第三方或开发机动态库依赖。

## 构建身份、发行与体积基线

- `internal/build` 的 `SupportSHA256` 同时覆盖 `bridge/go/support` 与 `runtime/` 下全部非测试 `.go` 源码（跳过 `*_test.go`），确保编辑任何运行时生产代码都会刷新 `Identity.ArtifactSHA256` 与构建标签，而修改单测文件不扰动产物哈希；
- `tools/release` 将 `runtime/` 下全部 11 个非测试源码文件随包分发，`internal/release.RequiredFiles` 强制登记 `runtime/tynelrt/{string,format,error}.go`，篡改即报 `release.mismatch`（退出 `4`）；
- S5.4 拆分前后实测二进制体积对比（`darwin/arm64`，2026-11-24）：

| 示例程序 | 拆分前（单体 `support.go`） | 拆分后（分层 `runtime/...`） | 变化 |
| --- | ---: | ---: | ---: |
| `examples/add.ts` | `2,430,146` 字节 | `2,430,658` 字节 | `+512` 字节（`+0.02%`） |
| `examples/stdlib/main.ts` | `2,655,490` 字节 | `2,658,082` 字节 | `+2,592` 字节（`+0.10%`） |
