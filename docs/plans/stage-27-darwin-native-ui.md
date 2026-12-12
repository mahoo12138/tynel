# Stage 27 开发计划：darwin/arm64 原生 Metal/AppKit 底座与 MyGo/GPUI 风格 UI 框架

> 状态：Phase 0–5 全部完成并通过验收（2026-12-12）  
> 关联 ADR：[ADR 0012：darwin/arm64 原生 UI 平台与图形 Native ABI 架构决策](../decisions/0012-darwin-native-ui-platform-abi.md)  
> 适用基线：`tynel 0.1.0`（NIR Schema 7 / `tynel-nir/7` / `tynel-runtime-abi/4` / `tynel-toolchain/1`）  
> 目标平台：`darwin/arm64`（Tier 1 首发，其余平台提供 `unsupported` / `fake` 编译桩）

---

## 1. 目标与核心对标指标

在严格遵守 [LANGUAGE.md](../../LANGUAGE.md)（零 Go 内部类型泄漏、冻结 NIR Schema 7 与 Runtime ABI v4、零 `any`/`as` 类型逃逸）的前提下，为 Tynel 扩展一套面向 `darwin/arm64` 的原生 Metal/AppKit 自绘底座，并基于其构建纯 Tynel 的现代桌面 UI 框架。

核心工程指标完全对标 **MyGo（含 MyGo 1.0 细粒度 Signals 架构）** 与 **GPUI**：

| 维度 | 对标目标 | 验收门禁 |
| --- | --- | --- |
| 零 cgo 构建 | `CGO_ENABLED=0` 纯 Go Fork 编译，不修改 `src/runtime` | `go build` 全程 `CGO_ENABLED=0`，无 `import "C"` |
| 零轮询与休眠 | 静止窗口暂停 `CADisplayLink`，无后台轮询定时器 | `TestSettledWindowSleeps`：空闲 CPU < `0.05%` |
| 低内存与小体积 | 原生自绘不启动 WebView 进程；CLI 程序按需链接零膨胀 | 小窗口空闲物理内存 < `50 MB`；未导入 UI 的 CLI 体积零变化 |
| 渲染与响应式性能 | GPUI 实例化批处理 + MyGo 1.0 Views Run Once / Signals | 10 万行虚拟列表滚动 < `1 ms`/帧，120Hz 稳跑，Resize 零闪烁 |
| 治理与合规 | 全仓零 Go 泄漏、Native ABI / Release Manifest / Grammar Inventory 一致 | `governance_audit_test.go`、`release-manifest --check`、`grammar-inventory --check` 全绿 |

---

## 2. 四层分层架构

```text
用户应用代码 (.ts)
      │  GPUI 风格链式 Builder + SolidJS / MyGo 1.0 风格 Signals (Views Run Once)
      ▼
Tynel UI 框架核心 (纯 Tynel 包)
  ├── 响应式图 (Signal / Memo / Effect / Batch)
  ├── Flexbox 布局引擎 (Taffy/Yoga 算法 + 脏子树缓存)
  ├── 事件分发 / HitTest / Focus 树 / 虚拟列表 / 基础组件
  └── Scene 编码器 → 将一帧图元打包进 @tynel/bytes 紧凑缓冲
      │  每帧单次跨边界提交 (避免逐图元 Native ABI 开销)
      ▼
受控标准库契约 (@tynel/app, @tynel/gfx, @tynel/text, 扩展 @tynel/bytes)
      │  tynel-native-abi/1 (零 Go 类型泄漏)
      ▼
Go Fork 运行时平台层 (runtime/platform/darwin, runtime/gfx/metal, runtime/text/coretext)
  └── 零 cgo (CGO_ENABLED=0): ARM64 trampoline + dlopen → ObjC / AppKit / Metal / CoreText
```

---

## 3. 分阶段实施路线图

### Phase 0：ADR 冻结与前置基础（已完成）

**目标**：在不解冻 NIR Schema 7 与 Runtime ABI v4 的前提下，补齐高频二进制图元打包原语与主 OS 线程锁定基础。

- [x] 落盘 Stage 27 开发计划与 [ADR 0012](../decisions/0012-darwin-native-ui-platform-abi.md)
- [x] 扩展 `@tynel/bytes`（双后端对齐：`gofork` + `c99`）：
  - `bytesWriteF32LE(b, offset, value)` / `bytesReadF32LE(b, offset)`（IEEE 754 binary32 编解码）
  - `bytesWriteU16LE(b, offset, value)` / `bytesReadU16LE(b, offset)`
  - `bytesEnsureCapacity(b, capacity)`（原地确保容量并按需扩容，保留已有字节）
  - `bytesReset(b)`（原地将长度清零但保留底层容量，供每帧零分配复用 Display List 缓冲）
