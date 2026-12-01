# S7.3 验收报告：`class` 基础（构造函数、字段、方法、访问控制与 `implements`）

## 1. 交付范围与架构落地

S7.3 在不破坏既有 NIR Schema 5 契约与 `tynel-stdlib/1` 兼容性的前提下，完成了 TypeScript `class` 基础子集的端到端原生编译闭环：

- **NIR 与 Go Fork**：
  - `compiler/nir/{nir.go,codec.go,verify.go}` 新增对象零值堆分配语句 `OpAlloc` 与 `Global.Mutable` 标志（可变全局槽位允许在任意函数内多次 `OpSetGlobal`，只读全局槽位保持既有初始化单写约束）。
  - `toolchain/go/overlay/cmd/compile/internal/tynel/{lower.go,nir.go}` 新增 `alloc` 语句降级（`irNewAlloc`），补丁集摘要保持 `3f89234a7010` 不变，零上游 `src/runtime`/`cmd/link`/`cmd/asm` 补丁。
- **前端适配层、事实校验与多模块合并**：
  - `bridge/tsgo/_adapter/facts.go` 新增顶层 `ClassDeclaration` 事实提取，过滤对象类型属性中的 `ast.SymbolFlagsMethod`，并将多态 `this` 类型参数（`IsThisType()`）解析为其所属类的实例对象类型。
  - `compiler/frontend/{facts.go,validate.go}` 新增 `DeclClass`、`DeclConstructor`、`DeclMethod`、`DeclField`、`DeclStaticField` 及 `Owner`/`Static`/`ParamProperty` 字段校验。
  - `compiler/merge/merge.go` 在多模块合并阶段重映射 `Owner`，支持跨模块 `export class` 与命名/命名空间导入。
- **能力检查与降级**：
  - `compiler/capability/{classes.go,capability.go,errors.go}` 实现类声明校验、构造器与方法实参核对、静态字段读写校验、`this` 作用域校验、未绑定方法逃逸守卫（`cap.unbound-method`），并拒绝 `extends`、泛型类、`abstract`、`get`/`set`、`#private`（`cap.unsupported-syntax`）。
  - `compiler/lower/{classes.go,lower.go,errors.go,closures.go,syntax_modules.go}` 将构造器降级为 `$cls$<id>$<Name>$ctor`（严格遵循「`OpAlloc` → 参数默认值/解构 → 参数属性写入 → 实例字段初始化 → 构造器主体（裸 `return;` 返回 `$this`）→ 返回 `$this`」顺序），实例方法以 `$this` 为首参，静态字段按声明顺序在模块初始化体中初始化，支持箭头函数词法捕获 `this` 与联合类型默认参数重装箱。

## 2. 自动化验证结果

| 验证项 | 命令 | 结果 |
| --- | --- | --- |
| Go Fork 重建与内部单测 | `./tools/toolchain/build-fork && ./tools/toolchain/build-fork --test-fork` | 通过（9/9，补丁集 `3f89234a7010`） |
| 全量 `compiler`/`runtime`/`internal` 单测 | `go test -count=1 ./compiler/... ./runtime/... ./internal/toolchain ./internal/archtest` | 通过（18 `compiler` + 14 `runtime` + 2 `internal` 包） |
| 4 目标 `CGO_ENABLED=0` 运行时交叉编译 | `GOOS=... GOARCH=... CGO_ENABLED=0 go build ./runtime/...`（`darwin/arm64`、`linux/arm64`、`linux/amd64`、`windows/amd64`） | 4/4 通过 |
| Go 后端桥接套件 | `./bridge/go/check` | 26/26 通过 |
| `tsgo` 前端与 CLI 套件 | `./bridge/tsgo/check` | 全部通过 |
| 原生与自举回归套件 | `go test -p 1 -count=1 ./tests/native ./tests/bootstrap` | 通过 |
| Stage 7 端到端套件（S7.1–S7.3） | `go test -v -count=1 -run 'TestS71\|TestS72\|TestS73' ./tests/source` | 14/14 通过（含 Node.js 实时差分、跨模块 `export class`、`GOGC=1` 压测与 11 项负向用例） |
| 空白与格式检查 | `git diff --check` | 通过（零警告） |

## 3. 边界确认

- **已覆盖**：顶层与 `export class`、构造器与参数属性（`public`/`private`/`protected`/`readonly`）、字段初始化顺序、构造器 `throw` 异常展开、实例/静态方法与 `this`、可变与 `readonly` 静态字段、箭头函数捕获 `this`、递归类、`implements Interface` 静态校验、跨模块 `export class` 与命名空间导入、`cap.unbound-method` 防逃逸守卫。
- **留待后续切片**：`extends` 单继承、`super`、`abstract class`、`instanceof` 与自定义 `Error` 子类（`S7.4`）；`get`/`set` 访问器、泛型类、类表达式与装饰器。
