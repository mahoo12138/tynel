# Stage 26 验收报告：语言可靠性与跨平台一致性认证

> 阶段标识：Stage 26（Language Reliability & Cross-Platform Certification）  
> 冻结契约：`tynel-lang/1.0` ｜ NIR Schema 7（`tynel-nir/7`）｜ Runtime ABI v4（`tynel-runtime-abi/4`）｜ Native ABI v1（`tynel-native-abi/1`）  
> 约束声明：本阶段零新增表层语法、零 NIR Schema 变更、零 Runtime ABI 变更，聚焦 2×2（Default/SEMA × GoFork/C99）全链路语义一致性与四平台可靠性认证。

## 1. 阶段交付总览（26.0 – 26.5）

| 工作包 | 优先级 | 核心交付 | 关键变更文件 |
| --- | --- | --- | --- |
| **26.0 发布基线与 CI 门禁修复** | P0 | 解除历史 Schema 6 断言阻塞，将冻结审计对齐为「历史 ABI v1/v2/v3 兼容 + 当前 NIR Schema 7 / Runtime ABI v4 + Release Manifest / CLI 一致性」；`tynel version --json` 增加 `runtimeAbiV4`；拆分 `.github/workflows/tier1-matrix.yml` 为 12 个独立阶段步骤 | `cmd/tynel/version.go`、`tests/bootstrap/release_freeze_audit_test.go`、`.github/workflows/tier1-matrix.yml` |
| **26.1 确定性求值语义** | P0 | 在 NIR Lowering（`compiler/lower`）对含副作用的间接调用、多实参调用及二元操作数显式物化求值顺序；在 C99 后端通过 `materializeExpr`/`materializeExprInto`（自动登记 GC 根）消除宿主 C 编译器未规定求值顺序与 `tynel.regex.*` 重复求值问题；新增 2×2 副作用求值顺序差分测试 | `compiler/lower/lower.go`、`internal/backend/c99/c99.go`、`internal/backend/c99/c99_class.go`、`internal/backend/c99/c99_async_sync.go`、`tests/diffuzz/eval_order_test.go` |
| **26.2 C99 Windows Runtime 完备化** | P1 | 补齐 Windows 独立运行时层：Win32 `CRITICAL_SECTION`/`CONDITION_VARIABLE`/`_beginthreadex`/TLS 与 GC 锁、Winsock2 全量 DNS/TCP/HTTP 实现、Win32 UTF-16 `@tynel/fs`（18 项操作 + `ENOENT`/`EISDIR`/`ENOTDIR`/`EEXIST`/`EACCES`/`ENOTEMPTY` 映射）与 `@tynel/process`（`CreateProcessW` 管道重定向与超时、`GetEnvironmentVariableW`）、`_O_BINARY` + `SetConsoleOutputCP(CP_UTF8)` + `CommandLineToArgvW` UTF-8 边界、可移植测试夹具（Windows `cmd.exe` 回退）；清零全部 Windows stub | `internal/backend/c99/c99_gc.h`、`internal/backend/c99/c99.go`、`internal/backend/c99/c99_async_sync.h`、`internal/backend/c99/c99_async_sync.go`、`internal/backend/c99/c99_net.h`、`internal/backend/c99/c99_natives_sys.h`、`tests/conformance/stdlib/phase4a-sys-stdlib-parity/main.ts` |
| **26.3 异步、异常与资源生命周期一致性** | P1 | 建立七项核心运行时不变量的 2×2 差分认证测试（Cancellation、Task Lifetime `activeTasks === 0`、Resource Lifetime `using`/`await using` LIFO 展开、Error Propagation、GC Visibility、Handle Lifetime 销毁后确定性报错、Happens-Before）；修复 C99 运行时中用户任务计数与 Promise settle 之间的竞态窗口，分离 `user_tasks` 与后台线程计数，确保 `taskAwait`/`taskGroupWait` 返回时 `activeTasks` 严格归零 | `tests/diffuzz/lifecycle_test.go`、`internal/backend/c99/c99_gc.h`、`internal/backend/c99/c99_async_sync.h`、`internal/backend/c99/c99_async_sync.go` |
| **26.4 差分 Fuzz 与类型健全性升级** | P1/P2 | 扩展随机差分程序生成器至 12 类结构化复合语义（新增泛型 + 条件/`infer` + 交叉类型、递归判别联合 `NumTree`、类继承与 `super` 多态、确定性求值顺序 + `async`/`await`）；建立 `tests/diffuzz/corpus/` 回归语料库与自动回放测试（沉淀 `000001`–`000003`）；新增 SEMA 代数子类型属性与负例测试（自反性、传递性、函数逆变/协变、联合交叉分配律、递归结构等价） | `tests/diffuzz/gen.go`、`tests/diffuzz/corpus_test.go`、`tests/diffuzz/corpus/000001..000003/*`、`compiler/sema/soundness_properties_test.go` |
| **26.5 语言冻结与生产验收** | P2 | 更新 `ROADMAP.md` 消除残留历史 ABI 描述并登记 Stage 26 认证里程碑；同步 `docs/release-manifest.json`；重建 `./bin/tynel` 并通过全仓零漂移门禁与核心测试套件 | `ROADMAP.md`、`docs/release-manifest.json`、`docs/validation/stage-26-reliability-certification.md` |

