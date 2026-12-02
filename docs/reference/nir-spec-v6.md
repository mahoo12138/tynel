# NIR Schema 6 长期稳定契约规范（`tynel-nir/6-frozen`）

- **契约标识**：`tynel-nir/6-frozen`
- **协议版本**：`schemaVersion = 6`（`Frozen = true`）
- **历史兼容范围**：`schemaVersion = 1..6`（经由 `nir.Migrate` 确定性无损迁移至版本 `6`）
- **状态**：自 Stage 9（S9.5）起冻结

## 1. 定位与边界

NIR（Native Intermediate Representation）是 Tynel 前端与原生后端之间唯一的交接契约：

1. 前端（`compiler/frontend`、`compiler/sema`、`compiler/capability`、`compiler/lower`）将 TypeScript 程序降低为符合本规范的 JSON 文档，不向后端传递任何 `tsgo` 或 AST 指针。
2. 原生后端（`compiler/backend` 及其具体实现，如 `gofork`、`c99`）只消费经过 `nir.DecodeBytes` 与 `nir.Verify` 校验的 `nir.Module`，不反向依赖前端。
3. 所有数值字面量以 IEEE 754 binary64 16 位十六进制位模式（`0x` + 16 位小写十六进制）表示，确保 `-0`、`NaN`、`+Inf`、`-Inf` 在 JSON 往返与跨平台构建中零精度漂移。
4. 本规范只定义语言级语义、值类别、控制流、类型约束与验证规则，不规定具体后端的内存布局或垃圾回收实现；各后端的物理表示与运行时契约见 [Runtime ABI v2 规范](runtime-abi-v2.md) 与 [原生后端实现规范](backends.md)。

## 2. 版本与演进策略

- **冻结原则**：在 `schemaVersion = 6` 生命周期内，不得更改已有字段名、内置类型 ID、操作码语义或删除字段。
- **向后兼容扩展**：仅允许新增严格可选（`omitempty`）的元信息字段；任何新增操作码、新增内置类型 ID 或不兼容结构调整，必须递增 `SchemaVersion` 并在 `compiler/nir/version.go` 中实现显式 `Migrate` 迁移。
- **历史迁移链路**：
  - `v1 -> v2`：清空调试段 `Debug`。
  - `v2 -> v3`：由 `legacy.go` 将字符串类型名转换为内置类型 ID（`1..7`），并初始化非空 `Types` 切片。
  - `v3 -> v4 -> v5 -> v6`：保留既有类型表与语句/表达式节点，升级版本号并补齐非空 `Types` 切片。
  - `v0` 或 `> 6`：直接返回 `nir.version` 错误拒绝。

## 3. 类型系统编码

### 3.1 内置类型 ID（保留 `1..7`）

| ID | 常量 | 名称 | 说明 |
| --- | --- | --- | --- |
| `1` | `TypeNumber` | `number` | IEEE 754 binary64 浮点 |
| `2` | `TypeBool` | `bool` | 布尔值 |
| `3` | `TypeVoid` | `void` | 无返回值，仅允许出现在函数结果或 `Promise<void>` 元素位置 |
| `4` | `TypeString` | `string` | UTF-16 语义字符串 |
| `5` | `TypeNull` | `null` | 空值单例 |
| `6` | `TypeUndefined` | `undefined` | 未定义单例 |
| `7` | `TypeNever` | `never` | 底类型 |

### 3.2 复合类型表（`ID >= 8`）

| `kind` | 必填字段 | 说明 |
| --- | --- | --- |
| `object` | `properties`（按属性名稳定排序） | 静态结构体布局，支持递归引用与 `optional` 可选字段（类型为含 `undefined` 的联合） |
| `array` | `element` | 定型同质数组切片 |
| `list` | `element` | `@tynel/collections` 动态列表 `List<T>` |
| `map` | `key`（仅 `number`/`string`/`bool`）、`element` | 有序哈希映射 `Map<K, V>` |
| `set` | `element`（仅 `number`/`string`/`bool`） | 有序集合 `Set<T>` |
| `stringBuilder` | 无 | `@tynel/text` 可变字符串构造器 |
| `bytes` | 无 | `@tynel/bytes` 字节缓冲 |
| `error` | 无 | 内置 `Error` 及其子类统一异常表示 |
| `promise` | `element`（允许 `void`） | 异步计算句柄 `Promise<T>` |
| `tuple` | `elements`（非空） | 定长异构元组 |
| `union` | `members`（至少 2 个成员，已排序去重） | 具标签多成员联合盒值 |
| `function` | `params`、`result`（允许 `void`） | 一等函数与闭包签名 |
| `intersection` | `members`（保留种类名） | 前端在降低阶段已展平为规范 `object` |

## 4. 表达式操作码（30 个）

| 分类 | 操作码 |
| --- | --- |
| 字面量与绑定 | `number`、`bool`、`string`、`null`、`undefined`、`param`、`local`、`global` |
| 函数与原生调用 | `call`、`func`、`invoke`、`native` |
| 运算与转换 | `binary`（`+ - * / % & \| ^ << >> >>>`）、`unary`（`- ~`）、`not`、`compare`（`< <= > >= === !==`）、`concat`、`strlen`、`toString`、`len` |
| 对象与联合 | `field`、`is` |
| 异常与错误类 | `newError`、`errorClassId` |
| 并发与异步 | `await`、`promiseResolve`、`promiseReject`、`promiseAll`、`promiseRace`、`promiseAllSettled` |

## 5. 语句操作码（27 个）

| 分类 | 操作码 |
| --- | --- |
| 绑定与写入 | `let`（支持 `mutable`）、`set`、`setGlobal`、`setField`、`setIndex` |
| 构造与拆装箱 | `alloc`、`object`、`array`、`tuple`、`index`、`wrap`、`unwrap`、`closure` |
| 控制流 | `return`、`discard`、`print`、`if`、`short`（`&&` / `\|\|`）、`select`、`while`、`break`、`continue` |
| 异常控制流 | `throw`、`try`（支持 `catch` / `finally`）、`errorAttach`、`errorSetName`、`errorUnwrap` |

## 6. 一致性与验证要求

- **严格解码**：`nir.DecodeBytes` 禁止未知字段、禁止尾随 JSON 数据，并施加节点与深度预算（`DefaultLimits`）。
- **确定性编码**：`nir.EncodeBytes` 产出的字节流经由 `DecodeBytes -> EncodeBytes` 往返必须逐字节一致。
- **语义验证**：`nir.Verify` 独立于解码器校验入口函数存在性（`entry` 必须为无参 `void` 函数）、声明唯一性、类型引用有效性、变量可变性、`break`/`continue` 循环目标、`await` 操作数必须为 `Promise<T>` 且与结果类型一致、以及非 `void` 函数所有路径必有返回值。
- **一致性测试套件**：由 `compiler/nir/conformance_test.go` 锁定上述全部不变量，作为每次提交的必过门禁。
