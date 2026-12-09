# Tynel 并发内存模型规范

> 状态：**已定义（Stage 24 冻结基线）**
> 生效版本：`tynel-lang/1.0` · NIR Schema `7` · Runtime ABI `v4`
> 关联文档：[语言语义索引](README.md)、[异步与结构化并发规范](async-concurrency.md)、[Runtime ABI 规范](../../reference/runtime-abi.md)

## 1. 目标与核心原则

Tynel 的并发内存模型定义在多个异步任务（`async` 函数、`Task<T>`、`TaskGroup`）并发执行时，一个任务对共享内存（对象字段、数组元素、静态字段、装箱闭包变量及原子对象）的写入何时**保证对另一个任务可见**。

本模型遵循 **DRF-SC（Data-Race-Free implies Sequential Consistency）** 原则：
- 任何**无数据竞争**的 Tynel 程序，在 GoFork 与 C99 双后端上都表现出与某种全局顺序一致（Sequentially Consistent）交错执行等价的可观察行为；
- 程序员必须通过本文定义的同步原语建立明确的 **Happens-Before（先行发生）** 偏序，而不得依赖底层 Go 调度器实现、线程亲和性或硬件弱序特性。

## 2. 内存位置与访问分类

以下实体构成 Tynel 的共享可变内存位置：
- 对象与类实例的可变字段（含 `#private` 字段）；
- 数组元素与 `List<T>` / `Map<K, V>` / `Set<T>` 内部状态；
- 类静态可变字段；
- 被多个闭包共享的装箱 `let` 局部存储单元；
- `@tynel/sync` 提供的 `AtomicInt` 与 `AtomicBool` 实例。

原始标量（`number`、`boolean`、`undefined`、`null`）与不可变 `string` 按值语义或不可变内容语义传递，不存在内容级别的数据竞争。

## 3. Happens-Before（先行发生）偏序规则

记 $A \prec B$ 表示事件 $A$ 先行发生于（happens-before）事件 $B$。$\prec$ 满足传递性（若 $A \prec B$ 且 $B \prec C$，则 $A \prec C$）。

### 3.1 程序顺序与初始化
1. **单任务程序顺序**：在同一任务/异步帧内，按 Tynel 源码求值顺序先执行的读写事件 $\prec$ 后执行的读写事件。
2. **模块初始化**：若模块 $A$ 导入模块 $B$，则模块 $B$ 初始化函数 `__init$B` 内的全部写入 $\prec$ 模块 $A$ 的顶层初始化代码及程序入口执行。

### 3.2 异步任务与 `Promise<T>`
3. **任务派生（Spawn）**：调用 `async` 函数、`taskSpawn` / `taskSpawnWithToken` 或 `taskGroupSpawn` 之前的全部内存操作 $\prec$ 被派生任务体的第一条指令。
4. **任务汇合（Await / Join）**：异步函数体执行完毕（`return` 或抛出异常）之前的所有写入 $\prec$ 对应 `await`、`taskAwait` 或 `taskGroupWait` 恢复执行后的代码。
5. **Deferred 落定**：调用 `deferredResolve(d, v)` 或 `deferredReject(d, err)` 之前的全部写入 $\prec$ 任何 `await deferredPromise(d)` 观测到该结果之后的读取。

### 3.3 Channel 同步（`@tynel/sync`）
6. **发送先行于接收**：向 `Channel<T>` 发送第 $k$ 条消息完成 $\prec$ 对应 `channelRecv` / `channelTryRecv` / `selectRecv` 接收到该第 $k$ 条消息完成。
7. **关闭先行于关闭观测**：调用 `channelClose(ch)` $\prec$ 接收方观测到 `recv.closed === true` 或 `channelIsClosed(ch) === true`。
8. **有界通道背压**：对于容量为 $C \ge 0$ 的通道，第 $k$ 次接收完成 $\prec$ 第 $k + C$ 次发送完成（当 $C = 0$ 时同步交会）。

### 3.4 互斥锁、读写锁、信号量、条件变量、WaitGroup 与 Once
9. **Mutex**：对同一 `Mutex` 的第 $n$ 次 `mutexUnlock(m)` $\prec$ 第 $n+1$ 次成功返回的 `mutexLock(m)` 或返回 `true` 的 `mutexTryLock(m)`。
10. **RWMutex**：写解锁 `rwMutexUnlock(rw)` $\prec$ 后续任意 `rwMutexRLock` / `rwMutexLock`；某次写锁之前所有已获取读锁的 `rwMutexRUnlock` $\prec$ 该次 `rwMutexLock` 返回。
11. **Semaphore**：`semaphoreRelease(s, k)` $\prec$ 消费该释放配额的后续 `semaphoreAcquire` / `semaphoreTryAcquire`。
12. **Cond**：`condSignal` / `condBroadcast` 必须在持有对应 `Mutex` 的临界区内协同条件谓词使用；可见性通过关联 `Mutex` 的解锁/加锁边建立。
13. **WaitGroup**：每次 `waitGroupDone(wg)` 之前的写入 $\prec$ 对应计数归零后 `waitGroupWait(wg)` 的返回。
14. **Once**：`onceDo(o, fn)` 中唯一执行的那次 `fn()` 完成 $\prec$ 所有并发或后续 `onceDo(o, ...)` 调用的返回。

### 3.5 原子操作（`AtomicInt` / `AtomicBool`）
15. **顺序一致性（SeqCst）**：所有 `atomicInt*` 与 `atomicBool*` 操作（`Load`、`Store`、`Add`、`Swap`、`CompareAndSwap`）均按 **Sequential Consistency** 语义执行，存在一个与各任务程序顺序一致的全局全序；同一原子对象上的写操作 $\prec$ 读取到该写入值的后续原子读/RMW 操作，从而可安全作为发布-订阅（publish-subscribe）同步标志保护非原子对象字段的可见性。

## 4. 数据竞争定义与未定义边界

- **数据竞争（Data Race）**：两个不同任务对同一非原子内存位置执行访问，其中至少一个是写入，且两者之间不存在 $\prec$ 偏序关系。
- **契约边界**：
  - 无数据竞争程序在 GoFork 与 C99 双后端下保证完全一致的可见性与结果；
  - 含有数据竞争的程序属于未定义行为（不保证 64 位 `number` 或对象指针写入不撕裂，也不保证编译器不重排无同步保护的普通字段读写）；
  - 同步原语句柄（`Mutex`、`Channel`、`AtomicInt` 等）在 `Destroy` 之后不得再被任意任务访问。

## 5. GC 可见性与后端实现隔离

- 跨任务传递的对象引用、闭包捕获环境、数组与 `Promise` 载荷必须在整个活跃期内对运行时内存管理系统（Go GC 或 C99 运行时分配器）精确可见；
- GoFork 后端借助 Go 内存模型（`sync`/`sync/atomic`/`chan`）实现上述规则，C99 后端借助 C11 `<stdatomic.h>`（`memory_order_seq_cst`）与 POSIX/受控同步原语实现等价规则；两者均须通过统一一致性测试套件验证。

## 6. 验证用例

- `tests/conformance/concurrency/channel-mutex-atomic/`：Channel、TaskGroup 与 AtomicInt 基础并发一致性。
- `tests/conformance/concurrency/async-sync-parity/`：`@tynel/async` 与 `@tynel/sync` 全量原语双后端对拍。
- `tests/conformance/concurrency/memory-model-happens-before/`：显式验证 Spawn/Await、Mutex、Channel、WaitGroup、Once 与 Atomic SeqCst 跨任务非原子对象写入的 Happens-Before 可见性。
