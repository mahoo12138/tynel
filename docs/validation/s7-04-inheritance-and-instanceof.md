# S7.4 验收报告：单继承 `extends`、`super`、`abstract class`、`instanceof` 与自定义 `Error` 子类

## 1. 交付范围与架构落地

S7.4 在 S7.3 类基础语义之上，完整交付单继承体系与自定义 `Error` 子类支持，保持零业务 `.go` 源码生成、零内置 JS 引擎、零 `reflect` / `unsafe.Pointer`、100% Go GC 指针可见性以及 Go Fork 上游 `src/runtime` / `cmd/link` / `cmd/asm` 零补丁：

- **运行时与 NIR / Go Fork 扩展**：
  - `runtime/tynelrt/unwind.go` 与 `bridge/go/support/support.go` 为 `tynelrt.Error` 增加 `classID int32`（`0`=`Error`、`1`=`TypeError`、`2`=`RangeError`、`3`=`SyntaxError`、`4`=`ReferenceError`、`>= 100` 为用户 `Error` 子类 `100 + cls.ID`）与 GC 可见的 `payload any`，提供 `ErrorClassID`、`ErrorAttach`、`ErrorSetName`、`ErrorPayload` 四个单行支持函数。
  - `compiler/nir/{nir.go,codec.go,verify.go}` 与 Go Fork overlay（`toolchain/go/overlay/cmd/compile/internal/tynel/{goir_adapter.go,types.go,lower.go}`）新增 `OpErrorClassID`、`OpErrorAttach`、`OpErrorSetName` 与 `OpErrorUnwrap`，通过 Go 1.27 `ir.NewTypeAssertExpr` 完成类型安全解包；Go Fork 补丁集摘要保持 `3f89234a7010` 不变。
- **前端适配、事实校验与跨模块合并**：
  - `bridge/tsgo/_adapter/facts.go`、`compiler/frontend/{facts.go,validate.go}` 与 `compiler/merge/merge.go` 提取并跨模块重映射 `Abstract`、`BaseClass`、`BaseModule`、`BaseName`，开放 `SuperKeyword` 与 `instanceof`，保留 `catch (e)` 在 `instanceof` 分支内的控制流窄化类型，通过 `declByNode` 精确绑定构造器参数属性在函数体内的符号引用，并过滤内置 `bundled:` 声明库中的 `Error.cause?: unknown` 以避免污染自定义 `Error` 子类对象形状。
- **能力检查与降级**：
  - `compiler/capability/{classes.go,capability.go,errors.go}` 开放单继承校验、`abstract`、`super(...)` / `super.method(...)`、`instanceof`、子类向父类与 `Error` 的向上转型（含三元表达式与 `===`）以及自定义 `Error` 子类 `throw`。
  - `compiler/lower/{types.go,classes.go,lower.go}` 对继承树分配统一 `TypeKindObject` 布局（隐藏 `$classId`、`Error` 子类 `$err` 与树内字段并集，独立无继承类保持 S7.3 零开销布局），实现严格按 ECMA-262 顺序执行的 `$init` / `$ctor`、基于 `$classId` 的受控静态虚分派 `$vcall$`、`super.method(...)` 静态祖先分派、`instanceof`（继承树、联合类型、内置 `Error` 与自定义 `Error` 子类），以及自定义 `Error` 子类附件挂载与 `OpErrorUnwrap` 窄化读取。

## 2. 自动化验证矩阵

| 验证项 | 命令 | 结果 |
| --- | --- | --- |
| 编译器、运行时、工具链与架构守护单测 | `go test -count=1 ./compiler/... ./runtime/... ./internal/toolchain ./internal/archtest` | 全部通过（含 `internal/toolchain` 黄金快照同步） |
| S7.1 – S7.4 源码、Node.js 实时差分、跨模块与 `GOGC=1` 压测 | `go test -v -count=1 ./tests/source -run 'TestS71\|TestS72\|TestS73\|TestS74'` | 20/20 全部通过 |
| Go Fork 编译器自测 | `./tools/toolchain/build-fork --test-fork` | 9/9 通过（补丁集 `3f89234a7010`） |
| 运行时四目标无 CGO 交叉编译 | `CGO_ENABLED=0 GOOS=... GOARCH=... go build ./runtime/...` | `darwin/arm64`、`linux/arm64`、`linux/amd64`、`windows/amd64` 全部通过 |
| `bridge/go` 与 `bridge/tsgo` 全套检查 | `./bridge/go/check` 与 `./bridge/tsgo/check` | 全部通过 |
| 原生与自举回归套件 | `go test -count=1 ./tests/native ./tests/bootstrap` | 全部通过 |
| 格式与空白检查 | `git diff --check` | 无警告、无尾随空白 |

## 3. 新增 S7.4 测试覆盖（`tests/source/inheritance_test.go`）

- `TestS74InheritanceVirtualAndSuperNodeDiff`：三级单继承（`abstract class Shape` → `Rect` → `Square` → 省略构造器的 `UnitSquare`）、`super(...)` 初始化顺序、`super.describe()` 静态祖先分派、多态数组 `Shape[]` 虚方法分派、引用身份 `===`、`instanceof`（继承树与 `Shape | string` 联合），并与 Node.js 逐字节输出一致。
- `TestS74CustomErrorSubclassAndNodeDiff`：`class AppError extends Error` 与 `class ValidationError extends AppError`、自定义字段与覆写方法、`this.name` 设置、`try`/`catch` 中逐级 `instanceof` 窄化及内置 `TypeError`/`Error` 区分，并与 Node.js 逐字节输出一致。
- `TestS74UncaughtCustomErrorExit8`：未捕获自定义 `Error` 子类逃逸时以退出码 `8` 终止并输出 `Uncaught` 诊断。
- `TestS74CrossModuleInheritance`：跨模块 `export abstract class Vehicle` 与 `export class DomainError extends Error` 继承、构造器参数属性传入 `super(...)`、跨模块虚分派与 `instanceof` 窄化。
- `TestS74InheritanceGCStress`：`GOGC=1 GOMAXPROCS=1` 下高频分配继承树对象与自定义 `Error` 子类，与 Node.js 输出一致。
- `TestS74InheritanceNegativeRejects`：验证源码错误退出 `1`（实例化抽象类、未实现抽象方法、`super()` 前访问 `this`、派生类漏写 `super()`）与能力限制退出 `3`（继承内置非 `Error` 类 `Array<number>`、`instanceof` 右侧为普通函数）。

## 4. 明确留待后续切片的边界

- 多继承、mixin、`get`/`set` 访问器、泛型类 `class Box<T>`、类表达式、ES 私有字段 `#private` 与装饰器不在 S7.4 范围内，继续按能力限制稳定拒绝。
