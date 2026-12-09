# Tynel 语言版本与兼容性政策

> 状态：**生效（Stage 24 冻结基线）**
> 基线契约：`tynel-lang/1.0` · `tynel-nir/7` · `tynel-runtime-abi/4` · `tynel-native-abi/1` · `tynel-stdlib/1`
> 关联文档：[ADR 0011](../decisions/0011-stage-24-language-and-abi-stabilization.md)、[语言语义索引](semantics/README.md)、[兼容性矩阵](compatibility.md)、[标准库公共 API 契约](../stdlib/api-contracts.md)

## 1. 语义化版本规则（`tynel-lang`）

Tynel 语言规范与工具链遵循语义化版本（`MAJOR.MINOR.PATCH`），以 Stage 24 冻结的 **`1.0.0`** 作为首个稳定语言基线：

| 版本位 | 允许的变更范围 | 兼容性承诺 |
| --- | --- | --- |
| `PATCH`（`1.0.x`） | 编译器/运行时缺陷修复、双后端一致性修复、性能与诊断措辞优化 | **严格向后兼容**：不破坏合法源码编译结果，不改动 NIR/ABI 布局与既有退出码 |
| `MINOR`（`1.x.0`） | 向后兼容的语法/类型/标准库增补、新诊断码、可选 NIR 扩展或可无损迁移的 Schema 升级 | **向后兼容**：既有 `1.0+` 合法源码在无需修改的情况下继续编译并保持相同可观察行为 |
| `MAJOR`（`x.0.0`） | 破坏性语言语义变更、移除已弃用 API、不兼容的 NIR/Runtime/Native ABI 变更 | **允许受控破坏**：必须先经 ADR 决策、提供完整弃用窗口与迁移指南 |

## 2. 核心语言语义稳定性分级

1. **已冻结（Frozen）**：在 `docs/language/semantics/README.md` §2 登记为「已定义」的领域（含数值/UTF-16 字符串、对象/数组/元组、联合缩窄、一等类与构造器模型、泛型/类/闭包/异步组合语义、错误与栈展开、DRF-SC 并发内存模型）受 `1.0` 兼容性承诺保护。
2. **明确拒绝边界（Capability Rejected）**：当前以 `cap.*` 拒绝的语法/动态特性（如 `eval`、`with`、`any`、`var`、`Proxy`）可在未来 `MINOR` 版本中按 ADR 逐步开放；从「拒绝」演进为「支持」不视为破坏性变更。
3. **未定义 / 实验性（Experimental）**：未在语义索引 §2 登记或显式标记为实验性的行为不得作为兼容性依赖。

## 3. NIR Schema 兼容与迁移窗口

- `tynel-nir/7` 已在 Stage 24 正式冻结（`compiler/nir/version.go`: `Frozen = true`, `FrozenSchemaVersion = 7`）。
- 解码器承诺对 `Schema 1..7`（`MinReadableSchemaVersion = 1`）提供无损读取与确定性迁移，并由 `compiler/nir/conformance_test.go` 持续门禁。
- 未来引入 `tynel-nir/8+` 时：
  - 必须先撰写 ADR 说明变更理由与迁移映射；
  - 必须为上一个冻结主版本（及所有仍处于支持窗口的历史版本）提供确定性 `Migrate` 规则；
  - 旧 Schema 的读取支持窗口不少于 **2 个 `MINOR` 版本周期或 12 个月**（取较长者）。

## 4. Runtime ABI 与 Native ABI 弃用周期

### 4.1 Runtime ABI（`tynel-runtime-abi/4`）
- `tynel-runtime-abi/4`（`compiler/abi/v4.go`: `FrozenV4 = true`）是 GoFork 与 C99 双后端共同遵守的冻结布局契约，固定对象头、UTF-16 字符串、切片、闭包、类元数据/构造器描述符、容器句柄、错误结构体及退出码 `0..8`。
- 不得在 `tynel-runtime-abi/4` 内变更既有字段偏移、类型或退出码含义；新增不兼容布局必须递增主版本至 `tynel-runtime-abi/5` 并经 ADR 批准。

### 4.2 Native ABI（`tynel-native-abi/1`）与标准库（`tynel-stdlib/1`）
- `tynel-native-abi/1` 下的 17 个 `@tynel/*` 模块与全部原生绑定遵循**只增不删、只扩不破**原则：
  - 不得修改既有导出函数的参数个数、类型签名、返回值类型或副作用分类；
  - 弃用符号须在文档与工具链诊断中标记 `deprecated`，并至少保留 **2 个 `MINOR` 版本或 1 个完整 `MAJOR` 周期** 后方可在新 `MAJOR` 版本移除。

## 5. 诊断码与进程退出码稳定性

- **进程退出码 `0..8` 永久冻结**：
  `0` 成功 · `1` 源码错误 · `2` CLI 用法错误 · `3` 能力限制 · `4` 环境缺失 · `5` 内部故障 · `6` 数据错误 · `7` 断言失败 · `8` 未捕获异常。
- **稳定诊断码前缀**：`cap.*`、`sema.*`、`nir.*`、`lower.*`、`host.*`、`cli.*` 的机器可读码不得在 `PATCH`/`MINOR` 版本中静默删除或改变错误分类；面向人类的中文/英文文案可优化，不作为严格字符串契约。

## 6. 上游依赖升级评估流程（`typescript-go` 与 Go 工具链）

升级上游前端（当前 `typescript/v7.0.2`）或 Go 工具链（当前 `go1.27.3`）时，必须完成以下闭环检查后方可合入主分支：

1. **锁文件与补丁核验**：更新上游锁文件，执行 `./tools/toolchain/prep` 与 `sync-check`，确认所有 overlay 与 patch 干净应用、无未登记漂移。
2. **双检查器与双后端一致性门禁**：运行 `go test ./tests/conformance/...`（覆盖全部 13 域、`default` + `sema` 双检查器及 GoFork + C99 双后端）及 `go test ./internal/archtest/...`。
3. **语法与发布清单零漂移门禁**：运行 `go run ./tools/grammar-inventory --check` 与 `go run ./tools/release-manifest --check`。
4. **兼容性影响披露**：若上游类型检查收紧影响既有合法 Tynel 源码，须在 ADR 与版本发布说明中给出受影响模式与迁移步骤。