- [x] 补齐主 OS 线程锁定支持：
  - 在 `runtime/tynelrt` 提供 `LockMainThread()` / `MainThreadLocked()` / `RegisterMainThreadChecker()` / `IsMainThread()` 内部基础原语（供后续 `@tynel/app` 按需调用，普通 CLI 程序零额外开销）。
- [x] 更新 Native ABI / Stdlib 快照、`bridge/go/support/support.go`、`toolchain/go/overlay/cmd/compile/internal/tynel/natives.go`、C99 后端支持与 `docs/release-manifest.json`，重编 GoFork 工具链并通过全量单元测试与双后端端到端差分验证。

---

### Phase 1：零 cgo macOS 平台底座与窗口系统（`@tynel/app`）（已完成）

**目标**：在 `darwin/arm64` 上零 cgo 跑通原生 AppKit 窗口、事件循环、主线程队列与静止休眠。

- [x] **零 cgo ARM64 FFI 层（`runtime/platform/darwin/ffi`）**
  - `dlopen` / `dlsym` 懒加载 `AppKit`、`Foundation`、`QuartzCore`、`CoreGraphics`、`CoreText`、`Metal`（CLI 程序零框架静态链接）。
  - 整数/指针快速调用路径 + ARM64 HFA 浮点/结构体（`CGPoint`/`CGSize`/`CGRect`）调用路径。
  - 固定 64 槽 C-to-Go 回调池（零 RWX/JIT，通过静态 `fakecgo` 钩子兼容 `CGO_ENABLED=0` Go 1.27 运行时）。
- [x] **Objective-C Runtime 封装（`runtime/platform/darwin/objc`）**
  - `objc_msgSend` 与 selector/class 缓存；`AllocateClassPair` / `AddMethod` / `RegisterClassPair` 动态注册自定义类。
  - 线程绑定 `WithAutoreleasePool`（结合 `LockOSThread`）与按定义类调用的 `SendSuper`（防 KVO 子类递归）。
- [x] **主线程调度器（`runtime/platform/darwin/loop.go`）**
  - 基于 `CFRunLoopSource`（挂载到 `kCFRunLoopCommonModes`）实现 `PostMain` / `OnMain` / `Await`。
- [x] **窗口、表面与休眠（`runtime/platform/darwin`）**
  - `NSApplication`、`NSWindow` + layer-backed `NSView`（`TynelMetalView`）+ `CAMetalLayer` + live-resize `presentsWithTransaction`、`TynelWindowDelegate`。
  - `CADisplayLink` `framePump` 按需驱动与静止自动暂停；`NSMenu`、`NSPasteboard` 封装。
- [x] **无头 Fake 后端（`runtime/platform/fake`）、非目标平台桩（`runtime/platform/unsupported`）与 `@tynel/app` 标准库打通**
  - 通过 `TestSettledWindowSleeps`；注册 15 项事件常量 + 31 项 `tynel.app.*` 原语（`tynel-stdlib/1` 18 模块、`tynel-native-abi/1` 370 绑定）；同步快照、API 契约、Release Manifest、重编 GoFork 并通过纯 Tynel 端到端冒烟验证。

---

### Phase 2：Scene 二进制协议与 Metal 批处理渲染管线（`@tynel/gfx`）（已完成）

**目标**：实现 GPUI/MyGo 级别的 120Hz 批处理 GPU 渲染与零闪烁缩放。

- [x] **Display List 二进制协议（`runtime/gfx/scene`）**
  - 小端序紧凑帧头（`TYDL` 魔数 + 版本 + ClearColor + 命令计数）与 7 类绘制命令：`OpPushClip`、`OpPopClip`、`OpQuad`（独立四角圆角 + 圆形/Apple 连续圆角 Squircle + 抗锯齿内描边）、`OpShadow`（解析高斯圆角阴影）、`OpGradient`（圆角线性渐变）、`OpGlyphRun`、`OpImage`。
- [x] **零 cgo Metal 批处理渲染器（`runtime/gfx/metal`）**
  - 通过 `dlopen`/`dlsym` 懒加载 `Metal.framework` 与 `MTLCreateSystemDefaultDevice`，运行时编译内嵌 MSL 统一图元着色器，Apple Silicon 共享内存 `MTLBuffer` 零拷贝上传。
  - 统一 96 字节 `GpuPrimitive` 实例布局，按裁剪区自动合并 Quad/Shadow/Gradient 为单次实例化 DrawCall（10,000 图元合并为 1 次 DrawCall），支持 `CAMetalLayer` `presentsWithTransaction` 零闪烁 Resize 呈现与 `BGRA8Unorm` 离屏渲染回读；非 darwin/arm64 提供编译桩。
