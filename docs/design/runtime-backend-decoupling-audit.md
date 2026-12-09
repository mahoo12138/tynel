# Runtime 与后端解耦架构审查与 C99 独立后端演进报告

> 基线版本：`tynel-nir/7` · `tynel-runtime-abi/4`（C99）/ `tynel-runtime-abi/3`（GoFork）· `tynel-native-abi/1` · `tynel-stdlib/1` · Stage 23

本文档针对 Tynel 编译器“Runtime 与后端真正解耦”目标，从 **NIR 独立性、Runtime ABI 完备性、Native ABI 中立性、内存管理可观察语义、标准库隐式依赖** 五个维度开展源码级审查，并记录本次 C99 后端的实质性语义升级与后续演进路线。

---

## 一、五维解耦审查结论总览

| 审查维度 | 当前评级 | 架构门禁状态 | 核心发现 |
| :--- | :--- | :--- | :--- |
| 1. NIR 脱离 Go 编译器内部表示 | **已解耦（95%）** | `internal/archtest` 强制拦截 | NIR JSON 与校验器零 Go IR 依赖；唯一保留差异是 `Function.Async` 为高层语义节点而非显式状态机 |
| 2. Runtime ABI v4 完备性 | **高度完备（90%）** | `compiler/abi/v4.go` 冻结导出 | 已补齐 `TynelList`/`TynelMap`/`TynelSet`/`TynelBytes`/`TynelStringBuilder` 容器布局与 `TynelError.payload`；仅剩异步调度器/观察者接口待 Phase 4 扩展 |
| 3. Native ABI v1 隐式 Go 假设 | **100% 独立解耦** | 333 / 333 项零 Go 符号 | C99 已独立实现全部 333 / 333 项 Native 绑定（100%），完整覆盖全部 17 / 17 个 `@tynel/*` 标准库模块（含 `@tynel/regex`、`@tynel/async`、`@tynel/sync`、`@tynel/net`）；`OpNative` 与 `native-abi` 已升级至 `SupportFull` |
| 4. Go GC vs C99 内存可观察语义 | **多线程与长短驻均已收敛（95%）** | ASan/UBSan + 线程安全 Mark-Sweep GC 门禁 | C99 已升级为 `pthread_mutex_t` + `pthread_key_t` 线程局部精确根栈（`TynelThreadState`）的线程安全 Mark-Sweep GC（活跃任务期安全延迟清扫 + 40,000+ 分配回收率 >99.9%），通过 `-fsanitize=address` 并发与长循环验证 |
| 5. 标准库 GoFork 隐式依赖 | **17/17 完全独立（100%）** | `compiler/stdlib` 声明独立 | C99 已完整原生实现全部 17 个 `@tynel/*` 模块的 333 项绑定（含 `@tynel/regex` PikeVM、`@tynel/async` 38/38、`@tynel/sync` 61/61、`@tynel/net` 14/14），具备脱离 GoFork 独立运行完整标准库的能力 |

---

## 二、逐项源码级审查详情

### 1. NIR 是否完全不依赖 Go 编译器内部表示？

- **正向证据**：
  - `compiler/nir/` 仅依赖 Go 标准库与 `compiler/diagnostic`、`compiler/natives`，不导入任何前端、后端或 `cmd/compile/internal/*` 包。
  - `internal/archtest/arch_test.go` 中的 `TestNoGoCompilerInternalsOutsideBridge`、`TestFrontendAndNIRDoNotImportBackend` 和 `TestForkTynelIsolatesGoCompilerInternals` 已将边界写死为 CI 门禁，Go 编译器内部 API 被严格收口在 `toolchain/go/overlay/cmd/compile/internal/tynel/goir_adapter.go`。
