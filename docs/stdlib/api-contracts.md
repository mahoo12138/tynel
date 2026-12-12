# Tynel 标准库公共 API 契约（`tynel-stdlib/1`）

> 状态：**已定义（Stage 24 冻结基线）**
> 契约标识：`tynel-stdlib/1` · `tynel-native-abi/1`（19 个 `@tynel/*` 模块 · 43 项编译期常量 · 379 项原生绑定 · 60 项公共类型）
> 关联文档：[语言版本与兼容性政策](../language/versioning-policy.md)、[并发内存模型](../language/semantics/memory-model.md)、[ADR 0011](../decisions/0011-stage-24-language-and-abi-stabilization.md)

## 1. 公共 API 通用不变量

1. **命名空间与导入方式**：标准库仅通过 `@tynel/<module>` 命名导入或纯类型导入（`import type`）暴露；不向全局作用域注入未声明的宿主对象。
2. **零宿主内部类型泄漏**：所有虚拟 `.d.ts` 声明文件严格使用 Tynel/TypeScript 类型系统，不得暴露任何 Go 运行时内部类型（如 `chan`、`uintptr`、`unsafe.Pointer`、`sync.Mutex` 或 `context.Context`）。
3. **只增不删演化原则**：在 `tynel-stdlib/1` 与 `tynel-native-abi/1` 生命周期内，不得更改既有导出符号的名称、参数个数、参数/返回类型或错误语义；仅允许向后兼容地增补导出项。
4. **双后端等价性**：所有 17 个模块在 GoFork 与 C99 后端下提供等价的可观察行为、UTF-16/UTF-8 编码边界与退出码契约。

## 2. 错误模型与资源生命周期契约

| 错误类别 | 适用场景 | 可观察行为 |
| --- | --- | --- |
| **显式结果对象（无异常）** | `@tynel/fs`（`FsResult<T>`）、`@tynel/time`（`TimeResult<T>`）、`@tynel/json`、`@tynel/encoding`、`@tynel/regex`、`@tynel/net`、`@tynel/process` | 返回携带 `ok` / `status` / 错误码的结构化结果，不抛出异常 |
| **`Promise` 拒绝（语言级 `Error`）** | `@tynel/async`（`withTimeout`、`sleepCancellable`、`taskAwait`）、`@tynel/net` 异步操作 | 拒绝原因严格为 `Error`，可被 `try / catch` 捕获；未捕获时以退出码 `8` 终止 |
| **数据错误（退出码 `6`）** | 越界下标、非法容量/步长/休眠时长、非法重复次数、`Bytes` 超过 `64 MiB` 上限、非法字节值 | 确定性终止进程并返回退出码 `6` |
| **测试断言失败（退出码 `7`）** | `@tynel/test` 断言原语 | 失败时打印断言上下文并以退出码 `7` 终止当前测试子进程 |

**句柄资源生命周期**：所有需要显式释放的句柄类型（如 `Channel`、`Mutex`、`RWMutex`、`Semaphore`、`Cond`、`WaitGroup`、`Once`、`AtomicInt`、`AtomicBool`、`Timer`、`Ticker`、网络 Listener/Conn 等）必须成对调用对应的 `*Destroy` / `*Close`；销毁后的句柄不得再次访问。

## 3. 全部 19 个 `@tynel/*` 模块契约清单

