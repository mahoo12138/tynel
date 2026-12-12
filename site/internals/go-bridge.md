# Go Fork 与 Runtime ABI v4

Tynel 生产后端依托修改版 Go 工具链（`tynel-toolchain/1`，上游 `go1.27.3`），将 NIR 直接注入 Go 编译器后端 IR，由 Go 原生完成指令选择、寄存器分配、优化与链接，同时保持 **零 `src/runtime` 上游补丁**。

## 最小侵入的 Go Fork 边界

- **极小上游补丁**：`toolchain/go/patches/0001-gc-tynel-inject.patch` 仅在 Go 编译器 `gc/main.go` 中增加 1 行 import 与 1 行 `tynel.Inject(typecheck.Target)` 调用，所有补丁由 `toolchain/go/patches/manifest.json` 与 `tools/toolchain/go.lock.json` 哈希锁定。
- **模块化内部包**：全部 NIR 消费与 Go IR 构造逻辑集中在 `toolchain/go/overlay/cmd/compile/internal/tynel/`（`goir_adapter.go`、`inject.go`、`nir.go`、`types.go`、`pos.go`、`natives.go`、`collections.go`、`lower.go`），并通过 `internal/archtest` 静态守卫确保所有 Go 内部 API 访问隔离在 `goir_adapter.go` 内。
- **精准源码位置映射**：`pos.go` 将 NIR `Pos` 映射为 Go `src.XPos` 并自动剥离宿主绝对路径前缀，使 `go tool objdump`、`tynel debug` 与 `tynel profile` 直接回溯到真实的 `.ts` 相对路径与行列号。
- **双构筑模式**：支持基于锁定 SDK 的快速 `overlay` 构筑模式，以及经 `src/make.bash` 从全源码自举的 `source-bootstrap` 模式（可随时一键回滚），均通过编译型工具包装器 `cmd/tynel-toolexec` 严格执行工具白名单。

## Runtime ABI v4 与零 `src/runtime` 补丁

Tynel Runtime 适配层拆分在 `runtime/` 下（全部为可直接 `go test` 的独立 Go 包，经极薄入口 `bridge/go/support/support.go` 链接）：

- **`runtime/tynelrt`**：UTF-16 `String`、binary64 格式化、退出码 `6` 无 panic 栈的 `DataError`、一等类元数据（`TynelClassMeta` / `TynelConstructor`）与 GC 可见指针布局。
- **域支持包**：覆盖 `math`、`text`、`io`、`process`、`collections`、`path`、`fs`（Win32/POSIX 双实现）、`time`、`net`、`regex`、`json`、`bytes`、`encoding`、`crypto`、`async`、`sync`、`test` 等全部 17 个标准库模块。
- **确定性布局快照**：`tynel dump abi` 与 `tynel dump natives` 输出完整的 ABI 与 333 项 Native ABI 黄金契约，并写入 `*.build.json` 与发行清单 `release.json` 参与防篡改校验。