- **架构遗留项**：
  - `nir.Function.Async` 与 `nir.OpAwait` 以高层语义形式存在，未在 NIR 中降级为显式状态机（CPS / Coroutine Frame）。这虽然保持了 IR 简洁，但也要求每个独立后端自行实现异步帧与异常捕获。
  - 当前 `nir.Module` 采用全程序合并后的单模块表示，尚未定义跨模块对象文件（`.o`）链接符号表。

### 2. Runtime ABI (`tynel-runtime-abi/3`) 是否足以描述对象、闭包、字符串、异常和任务？

- **已完备部分**（`compiler/abi/v3.go`）：
  - 对象与标量：`TynelObjectHeader`、`TynelString`（UTF-16 `const uint16_t* + int32_t`）、`TynelSlice`、binary64 `double`、`uint8_t`。
  - 闭包与一等类：`TynelClosure`（`code + env`）、`TynelClassMeta`（不可变继承链节点）、`TynelConstructor`（`meta + ctor + statics`）。
  - 错误与基础 Promise：`TynelError`、`TynelPromise`（`state/value/err`）、`TynelAllocator` 及退出码契约 `0..8`。
- **明确缺口（需在 Runtime ABI v4 补齐）**：
  1. **异常载荷与展开契约**：`TynelError` 未包含 `void* payload` 字段（当前 C99 后端需额外封装 `TynelErrorBox` 以承载 `OpErrorAttach`/`OpErrorUnwrap`），且异常展开机制未在 ABI 层统一（GoFork 使用 `panic`/`recover`，C99 使用 `TynelTryFrame` + `setjmp`/`longjmp`）。
  2. **可变容器句柄布局**：`TypeKindList`、`TypeKindMap`、`TypeKindSet`、`TypeKindStringBuilder`、`TypeKindBytes` 在 `EmitCHeaderV3()` 中尚无标准 C 结构体定义。
  3. **任务与观察者接口**：`TynelPromise` 仅表达单次落定结果，未定义异步观察者链表（watcher）、取消信号（`CancellationToken`）或事件循环回调接口，因此仅靠 ABI v3 无法表达真正的非阻塞并发任务。

### 3. Native ABI (`tynel-native-abi/1`) 是否存在隐式 Go 运行时假设？

- **契约层**：`compiler/natives/natives.go` 定义了 333 项逻辑绑定与 7 类副作用分类（`pure`/`io`/`process`/`alloc`/`read`/`mutate`/`clock`），无任何 Go 符号泄漏。
- **实现层隐式 Go 假设**：
  1. **多态包装器耦合**：`toolchain/go/overlay/cmd/compile/internal/tynel/promises.go` 等文件为 `@tynel/async`、`@tynel/sync`、`@tynel/collections`、`@tynel/net`、`@tynel/json` 生成静态 Go IR 包装器，底层依赖 Go `any` 装箱与运行时类型断言。
  2. **Go 运行时可观测指标**：`tynel.async.runtime_stats` 暴露 `gcCount`/`heapAllocBytes`/`heapObjects`/`activeTasks`，`tynel.async.runtime_gc` 直接触发 Go `runtime.GC()`，对无 GC 或不同内存模型的后端构成隐式语义约束。
  3. **缺少跨后端 C 符号表**：333 项绑定目前仅在 `bridge/go/support` + `runtime/*` 中有 Go 实现，尚未沉淀为后端无关的 `libtynelrt` C ABI 导出表。

### 4. Go GC 与 C99 内存管理是否拥有相同的可观察语义？

- **一致部分**：短生命周期批处理与 CLI 程序下，值语义、引用身份、数组越界退出码 6、未捕获异常退出码 8 以及标准流输出完全一致（由 `tests/conformance/` 13 域套件与 `TestS123C99ArenaStressAndASanUBSan` 验证）。
- **分歧部分**：
  - GoFork 具备并发三色标记清扫 GC；C99 当前使用全局单调增长 `TynelArena`（进程退出时 `tynel_runtime_shutdown` 统一释放），`FeatureMatrix` 显式标记 `gc: unsupported`、`dynamic-class-gc: limited`。
  - 在长循环堆分配、服务端常驻进程或高频动态 `ClassExpression` 场景下，C99 内存占用会持续增长直至 OOM（退出码 5），不具备与 GoFork 等价的长期内存稳定性。
  - C99 当前为单线程分配与急切求值模型，尚未具备多线程安全分配器与并发 GC 根扫描。

