# S6B.3 规格：模块级 `const` 读取与模块 `Globals`

- **任务编号**：`S6B.3`
- **关联 ADR**：[ADR 0006 — Bootstrap Readiness 语言子集与标准库补齐](../../decisions/0006-bootstrap-readiness-language-and-stdlib.md)
- **状态**：已实现并验证

## 1. 背景与目标

在 S6B.2 之前，Tynel 将模块级 `const` 仅降低为入口函数（`main` / `__init`）内的局部值，并在能力检查（`cap.module-const-in-function`）、模块符号表（`module.captured-variable`）和降低阶段（`lower.module-const-in-function`）全面禁止函数体读取模块级 `const`。这导致状态表、字符分类表、opcode 常量和跨模块共享配置无法在函数内直接使用。

`S6B.3` 的目标是在不引入可变全局状态（继续拒绝模块级 `let`）的前提下，通过 NIR Schema 4 的模块级 `Globals` 槽位与 `OpSetGlobal` / `OpGlobal` 节点，让本模块与跨模块函数安全读取只读的模块级 `const` 绑定，并在编译期拦截初始化期间的未初始化读取（TDZ）。

## 2. 边界与红线

1. **只读语义**：模块级 `const` 绑定本身只允许在模块初始化阶段（`main` 或 `__init`）按源码与依赖拓扑顺序通过 `setGlobal` 写入一次；函数体内严禁重新赋值（保留 `cap.assign-immutable`）。
2. **继续拒绝模块级 `let`**：顶层 `let` 仍报 `cap.module-let`。
3. **支持的类型**：覆盖当前可执行值类型的全部范围（`number`、`boolean`、`string`、静态 `object`、`array`、`List<T>`、`tuple`、可空 `union`、`function` 值）。
4. **保持对象/引用身份**：模块级 `const` 仅在初始化阶段求值一次并写入全局槽位；本模块与跨模块函数读取同一 `const` 时看到同一个对象/列表/数组引用，不重复求值初始化表达式。
5. **TDZ 编译期拦截**：若模块初始化表达式直接读取尚未初始化的 `const`，或调用了直接/间接读取尚未初始化 `const` 的函数（含作为实参传入被调函数的回调），必须在编译期报错拒绝，不产生静默零值读取。
6. **架构红线**：零业务 `.go` 代码生成、零 JS 引擎嵌入、零上游 `src/runtime` / `cmd/link` / `cmd/asm` 补丁、Go GC 对全局槽位中的指针完全可见、4 平台 `CGO_ENABLED=0` 构建兼容。

## 3. NIR Schema 4 扩展

### 3.1 模块全局表

在 `nir.Module` 新增可选字段 `Globals []Global`（JSON 字段名 `globals`，`omitempty`）：

```json
{
  "name": "m0$config",
  "type": 8,
  "pos": { "file": "config.ts", "line": 1, "column": 1 }
}
```

- `name`：模块内唯一非空槽位名；单文件模块直接使用源码名，多文件合并模块使用 `m<index>$<name>` 前缀避免同名冲突。
- `type`：合法的值类型 ID（不可为 `void` / `null` / `undefined` / `never`）。

### 3.2 新增节点

- **语句 `setGlobal` (`OpSetGlobal`)**：
  - 允许字段：`op`、`name`、`value`、`pos`。
  - 约束：不允许出现在 `prelude`（`short.right`、`select.then`/`else`、`while.condPre`）中；仅允许出现在 `Entry` 或 `__init` 初始化函数中；每个全局槽位最多被 `setGlobal` 写入一次；`value` 类型必须与 `Globals[name].Type` 一致。
- **表达式 `global` (`OpGlobal`)**：
  - 允许字段：`op`、`name`、`pos`。
  - 约束：`name` 必须已在 `Module.Globals` 中声明，表达式类型为 `Globals[name].Type`。

## 4. 编译器与后端设计

1. **`compiler/nir`**：扩展 `Module.Globals`、`OpGlobal`、`OpSetGlobal`，补齐 `codec.go` 形状检查与 `verify.go` 语义验证。
2. **`compiler/capability`**：
   - 移除对本模块 `DeclConst` 的 `cap.module-const-in-function` 拒绝。
   - 放开函数体内对跨模块 `const` 的 `crossModuleUse` 读取；在 `anonymousCapture` 中排除 `DeclConst`（无闭包环境需求）。
   - 新增模块初始化 TDZ 静态检测（`cap.const-tdz`），拦截初始化期间对未初始化 `const` 的直接或经函数调用传递读取。
3. **`compiler/modules`**：移除 `rejectCapturedModuleValues` 对模块 `const` 的一刀切拦截（函数读取模块 `const` 改为合法，跨模块引用仍由 `merge` 重映射为全局声明 ID）。
4. **`compiler/lower`**：
   - 在降低函数体前，按模块初始化顺序预注册所有顶层 `DeclConst` 到 `Module.Globals` 与 `lowerer.globals`。
   - `initBody` 使用 `OpSetGlobal` 写入模块 `const`，并记录调试信息。
   - `identifier` 与 `storageValue` 统一将 `DeclConst` 降低为 `OpGlobal`（保留 `narrowedRead` 缩窄拆箱）。
   - 在 `Lower` 与 `LowerMerged` 中执行跨函数/跨模块 TDZ 兜底检查（`lower.const-tdz`）。
5. **Go Fork 后端（`toolchain/go/overlay/cmd/compile/internal/tynel/`）**：
   - `nir.go` 解码 `globals` 字段。
   - `goir_adapter.go` 新增 `irCreateGlobal`（`ir.NewDeclNameAt(pos, ir.ONAME, sym)` + `ir.PEXTERN` + `target.Externs`）。
   - `inject.go` 为 `m.Globals` 创建带 `_tynel_g_` 前缀的包级全局变量，传入 `buildBody`。
   - `lower.go` 支持 `setGlobal` 语句（`irNewAssign`）与 `global` 表达式（直接返回全局 `*irName`）。

## 5. 验收标准

- **正向验收**：
  - 单文件函数内读取模块级 `const`（标量、字符串、静态对象、数组、`List<T>`、联合、函数值、由函数调用初始化的常量表）运行输出正确，且多次读取保持引用身份一致。
  - 多文件跨模块 `export const` 在导入模块和本模块函数内可读，遵循依赖拓扑初始化顺序且只初始化一次。
  - 无捕获箭头函数/函数表达式可读取模块级 `const`。
- **负向验收**：
  - 模块级 `let` 仍报 `cap.module-let`。
  - 函数内尝试重新赋值本模块或跨模块 `const` 被拒绝。
  - 模块初始化期间直接或经函数间接读取尚未初始化的 `const` 被编译期 TDZ 检测拒绝。
- **回归验收**：Go Fork 测试、`go test ./...`、`./bridge/go/check`、`./bridge/tsgo/check` 全部通过。