| 模块 | 常量 | 原生绑定 | 导出类型 | 契约范围与关键边界 |
| --- | ---: | ---: | ---: | --- |
| `@tynel/app` | 15 | 31 | 0 | 零 cgo 原生桌面应用与窗口系统（Tier 1: `darwin/arm64` AppKit/CFRunLoop/CADisplayLink，含无头确定性后端 `TYNEL_PLATFORM=fake`） |
| `@tynel/async` | 0 | 38 | 8 | 结构化并发：`sleep`/`yieldNow`/`withTimeout`、`CancellationSource`/`CancellationToken`、`Deferred<T>`、`Task<T>`/`TaskGroup`、`Timer`/`Ticker`、`mapConcurrent`、`runtimeStats` |
| `@tynel/bytes` | 0 | 22 | 2 | 可变二进制缓冲 `Bytes`（`64 MiB` 上限）、UTF-8 编解码、U16/U32/F32 读写、容量预留/复用与十六进制转换；越界退出 `6` |
| `@tynel/collections` | 0 | 38 | 3 | 动态列表 `List<T>`、插入有序 `Map<K, V>` 与 `Set<T>`（`SameValueZero` 键相等性）及纯数组辅助函数 |
| `@tynel/crypto` | 0 | 3 | 0 | 密码学摘要与安全随机原语（SHA-256 / HMAC / CSPRNG） |
| `@tynel/encoding` | 0 | 14 | 2 | Base64 / Hex / URL 等确定性编解码（显式结果错误返回） |
| `@tynel/fs` | 0 | 18 | 3 | UTF-8 文本与二进制文件读写、目录遍历与元信息（`FsStatus` / `FsResult<T>` / `FsStat`，`64 MiB` 读取上限） |
| `@tynel/gfx` | 13 | 9 | 0 | 零 cgo 原生 GPU 批处理渲染与紧凑 Display List 协议（Tier 1: `darwin/arm64` Metal + CPU 参考光栅器，支持 `TYNEL_GFX=cpu`） |
| `@tynel/io` | 0 | 7 | 1 | 按源码顺序执行的 UTF-8 `stdout` / `stderr` 写入与受控 `stdin` 读取 |
| `@tynel/json` | 0 | 9 | 8 | 无反射、判别联合 `JsonValue` 解析与序列化 |
| `@tynel/math` | 8 | 22 | 0 | IEEE 754 binary64 数学常量与 22 项纯数学函数（遵守 ECMA-262 `-0` / `NaN` 边界） |
| `@tynel/net` | 0 | 14 | 11 | TCP / HTTP 客户端与服务端原语（显式结果与 `Promise` 异步 I/O） |
| `@tynel/path` | 2 | 12 | 1 | POSIX 纯词法 UTF-16 路径常量与 `join`/`resolve`/`parse`/`format` 等纯函数 |
| `@tynel/process` | 0 | 8 | 3 | 命令行参数（`argCount`/`argAt`）、环境变量、工作目录、受控 `exit` 与子进程 `exec` |
| `@tynel/regex` | 0 | 10 | 3 | 线性时间正则匹配与替换（无灾难性回溯） |
| `@tynel/sync` | 0 | 61 | 11 | DRF-SC 并发同步原语：`Channel<T>`、`Select`、`Mutex`、`RWMutex`、`Semaphore`、`Cond`、`WaitGroup`、`Once`、`AtomicInt`、`AtomicBool` |
| `@tynel/test` | 0 | 10 | 0 | 10 项类型安全测试断言原语（失败退出码 `7`） |
| `@tynel/text` | 0 | 44 | 2 | UTF-16 定长文本纯函数与可变 `StringBuilder`（保留孤立代理项与 ECMA-262 空白集边界） |
| `@tynel/time` | 5 | 9 | 2 | 毫秒常量、墙上/单调时钟、同步休眠与严格 UTC / RFC 3339 历法（`[0000..9999]`） |
| **合计** | **43** | **379** | **60** | **`tynel-stdlib/1` · `tynel-native-abi/1`（自动化门禁：`compiler/stdlib/api_contract_test.go`）** |

## 4. 自动化契约门禁

- `compiler/stdlib/governance_audit_test.go`：校验虚拟 `.d.ts` 与清单完整性、摘要确定性及目标平台覆盖。
- `compiler/stdlib/api_contract_test.go`：校验全部 19 个模块均登记于本契约文档、总绑定数严格为 `379`、每个原生绑定均在 `compiler/natives` 中注册且零 Go 内部类型泄漏。

### `@tynel/font`

- 零 cgo 原生文本排版与字形图集契约（`darwin/arm64` CoreText + CoreGraphics 双格式 R8/BGRA8 图集，非 darwin 或 `TYNEL_FONT=fallback` 自动切换确定性纯 Go 回退）。
- 提供 19 项原生绑定：`fontLayoutText`、`fontLayoutDestroy`、`fontLayoutBackend`、`fontLayoutWidth`、`fontLayoutHeight`、`fontLayoutLineCount`、`fontLayoutHitTest`、`fontLayoutCaretX`、`fontLayoutCaretY`、`fontLayoutCaretHeight`、`fontLayoutSelectionCount`、`fontLayoutSelectionX`、`fontLayoutSelectionY`、`fontLayoutSelectionWidth`、`fontLayoutSelectionHeight`、`fontLayoutEmitGlyphs`、`fontAtlasR8Count`、`fontAtlasColorCount`、`fontAtlasRevision`。