### 5. 标准库是否存在只能由 Go Fork 实现的隐式行为？

按迁移复杂度将 17 个 `@tynel/*` 模块分为三层：

1. **可直接以纯 C99 + POSIX 实现（9 个模块）**：`@tynel/math`、`@tynel/text`（标量部分）、`@tynel/path`、`@tynel/crypto`、`@tynel/encoding`、`@tynel/time`、`@tynel/io`、`@tynel/fs`、`@tynel/process`、`@tynel/test`。
2. **依赖 ABI v4 容器布局后可移植（4 个模块）**：`@tynel/collections`（`List`/`Map`/`Set`）、`@tynel/bytes`（`Bytes`）、`@tynel/text`（`StringBuilder`）、`@tynel/json`（依赖 `List`/`Map`）、`@tynel/regex`（需链接 C/C++ RE2 或内建线性时间 NFA 以维持零回溯契约）。
3. **当前强依赖 Go 调度器与网络轮询器（3 个模块）**：
   - `@tynel/async`：`Task`、`TaskGroup`、`sleepCancellable`、`withTimeout`、`mapConcurrent`、`Timer`/`Ticker`、`runtimeStats`/`runtimeGc`。
   - `@tynel/sync`：`Channel<T>`、`selectWait`/`selectTry`、`Mutex`/`RWMutex`/`Cond`/`Semaphore`/`WaitGroup`、`AtomicInt`/`AtomicBool`。
   - `@tynel/net`：`dnsLookup`、`tcpListen`/`tcpAccept`/`tcpConnect`/`tlsConnect`、`httpFetch`/`httpServe`。

---

## 三、本次工程升级：C99 后端补齐核心异步与模板插值语义

为推动 C99 后端从“最小差分原型”迈向“完整语言语义的独立实现”，本次完成了以下实质性升级：

1. **新增 `internal/backend/c99/c99_async.go` 并更新 `internal/backend/c99/c99.go`**：
   - **完整 `OpToString` 支持**：复用最短可回读十进制格式化引擎，实现 `tynel_number_to_string`，严格对齐 `runtime/tynelrt/format.go` 的 `NumberToString` 语义（`-0 -> "0"`、`+Inf -> "Infinity"`、`-Inf -> "-Infinity"`、`NaN -> "NaN"`），使模板字符串插值（`TemplateExpression`）在 C99 达到 `supported`。
   - **完整 `TypeKindPromise` 与 `async`/`await` 支持**：直接基于 Runtime ABI v3 的 `TynelPromise` 结构体与 `TynelTryFrame` 异常栈，实现 `Function.Async`（自动捕获未处理异常转为 rejected Promise、正常返回自动装箱为 fulfilled Promise、兼容 `try`/`catch`/`finally` 内部 `return await`）、`OpAwait`、`OpPromiseResolve`、`OpPromiseReject`、`OpPromiseAll`、`OpPromiseRace` 与 `OpPromiseAllSettled`。
   - **更新 `FeatureMatrix()`**：将 `TypeKindPromise`、`OpToString`、`OpAwait`、`OpPromiseResolve`、`OpPromiseReject`、`OpPromiseAll`、`OpPromiseRace`、`OpPromiseAllSettled` 及 `Features["async"]` 全部升级为 `SupportFull`。