- [x] **CPU 参考光栅器与差分测试（`runtime/gfx/raster`）**
  - 消费同一份 `scene.Scene`，与 MSL 采用完全一致的 SDF / `approxErf` / 预乘 SrcOver 公式，内置 `CompareImages` 像素差分断言与 `TestMetalVsCPUPixelDiff` / `TestMetalTenThousandQuadsBatching`。
- [x] **`@tynel/gfx` 标准库与工具链贯通（`runtime/gfx`）**
  - 注册 13 项 Display List 常量 + 9 项 `tynel.gfx.*` 原语（`tynel-stdlib/1` 19 模块、`tynel-native-abi/1` 379 绑定），支持 `TYNEL_GFX=cpu` 与无 GPU 沙箱自动回退；同步快照、API 契约、Release Manifest、重建 GoFork 并通过纯 Tynel `@tynel/bytes` + `@tynel/gfx` 端到端冒烟验证。

---

### Phase 3：CoreText 文本排版、字形图集与 IME 输入法（`@tynel/font` + `@tynel/app` IME 扩展）（已完成）

**目标**：打通中英日 + Emoji 混排、高分屏字形缓存与原生中文输入法（为保持 `@tynel/text` 双后端纯净，排版与图集独立暴露于 `@tynel/font`）。

- [x] **双格式字形图集（`runtime/text/atlas`）**：Shelf Packing + 1px 抗锯齿填充 + LRU 淘汰重置 + 脏矩形累积与版本号追踪 + 进程级共享 `DefaultSet()`（R8 灰度文本 + BGRA8 彩色 Emoji）。
- [x] **零 cgo CoreText 排版与光栅化引擎（`runtime/text/coretext`）**：`CTFont` / `CTTypesetter` / `CTLine` / `CTRun` 系统 CJK/Emoji 自动回退、显式换行与 `MaxWidth` 断行、`MaxLines` + 省略号截断、CoreGraphics `CGBitmapContext` 视网膜光栅化，以及代理对安全的 UTF-16 `HitTest` / `CaretRect` / `SelectionRects` 与确定性纯 Go `fallback` 模式。
- [x] **原生 macOS 中文/日文 IME（`runtime/platform/darwin/ime.go` + `runtime/platform/fake`）**：在 `TynelMetalView` 上实现 `NSTextInputClient` 全部回调（`insertText:`、`setMarkedText:`、`unmarkText`、`hasMarkedText`、`markedRange`、`selectedRange`、`firstRectForCharacterRange:`），并在 `fake` 后端提供确定性预编辑/上屏注入与候选框断言；`@tynel/app` 新增 `EVENT_IME_PREEDIT`、`EVENT_IME_COMMIT`、`appWindowSetImeRect`、`appPollEventPreeditStart`、`appPollEventPreeditEnd`。
- [x] **字形图集渲染闭环（`runtime/gfx/raster` + `runtime/gfx/metal` + `runtime/gfx`）**：CPU 参考光栅器新增 `RenderWithAtlas`（R8 覆盖率着色 + BGRA8 彩色 Emoji 预乘混合）；Metal 渲染器新增 `primKindGlyphR8`/`primKindGlyphBGRA` 批处理、MSL 纹理采样与脏区 `replaceRegion:` 增量上传。
- [x] **`@tynel/font` 标准库与全链路验收（`runtime/font`）**：注册 19 项 `tynel.font.*` 原语（`tynel-stdlib/1` 20 模块、45 常量、`tynel-native-abi/1` 401 绑定），同步快照、API 契约、Release Manifest、重建 GoFork 并通过纯 Tynel 端到端冒烟验证与零静态框架链接检查。

---

### Phase 4：纯 Tynel UI 框架内核（对标 MyGo 1.0 + GPUI）（已完成）

**目标**：构建零 `any`/`as`、高类型安全且达到 MyGo 1.0 性能量级的纯 Tynel UI 核心（`packages/tynel-ui/`）。

- [x] **细粒度响应式核心（`packages/tynel-ui/src/signal.ts`）**
  - 实现 `Signal<T>` / `Memo<T>` / `EffectHandle` / `createSignal*` / `createMemo*` / `createEffect` / `onCleanup` / `batch` / `untrack` / `createRoot` / `createRootVoid`，Views Run Once，钻石依赖单次刷新与确定性作用域清理。