## 2. 关键语义修复与认证细节

### 2.1 确定性求值顺序（26.1）
- **根因**：C99 标准不规定函数实参及二元运算操作数的求值顺序，Linux AMD64 GCC/Clang 在 `-O2` 下可按从右到左求值，导致 `sum(traceNum("arg1", 1), traceNum("arg2", 2), traceNum("arg3", 3))` 在 C99 后端输出 `arg3/arg2/arg1`。
- **修复**：
  - NIR Lowering 层识别含副作用表达式（`exprMayHaveEffect` / `exprReadsMutableState`），将多参数调用、间接调用及二元操作数按源码从左到右顺序物化为局部临时变量；
  - C99 代码生成层在 `OpCall`、`OpInvoke`、`OpConstruct`、`OpNative`、`OpBinary`、`OpCompare`、`OpConcat`、`OpSetField`、`OpSetIndex` 等路径统一使用 `materializeExpr` / `materializeExprInto`（同时向当前线程 shadow-stack 登记 GC 根），并修复 `tynel.regex.*` 对 `args[0]` 的重复求值。

### 2.2 C99 Windows 运行时完备化（26.2）
- **线程与并发**：抽象统一原语 `TynelOsMutex`、`TynelOsCond`、`tynel_os_spawn_detached` 与跨平台 `TynelDeadline`（POSIX `clock_gettime`/`pthread`，Windows `CRITICAL_SECTION`/`CONDITION_VARIABLE`/`_beginthreadex`/`GetTickCount64`），同时将 `mapConcurrent` 的互斥锁统一到 `TynelOsMutex`。
- **网络**：在 `c99_net.h` 中实现完整 Winsock2 支持（`InitOnceExecuteOnce` + `WSAStartup`、`SOCKET`、`closesocket`、`WSAPoll`、`ioctlsocket(FIONBIO)`、`SD_BOTH`/`SD_SEND`、`WSAGetLastError`/`FormatMessageA`）。
- **文件系统与进程**：在 `c99_natives_sys.h` 中为全部 18 项 `@tynel/fs` 原语提供 Win32 UTF-16 实现与 POSIX 风格错误码映射（`ENOENT`/`EISDIR`/`ENOTDIR`/`EEXIST`/`EACCES`/`ENOTEMPTY`），为 `@tynel/process` 提供 `CreateProcessW` 管道重定向与超时控制及 `GetEnvironmentVariableW`/`GetEnvironmentStringsW`。
- **UTF-8 I/O 边界**：Windows `main()` 入口启用 `_O_BINARY`、`SetConsoleOutputCP(CP_UTF8)`、`SetConsoleCP(CP_UTF8)`，并通过 `CommandLineToArgvW` + `WideCharToMultiByte(CP_UTF8)` 保持 UTF-8 参数与输出无损。
- **跨平台验证说明**：本机环境为 `darwin/arm64`（Apple clang 21.0.0），未安装 MinGW 交叉编译器；Windows C99 路径已按严格 ISO C99 + Win32/MinGW-w64 API 规范核对，完整 Windows AMD64 实机编译与执行由 GitHub Actions `windows-latest` 矩阵自动验证。

### 2.3 生命周期不变量与任务计数竞态修复（26.3）
- 2×2 生命周期差分测试捕获到 C99 后端在 `await taskAwait(lone)` 返回后瞬时报告 `activeTasks=1`（而 GoFork 为 `0`）的竞态缺陷。
- 修复方案：在 `TynelGCState` 中将 `user_tasks`（面向 `runtimeStats().activeTasks`）与 `active_tasks`（面向 GC 后台工作线程安全检查）解耦，并在 `taskSpawn`/`taskGroupSpawn` 的 worker 中严格于 `tynel_promise_settle_*` / `tynel_os_cond_broadcast` 之前执行 `tynel_user_task_leave()`，建立清晰的 happens-before 边界。

### 2.4 回归语料库与 SEMA 代数健全性（26.4）
- 语料 `000001`：Stage 26.1 确定性从左到右函数实参求值顺序。
- 语料 `000002`：C99 `-O2` 下 `setjmp`/`longjmp` 跨 `try`/`catch`/`finally` 局部变量保真。
- 语料 `000003`：泛型 + 条件/`infer` + 对象交叉 + 递归判别联合 `NumTree` + 类继承 `ScaledBox extends Box` + `using` LIFO 释放组合。
- SEMA 代数属性测试（`TestSemaAlgebraicSubtypingProperties`）：覆盖自反性、传递性及严格偏序负例、函数参数逆变与返回值协变及负例、联合/交叉分配律与投影律及负例、递归类型结构等价与失配负例。

## 3. 验收结论

本阶段全部 6 个工作包（26.0 – 26.5）均已完成并通过本地全量门禁验证，冻结的 `tynel-lang/1.0` / `tynel-nir/7` / `tynel-runtime-abi/4` 契约在 Default/SEMA × GoFork/C99 2×2 矩阵下语义完全一致，具备进入 GitHub Actions 四平台实机认证的条件。
