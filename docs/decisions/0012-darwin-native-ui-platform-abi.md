# ADR 0012：darwin/arm64 原生 Metal/AppKit 底座与图形 Native ABI 架构决策

- 状态：**草案（2026-12-11，Phase 0 启动）**
- 里程碑：Stage 27 — Native UI Platform & Framework
- 关联：[ADR 0004](0004-go-toolchain-fork-boundary.md)、[ADR 0011](0011-stage-24-language-and-abi-stabilization.md)、[Stage 27 开发计划](../plans/stage-27-darwin-native-ui.md)

## 1. 背景

Tynel 已在 Stage 24–26 冻结核心语言语义、`tynel-nir/7` 与 `tynel-runtime-abi/4`，并在 `darwin/arm64`（Tier 1）建立了基于 Go Fork（`CGO_ENABLED=0`）的生产原生后端。为了支持在 Tynel 中构建对标 **MyGo** 与 **GPUI** 的高性能自绘桌面 UI 框架，语言运行时需要具备原生窗口、事件循环、GPU 渲染与系统文本排版能力，但同时不得违背 [LANGUAGE.md](../../LANGUAGE.md) 的核心红线：

1. 不向用户源码暴露 Go 语法、Go 内部类型或任意 Go 包；
2. 不引入 `cgo` 破坏纯 Go 交叉编译与工具链隔离；
3. 不破坏已冻结的 `tynel-nir/7` 与 `tynel-runtime-abi/4`；
4. 不导致未导入 UI 模块的 CLI 程序体积膨胀或初始化图形子系统。

## 2. 选项

### 选项 A：开放通用 FFI / 原始指针，让用户代码直接调用系统 C/ObjC 库
- 优点：语言运行时改动小。
- 缺点：直接违背 Tynel「不引入通用 C 原始指针」的静态安全宪章，且 macOS AppKit 主线程模型与 ObjC 内存管理极难在无指针语言层安全表达。

### 选项 B：在 Go Fork 运行时内采用 cgo 链接 Objective-C / Metal
- 优点：可直接写 `.m` 桥接代码。
- 缺点：破坏 `CGO_ENABLED=0` 承诺与 `tynel-toolchain/1` 隔离构建契约，丧失跨平台纯 Go 交叉编译能力。

### 选项 C（采纳）：扩展受控 `@tynel/*` 平台/图形 Native ABI + 零 cgo ARM64 FFI + 批处理 Display List
- 在 `runtime/` 内部实现零 cgo 的 `darwin/arm64` 动态调用层（`dlopen` + ARM64 trampoline + 固定回调池），封装 AppKit / CoreAnimation / Metal / CoreText。
- 对外仅暴露 `@tynel/app`、`@tynel/gfx`、`@tynel/text` 三个受控标准库模块及 `@tynel/bytes` 的二进制打包扩展，全部通过 `tynel-native-abi/1` 与 `governance_audit_test.go` 审计。
- 上层 UI 框架（响应式 Signals、Flexbox 布局、组件树、HitTest）全部用纯 Tynel 实现，每帧将 Display List 写入复用 `@tynel/bytes` 缓冲后一次性提交给 Metal 渲染器，消除逐图元跨 ABI 调用开销。

## 3. 决策

1. **冻结边界不变**：本阶段不升级 `tynel-nir/7`，不修改 `tynel-runtime-abi/4` 既有内存布局，所有新增能力均以向后兼容的 Native ABI 原语与受控 `@tynel/*` 模块形式接入。
2. **Phase 0 先行扩展 `@tynel/bytes`**：新增 `bytesWriteF32LE`、`bytesReadF32LE`、`bytesWriteU16LE`、`bytesReadU16LE`、`bytesEnsureCapacity`、`bytesReset` 六项原语，并同步对齐 `gofork` 与 `c99` 双后端，为 Display List 零分配编码提供基石。
3. **主线程锁定按需生效**：为 `runtime/tynelrt` 提供 `LockMainThread()` / `IsMainThread()` 内部基础原语；后续 `@tynel/app` 接入时仅在导入该模块的程序中绑定主 OS 线程，普通 CLI 程序零开销。
4. **平台分层与 C99 边界**：`darwin/arm64` 为首发 Tier 1 图形平台；Linux/Windows 同步提供 `unsupported` 与无头 `fake` 实现保证全平台编译与单测通过；C99 后端对 `@tynel/bytes` 保持 100% 对齐，对后续图形模块原语在构建前显式拒绝。

## 4. 后果与门禁

- 每次新增 Native ABI 原语必须同步更新 `compiler/natives`、`compiler/stdlib`、快照 `testdata`、`bridge/go/support`、`toolchain/go/overlay`、C99 后端（适用项）与 `docs/release-manifest.json`。
- 所有新增 `@tynel/*` `.d.ts` 声明必须通过 `TestS143StdlibStabilityAndZeroGoLeakage` 零 Go 泄漏审计。
- 图形与窗口模块合入后，CI 增加 `TestSettledWindowSleeps`、无头 `fake` 平台单测与 CLI 体积零回归检查。

## 5. 复评条件

- 当扩展至 Windows（D3D11/Win32）或 Linux（Vulkan/GTK 4）图形后端时，按同一 `runtime/platform` 契约增补对应 ADR；
- 若后续 UI 框架需要原生自定义 Shader（类 Kage/WGSL）或 WebView 混合模式（`@tynel/webview`），单独立项 RFC 评审。