- [x] **GPUI 风格链式 Builder 与控制流（`packages/tynel-ui/src/node.ts`、`builder.ts`）**
  - 零 `any`/`as` 链式 API：`div()`、`text()`、`rgba()`、布局/视觉/文本/事件方法，区分纯绘制绑定（`.bindBg()`/`.bindBorderColor()`/`.bindTextColor()` 仅触发 `markPaintDirty()` 零重排）与布局绑定；提供 `show()`（带 `createRoot` 作用域卸载清理）与 `each<T>()`（Keyed 节点复用）。
- [x] **纯 Tynel Flexbox 布局引擎与 Scene 编码器（`packages/tynel-ui/src/layout.ts`、`scene_encoder.ts`）**
  - 支持 `row`/`column`、`flexGrow`/`flexShrink`/`flexBasis`、`alignItems`/`justifyContent`、`gap`、`padding`/`margin`、`min/max`、`position: absolute`、CoreText 动态测高缓存与脏子树缓存；`SceneEncoder` 零分配复用 `@tynel/bytes` 输出 `TYDL` v1。
- [x] **交互与 10 万行虚拟列表（`packages/tynel-ui/src/runtime.ts`）**
  - 实现 `paintTree`、逆序 `hitTest`、`EventDispatcher`（hover/press/click 冒泡与 `stopPropagation()`、Focus 树与 Tab 切换、`processAppEvents()`）及 `VirtualList<T>`（10 万行 O(visible) 物化，20 帧连续跨区滚动 + 布局 + 编码总耗时 4–5ms，单帧 < `0.25 ms`）。
- [x] **全链路纯 Tynel 测试套件（`packages/tynel-ui/tests/`，18 个用例）**
  - `signal.test.ts`（6 用例）、`layout.test.ts`（6 用例）、`framework.test.ts`（6 用例），在 `TYNEL_GFX=cpu`（18/18）与真实 Apple Silicon `TYNEL_GFX=metal`（6/6，含 GPUI 卡片 + `"Hello 世界 🚀"` 离屏像素断言）下全部通过；同步修复 `compiler/merge` 跨模块链式方法调用偏移冲突、`compiler/nir` 默认函数上限与 `compiler/lower` `typeTable.idRef` 重复类型 ID 合并问题。

---

### Phase 5：组件库、无头测试器与生产验收（已完成）

**目标**：交付开箱即用的桌面组件库、无头测试框架与自动化性能基准。

- [x] **核心组件库（`packages/tynel-ui/src/components.ts`、`text_input.ts`）**：
  - 实现 `button`（Primary/Secondary + Hover/Pressed 零重排变色 + 回车/空格触发）、`checkbox`、`toggleSwitch`、`slider`（轨道点击/拖拽 + 左右方向键步进）、`scrollView`（限幅滚轮滚动）、`modal`（全屏遮罩 + ESC/遮罩点击关闭 + `show()` 确定性卸载）、`popover`（锚点浮层）。
  - 实现 `TextInputController` / `createTextInput` / `createTextInputWithController`：支持光标与 Shift 选区、`Cmd+A`/`C`/`X`/`V` 剪贴板、`Cmd+Z`/`Cmd+Shift+Z` 撤销/重做栈，以及原生中文 IME 预编辑（`EVENT_IME_PREEDIT`）、上屏（`EVENT_IME_COMMIT`）与候选框定位（`appWindowSetImeRect`）。
- [x] **无头测试器（`packages/tynel-ui/src/tester.ts` + `tests/components.test.ts`）**：
  - 实现 `UITester`（驱动 `computeLayout` / `EventDispatcher` / `SceneEncoder` / `gfxRenderOffscreen`），支持 `click`、`hover`、`pressKey`、`typeText`、`imePreedit`、`imeCommit`、`scroll`、`focusedTag` 与 `BGRA8Unorm` 像素断言；`packages/tynel-ui` 全部 4 个测试文件 24/24 用例通过（CPU & Metal 后端）。
- [x] **对标样例与生产验收（`examples/counter-native/`、`examples/ui-gallery/`）**：
  - 10 万行 `VirtualList` 仅物化 26 节点，60 帧连续跨区滚动 + 布局 + 编码均值 **0.022 ms/帧**（< 1 ms 红线）。
  - 1,000 节点静态树单 Signal 背景色更新均值 **0.23 µs**，重排节点数 **0**。
  - `CGO_ENABLED=0` 构建产物：CLI（`examples/add.ts`）**5.0 MB**、原生 UI（`examples/counter-native`）**5.4 MB**（+440 KB），`otool -L` 确认零 AppKit/Metal/CoreText/QuartzCore 静态链接；全量 `packages/tynel-ui` 与 `examples/{counter-native,ui-gallery}` 零 `any`/`as`。