2. **新增测试与一致性升级**：
   - 新增 `internal/backend/c99/c99_async_test.go`：在 `-std=c99 -pedantic-errors -O2 -fsanitize=address` 下全面验证 `OpToString`、`async`/`await`、`finally`、`Promise.all`、`Promise.race`、`Promise.allSettled` 及未捕获异步拒绝退出码 8。
   - 升级 `tests/conformance/async/promise-await-and-reject/case.json`：C99 状态从 `unsupported` 升级为 `supported`，在 13 域一致性套件中实现 GoFork 与 C99 对同一份 NIR 的双后端语义对拍通过。
   - 同步 `tools/grammar-inventory` 与 `tools/release-manifest`：`AwaitExpression`、`TemplateExpression`、`method-decl.class-async` 在双后端矩阵中均自动更新为 `supported`，保持零漂移。

---

## 四、C99 升级为完整独立生产后端的分阶段路线

1. **Phase 1（已完成）**：核心语言语义 100% 双后端一致（含基础类型、控制流、对象/数组/元组/联合、闭包、异常、一等类、模板插值、`async`/`await` 与 `Promise` 组合原语）。
2. **Phase 2（已完成 — Phase 2a + 2b）**：
   - **Phase 2a（已完成）**：在 C99 后端落地按绑定 ID 校验的 `OpNative` 分发机制与独立 C99 运行时头文件 `internal/backend/c99/c99_natives.h`，原生实现 **65 项 Native ABI v1 绑定**（`@tynel/math` 22/22、`@tynel/io` 4/4 标准流、`@tynel/test` 10/10、`@tynel/process` 4 项参数与退出、`@tynel/text` 25 项标量/拼接），同步打通幂运算符 `**`/`**=` 双后端对拍。
   - **Phase 2b（已完成）**：新增 `compiler/abi/v4.go` 定义 **Runtime ABI v4 (`tynel-runtime-abi/4`)** 标准容器布局（`TynelList`/`TynelMap`/`TynelSet`/`TynelBytes`/`TynelStringBuilder`）与 `TynelError.payload`，将 C99 后端升级至 ABI v4（`c99-abi-v4`），新增 `internal/backend/c99/c99_natives_ext.h` 与泛型集合代码生成，累计覆盖 **136 项 Native ABI v1 绑定**（新增 `@tynel/collections` 38/38、`@tynel/text` StringBuilder 7/7、`@tynel/bytes` 14 项核心原语、`@tynel/crypto` SHA-256 3/3、`@tynel/path` 9 项 POSIX 路径原语）；新增双后端一致性对拍用例 `tests/conformance/stdlib/collections-bytes-crypto-path-parity`。
3. **Phase 3（已完成 — 生产级零依赖 Mark-Sweep GC）**：
   - 新增 `internal/backend/c99/c99_gc.h`，在 `TynelAllocator` 抽象下以零第三方依赖纯 ISO C99 实现 **Exact Shadow-Stack + 保守堆扫描 Mark-Sweep GC（`TynelGC`）**，替换原单调增长的 `TynelArena`。
   - 在所有函数参数、局部变量、全局变量、`try/catch/finally` 帧中自动维护精确根栈（`TynelGCRootNode`），在 `OpWhile` 循环头插入安全点（`tynel_gc_safepoint()`），并打通 `tynel.async.runtime_gc`（总计 **137 项** Native 绑定）；同时将 `TynelError` 简化为直接使用 ABI v4 `err->payload`。
   - 升级 C99 `FeatureMatrix`：`gc` 与 `dynamic-class-gc` 均提升至 `supported`；新增 `internal/backend/c99/c99_gc_test.go` 在 `-std=c99 -pedantic-errors -O2 -fsanitize=address` 下实测 40,000+ 次循环分配触发 8 次 GC、仅保留 5 个存活对象（144 字节）且零泄漏。
