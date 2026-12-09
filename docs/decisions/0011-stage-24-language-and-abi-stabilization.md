# ADR 0011：Stage 24 核心语言语义、NIR Schema 7 与 Runtime ABI v4 正式冻结

- 状态：**已采纳（2026-12-09）**
- 里程碑：Stage 24 — Language Stabilization
- 关联：[ADR 0009](0009-first-class-classes-rfc.md)、[ADR 0010](0010-nir-schema-7-and-runtime-abi-v3.md)、[一等类与构造器模型](../language/semantics/classes-and-constructors.md)、[组合语义规范](../language/semantics/compositional-semantics.md)、[并发内存模型](../language/semantics/memory-model.md)

## 1. 背景

在 Stage 23 完成一等类值、构造器类型、动态类表达式与双后端（GoFork + C99）全链路打通后，Tynel 已具备完整的 TypeScript 子集核心语言面、独立语义检查器（SEMA）、结构化并发与同步原语以及双原生后端。此时需要正式冻结核心语言语义、NIR 中间表示与跨后端 Runtime ABI，为长期版本兼容与外部生态演进提供稳定契约。

## 2. 决策

### 2.1 冻结 NIR Schema 7（`tynel-nir/7`）
- 在 `compiler/nir/version.go` 中将 `Frozen` 置为 `true`，并将 `FrozenSchemaVersion` 升级为 `7`。
- `compiler/nir` 承诺对历史版本 `Schema 1..6` 保持无损读取与确定性迁移至 `Schema 7`（`MinReadableSchemaVersion = 1`）。
- 任何后续破坏既有操作码/类型编码的变更必须通过新 ADR 递增 `SchemaVersion` 至 `8`，不得在 `tynel-nir/7` 内部静默修改既有字段含义。

### 2.2 稳定并统一跨后端 Runtime ABI v4（`tynel-runtime-abi/4`）
- 在 `compiler/abi/v4.go` 中标记 `FrozenV4 = true`，固定以下跨后端中立内存布局与退出语义：
  - 标量、UTF-16 `TynelString`、`TynelSlice`、`TynelClosure`、`TynelClassMeta`、`TynelConstructor`、`TynelError`（含 `payload`）、`TynelPromise`、`TynelAllocator`；
  - 可变容器句柄 `TynelList`、`TynelMap`、`TynelSet`、`TynelBytes`、`TynelStringBuilder`；
  - 退出码 `0`（成功）、`1`（源码错误）、`2`（CLI 用法错误）、`3`（能力限制）、`4`（环境缺失）、`5`（内部故障）、`6`（数据错误）、`7`（测试断言失败）、`8`（未捕获语言级异常）。
- `gofork` 与 `c99` 后端在 `backend.Capabilities.ABIVersion` 中统一上报 `tynel-runtime-abi/4`。

### 2.3 核心语言语义冻结范围
- **一等类与构造器模型**（`docs/language/semantics/classes-and-constructors.md`）：多层继承 `new.target`、构造器值共享静态字段存储、闭包捕获 `ClassExpression` 独立运行时 `instanceof` 身份、抽象构造器编译期拒绝。
- **泛型 × 类 × 闭包 × 异步组合语义**（`docs/language/semantics/compositional-semantics.md`）：单态化、构造器工厂、词法 `this` 与装箱变量捕获、跨 `await` 存活与 `try/catch/finally` 异常转拒绝。
- **并发内存模型**（`docs/language/semantics/memory-model.md`）：DRF-SC 契约与 15 条 Happens-Before 规则覆盖程序顺序、模块初始化、Task/Promise/Deferred、Channel、Mutex/RWMutex/Semaphore/Cond/WaitGroup/Once 及 Atomic SeqCst。

## 3. 后果与门禁

- `go test ./compiler/nir/... ./compiler/abi/... ./internal/backend/... ./internal/archtest/...` 将持续门禁 `Frozen == true`、`FrozenSchemaVersion == 7`、`FrozenV4 == true` 以及双后端 ABI 对齐。
- 后续语言版本演进与弃用周期遵循 `docs/language/versioning-policy.md`。