4. **Phase 4a（已完成 — 同步系统与编码/JSON 标准库全覆盖，211 / 333）**：
   - 新增 `internal/backend/c99/c99_natives_p4.h` 与 `internal/backend/c99/c99_natives_sys.h`，并在 `internal/backend/c99/c99_class.go` 落地对象/联合桥接生成，净增 **74 项** Native ABI v1 原生绑定，累计达到 **211 / 333**：`@tynel/text`（44/44）、`@tynel/bytes`（16/16）、`@tynel/path`（12/12）、`@tynel/encoding`（14/14）、`@tynel/time`（9/9）、`@tynel/io`（7/7 含 stdin）、`@tynel/process`（8/8 含 `exec`/`env`）、`@tynel/fs`（18/18 POSIX 同步文件操作与确定性 errno 错误码）与 `@tynel/json`（9/9 RFC 8259 UTF-16 解析与确定性序列化）。
   - 新增 `internal/backend/c99/c99_natives_p4_test.go` 与双后端一致性对拍用例 `tests/conformance/stdlib/phase4a-sys-stdlib-parity`（并升级 `tests/conformance/stdlib/math-text-collections-json` 为双后端 `supported`），在 `-std=c99 -pedantic-errors -O2 -fsanitize=address` 下零内存问题且与 GoFork 逐字节一致。
5. **Phase 4b-1 & 4b-2（已完成 — `@tynel/regex` + C99 多线程并发运行时与 `@tynel/async`/`@tynel/sync` 全覆盖，319 / 333）**：
   - **Phase 4b-1（已完成）**：新增 `internal/backend/c99/c99_regex.h`（零依赖线性时间 PikeVM NFA 引擎，杜绝 ReDoS 回溯），补齐 `@tynel/regex` 全部 10 项绑定（累计 **221 / 333**），通过 `internal/backend/c99/c99_regex_test.go`（含 ASan 与 `^(a+)+$` 线性时间门禁）及双后端一致性用例 `tests/conformance/stdlib/regex-parity`。
   - **Phase 4b-2（已完成）**：将 `c99_gc.h` 升级为基于 `pthread_mutex_t` + `pthread_key_t` 每线程状态（`TynelThreadState`）的线程安全 GC 与异常栈；升级 `TynelPromise` 为互斥锁+条件变量阻塞等待模型与异步 `Promise.race`；新增 `internal/backend/c99/c99_async_sync.h` 与 `internal/backend/c99/c99_async_sync.go`，零第三方依赖原生实现 `@tynel/async` 剩余 37 项与 `@tynel/sync` 全部 61 项绑定（净增 **98 项**，累计 **319 / 333**，覆盖率 **95.8%**）。升级 `tests/conformance/concurrency/channel-mutex-atomic` 并新增 `tests/conformance/concurrency/async-sync-parity` 与 `internal/backend/c99/c99_async_sync_test.go`（`-fsanitize=address`）全量通过双后端对拍。
6. **Phase 4b-3（已完成 — `@tynel/net` 网络原语，14 项 -> 333 / 333，100% 全覆盖）**：
   - 新增 `internal/backend/c99/c99_net.h`（零第三方依赖纯 ISO C99 + POSIX sockets + pthreads 异步网络运行时）并在 `internal/backend/c99/c99_async_sync.go` 补齐 `@tynel/net` 全部 14 项绑定（`dnsLookup`、`tcpListen`/`tcpAccept`/`tcpListenerClose`/`tcpConnect`/`tlsConnect`/`tcpRead`/`tcpWrite`/`tcpClose`、`httpFetch`/`httpGet`/`httpPost`/`httpServe`/`httpServerClose`），将 C99 后端 `FeatureMatrix()` 的 `ExprOps[nir.OpNative]` 与 `Features["native-abi"]` 正式升级至 `SupportFull`。
   - 新增双后端一致性用例 `tests/conformance/stdlib/net-parity`，验证 DNS、TCP 回环读写与 EOF、TLS 错误路径、HTTP/1.1 服务端与客户端（`GET`/`POST`/`PUT` 自定义头与查询串）在 GoFork 与 C99 双后端逐字节一致；更新 `tests/source/s202_contract_diff_test.go` 验证 `@tynel/net` 正常构建运行与未知 Native ID 显式拒绝。
