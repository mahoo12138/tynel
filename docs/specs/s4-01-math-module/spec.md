# S4.1 `@tynel/math` 与 Native ABI 基础实施规格

> 状态：已实现并验证
> 依赖：Stage 3（`7685698`）、Runtime ABI v1（`compiler/abi`）
> 目标小节：[Stage 4 实施计划](../../plans/stage-4.md) S4.1「`@tynel/math` 与 Native ABI 基础」

## 1. 目标

引入编译器内置标准库命名空间 `@tynel/*` 的模块解析、Native ABI 注册契约，以及第一个可用标准库模块 `@tynel/math`：

```ts
import { PI, abs, floor, ceil, round, trunc, sign, sqrt, pow, min, max } from "@tynel/math";

function circleArea(r: number): number {
  return PI * pow(r, 2);
}

console.log(abs(-5));
console.log(round(-2.5));
console.log(min(3, max(-4, trunc(-1.9))));
console.log(circleArea(2));
```

必须满足以下契约：

1. **命名空间与导入形式**：
   - 支持从 `"@tynel/math"` 进行命名导入与重命名导入（如 `import { sin as mySin, PI } from "@tynel/math"`），可在模块顶层、普通函数体、箭头函数/函数表达式及泛型函数内部使用；
   - 支持单文件程序直接编译以及多文件项目中任意用户模块导入 `"@tynel/math"`；
   - 保持现有全局作用域规则：未导入时直接调用全局 `Math.sin`、`isFinite` 或 `Infinity` 仍继续报能力错误（`cap.unknown-callee` / `cap.unknown-name`），不自动注入全局 `Math`。
2. **公开常量与函数表面**：
   - 常量（8 个 IEEE 754 binary64 编译期常量，均按精确 64 位位模式降低）：
     `PI`、`E`、`LN2`、`LN10`、`LOG2E`、`LOG10E`、`SQRT1_2`、`SQRT2`；
   - 单参数函数 `(x: number): number`（17 个）：
     `abs`、`floor`、`ceil`、`trunc`、`round`、`sign`、`sqrt`、`sin`、`cos`、`tan`、`asin`、`acos`、`atan`、`exp`、`log`、`log2`、`log10`；
   - 双参数函数 `(a: number, b: number): number`（5 个）：
     `min`、`max`、`pow`、`atan2`、`hypot`。
3. **binary64 与求值顺序语义**：
   - 双参数调用的实参严格按从左到右顺序求值并先于原生调用执行；
   - `round` 采用 ECMA-262 向正无穷舍入规则并保留 `-0`（如 `round(-2.5) === -2`、`round(-0.5) === -0`、`round(0.49999999999999994) === 0`、`round(2.5) === 3`）；
   - `pow` 采用 ECMA-262 规则（如 `pow(1, NaN)` 与 `pow(±1, ±Infinity)` 返回 `NaN`，`pow(NaN, 0)` 返回 `1`）；
   - `min`、`max` 遵循 `min(+0, -0) === -0`、`max(+0, -0) === +0` 及 `NaN` 传播；
   - `sign` 遵循 `NaN -> NaN`、`±0 -> ±0`、`x < 0 -> -1`、`x > 0 -> 1`。

## 2. 非目标

- 不支持全局 `Math`、Node API 或 `node_modules` 搜索；非 `@tynel/` 开头的裸模块名继续报 `project.bare-module`。
- 不支持未注册的标准库模块名（如 `import { x } from "@tynel/nope"`），在源码检查与依赖图阶段明确报源码错误。
- 不支持默认导入（`import m from "@tynel/math"`）或命名空间导入（`import * as M from "@tynel/math"`），继续由 `tsgo` / 能力检查拒绝。
- 本切片不支持把标准库原生函数直接作为一等函数值赋值、传参或返回（如 `const f: (x: number) => number = sin;`）；如需回调包装，需写成无捕获箭头函数 `(x: number): number => { return sin(x); }`。
- `min`、`max`、`hypot` 在本切片中固定为双参数 `(a: number, b: number)`，不引入可变长剩余参数 `...values`。
- 不修改 Runtime ABI v1（`compiler/abi` 的值布局、GC 契约与错误退出边界保持不变）。
- 不允许在 NIR 或用户错误信息中出现 Go 包路径或 `math.Abs` 等 Go 内部符号名。

## 3. Native ABI 与标准库包边界

### 3.1 新建叶包 `compiler/natives`

作为 Native ABI 的唯一权威注册表，遵循 [arch_test.go](../../../internal/archtest/arch_test.go) 的分层约束，不反向依赖 `compiler/frontend`、`compiler/capability`、`compiler/lower`、`compiler/nir`、`bridge/*` 或 Go/tsgo 内部包：

- 版本标识：`Name = "tynel-native-abi"`、`Version = 1`、`VersionString() = "tynel-native-abi/1"`；
- 类型标签常量与 NIR 内置类型 ID 保持 `1..7` 对齐（`TypeNumber = 1`、`TypeBool = 2`、`TypeVoid = 3`、`TypeString = 4` 等），并在单元测试中显式断言与 `nir.Type*` 一致；
- 定义结构体：
  ```go
  type Effect string
  const EffectPure Effect = "pure"

  type Binding struct {
      ID      string   `json:"id"`
      Params  []int    `json:"params"`
      Result  int      `json:"result"`
      Effect  Effect   `json:"effect"`
      Targets []string `json:"targets"`
      Doc     string   `json:"doc,omitempty"`
  }
  ```
- 登记上述 22 个数学原语，ID 固定为 `"tynel.math.<name>"`（如 `"tynel.math.abs"`、`"tynel.math.round"`、`"tynel.math.pow"`），`Effect` 为 `"pure"`，`Targets` 为 `["darwin/arm64"]`；
- 提供 `Lookup(id string) (Binding, bool)`、`SupportsTarget(b Binding, target string) bool`、`All() []Binding`（按 ID 排序）、`Snapshot()` / `Encode()` 与 `Digest() string`（规范 JSON 的 SHA256），并提交黄金夹具 `compiler/natives/testdata/native-abi-v1.json` 防止意外破坏绑定签名。

### 3.2 新建内置标准库目录 `compiler/stdlib`

保存编译器内置的 `@tynel/*` 模块声明与导出契约，依赖 `compiler/natives` 与 `compiler/frontend`：

- 嵌入声明文件 `compiler/stdlib/declarations/math.d.ts`（`//go:embed`）；
- 为 `@tynel/math` 定义：
  - `Specifier`: `"@tynel/math"`
  - `VirtualPath`: `"/__tynel__/stdlib/math.d.ts"`
  - `Exports`:
    - 常量导出 `ExportConstant`：记录精确 `Bits string`（64 位十六进制，如 `"0x400921fb54442d18"`）、`float64` 值及 `frontend.KindNumber`；
    - 原生函数导出 `ExportNative`：关联 `NativeID`（在包初始化或单元测试中核对每一个 `NativeID` 必须存在于 `natives.Lookup` 中）；
- 提供 `IsSpecifier(spec string) bool`（前缀 `@tynel/`）、`Lookup(spec string) (*Module, bool)`、`Modules() []*Module` 与 `Digest() string`；
- 在 `stdlib_test.go` 中对照 Go `math` 常量与 `declarations/math.d.ts` 声明文本逐项核对导出清单零漂移。

## 4. 模块解析、依赖图、符号表与前端适配

### 4.1 前端适配层 `bridge/tsgo/_adapter` 与 `bridge/tsgo/consumer`

- `tyneladapter` 新增导出结构：
  ```go
  type StdlibModule struct {
      Specifier string
      FileName  string
      Source    []byte
  }
  ```
  并在 `Options` 中增加 `Stdlib []StdlibModule`。
- `Open(opts Options)`：
  - 将每份 `StdlibModule.Source` 放入 `vfstest.FromMap` 虚拟文件系统（键为 `mod.FileName`）；
  - 通过 `core.CompilerOptions.Paths` 显式映射每条 `mod.Specifier -> []string{mod.FileName}`，设置 `PathsBasePath: "/"`，使 `tsgo` 解析 `import ... from "@tynel/math"` 时直接命中内置 `.d.ts`（同时阻止扫描宿主磁盘的 `node_modules`）；
  - `.d.ts` 自动具备 `IsDeclarationFile == true`，现有 `Diagnostics()` 不会对其报错，但对用户调用处的类型不匹配、参数个数错误与未导出成员访问给出正常 TS 诊断（如 `TS2305`、`TS2345`、`TS2554`）。
- 路径归一化：`Session` 记录 `stdlibByFile[mod.FileName] = mod.Specifier`，在 `Imports()` 的 `Resolved` 以及 `Facts()` 里的 `declareImport` / `target` 均将其归一化为规范模块名 `"@tynel/math"`，避免内部虚拟路径外泄。
- `bridge/tsgo/consumer/main.go`：
  - 从 `compiler/stdlib.Modules()` 构造 `Options.Stdlib` 传入 `tyneladapter.Open`；
  - `runPipeline` 判断是否交由主命令行合并降低时，改为检查是否存在「非标准库的导入或依赖」（`hasUserDependencies(facts)`）：若单文件仅导入 `@tynel/*`，直接在宿主内执行 `lower.Lower(snapshot, facts)` 返回完整已验证的 NIR。
- `internal/host/host.go`：`hashSources` 针对 `"compiler"` 目录在忽略 `_test.go` 与 `testdata` 后同时纳入 `.d.ts` 文件哈希，保证修改声明文件时自动重建前端宿主。

### 4.2 依赖图与项目解析 `compiler/project` / `compiler/graph`

- `project.Root` 保持只接受项目根内显式相对 `.ts` 路径，所有其他裸模块继续报 `project.bare-module`。
- `graph.Graph` 新增 `Stdlib []StdlibModule`（含 `Specifier`、`SHA256`）并在 `graph.Report` 中以 `stdlib,omitempty` 输出。
- `graph.Load` 在遍历 `imports` 时先判定 `stdlib.IsSpecifier(imp.Specifier)`：
  - 未在 `stdlib.Lookup` 注册（如 `"@tynel/nope"`）：返回源码诊断 `stdlib.unknown-module`；
  - 已注册且若 `imp.Resolved != "" && imp.Resolved != mod.Specifier`：返回 `graph.resolution-mismatch`；
  - 在 `g.Edges` 记录依赖边（`From: file.Path, To: mod.Specifier, Specifier: imp.Specifier, TypeOnly: imp.TypeOnly`），并在 `g.Stdlib` 去重登记，**不将内置模块加入 `g.Files`**（因此不会走磁盘快照 `verifyFiles` 或 `front.Facts` 读取）。

### 4.3 模块符号表、初始化计划与多文件合并 `compiler/modules` / `compiler/frontend` / `compiler/merge`

- `compiler/modules`：
  - `Build` 遇到 `imp.Module` 为已知 `stdlib` 模块时，核对 `mod.Export(imp.Imported)` 是否存在（缺失报 `module.missing-export`），不报错为缺失项目模块；`Report()` 在 `Imports` 中映射为 `@tynel/math#<ExportName>`。
  - `Plan` 遇到 `dep.Module` 为已知 `stdlib` 模块时，将其边写入 `ValueEdges` / `TypeEdges`，但不要求其存在于用户 `t.Modules` 也不将其加入运行时 `__init$N` 执行顺序；`checkTypeValueMix` 继续拦截把 `import type` 导入的标准库绑定当值使用的行为（`init.type-value-mix`）。
- `compiler/frontend`：新增声明种类 `DeclStdlib DeclKind = "stdlib"`，用于合并阶段承载跨文件解析后的标准库目标。`Validate()` 对 `DeclStdlib` 允许 `Module != ""` 与 `Name != ""`。
- `compiler/merge`：
  - 为每个被任意用户单元值导入的 `(stdlibModule, exportedName)` 分配全局唯一的 `DeclStdlib` 声明加入 `merged.Facts.Declarations`；
  - 在遍历每个 `unit` 时，按本 `unit` 的 `Imports` / `References` / `Calls` 将命中标准库的节点 `Target` / `Callee.Target` 重映射到对应全局 `DeclStdlib` ID，避免多文件合并后因字节偏移 `Start` 重复而发生绑定串位或丢失别名作用域。

### 4.4 构建身份与 CLI

- `internal/build`：`Toolchain` 与 `Record` 同步记录 `StdlibSHA256`（由 `stdlib.Digest()` 计算）与 `NativeABI`（`natives.VersionString()`）。
- `cmd/tynel`：支持 `tynel dump natives` 输出 `compiler/natives.Encode()` 的 JSON 快照（`dump.go` / `source.go` 复用与 `dump abi` 一致的纯 JSON 输出与帮助文档，不影响 `tynel dump abi` 已有输出与 `runtime-abi-v1.json` 夹具）。

## 5. 能力检查

文件：`compiler/capability/capability.go`

- 提取辅助方法 `stdlibUse(n *frontend.Node, local string) (*stdlib.Module, stdlib.Export, bool)`：
  - 复用 `resolvesImport(module, exported, local)` 校验本地名确系通过本文件值导入引入；
  - 若存在同文件本地声明遮蔽（`n.Target != 0` 且解析到本地/参数声明），优先使用本地声明，不触发标准库分派。
- `identifier(n)`：
  - 当 `!ok || n.Target == 0` 且命中 `stdlibUse`：
    - 若导出为 `ExportConstant`：允许在模块初始化与任意函数体内读取；
    - 若导出为 `ExportNative`：由于本切片禁止将原生绑定直接作为函数值使用，报 `cap.unsupported-syntax`（提示直接调用或用箭头函数包装）。
- `call(n)`：
  - 当 `callee.Kind == "Identifier"` 且 `!ok || callee.Target == 0` 且命中 `stdlibUse`：
    - 若导出不是 `ExportNative`（如把常量当函数调用），报 `cap.unknown-callee`；
    - 从 `natives.Lookup(exp.NativeID)` 取得绑定签名，核对支持当前目标、实参数量一致（`cap.arg-count`），并逐个以 `c.valueNode` 与类型核对实参均为 `number`。
- 其余未变动行为：
  - 默认导入、命名空间导入继续在 `ImportDeclaration` 处按 `cap.unsupported-syntax` 拒绝；
  - 全局 `Math.*` / `isFinite` 等未经 `@tynel/math` 导入仍按 `cap.unknown-callee` / `cap.unknown-name` 拒绝。

## 6. NIR 与验证器

文件：`compiler/nir/nir.go`、`compiler/nir/codec.go`、`compiler/nir/verify.go`

- 新增表达式操作常量 `OpNative = "native"`（不破坏现有 schema 3 结构与迁移路径，作为 schema 3 增量扩展）。
- `codec.go`：
  - `checkExpr` 新增 `case OpNative`：`onlyFields(e, it.path, "function,args,type")`，要求 `e.Function != ""`、`e.Type != 0` 且 `validTypeRef(types, e.Type, true)`，并将所有 `e.Args[i]` 压入遍历栈检查深度与预算。
  - 更新默认 `bad-op` 错误提示文本包含 `native`。
- `verify.go`：
  - `exprType` 新增 `case OpNative`：
    1. 通过 `natives.Lookup(e.Function)` 查表，未知 Native ID 报 `nir.unknown-native`；
    2. 核对 `len(e.Args) == len(binding.Params)`，不符报 `nir.arg-count`；
    3. 递归检查每个实参类型，要求 `got == binding.Params[i]`，不符报 `nir.arg-type`；
    4. 核对 `e.Type == binding.Result`，不符报 `nir.result-type`；
    5. 返回 `binding.Result`。

## 7. 降低

文件：`compiler/lower/lower.go`

- 新增常量与绑定分派：
  - `lowerConstant(exp, offset)`：根据 `exp.Bits` 生成 `&nir.Expr{Op: nir.OpNumber, Bits: exp.Bits, Pos: l.pos(offset)}`；
  - `nativeCall(n, binding, sc, depth)`：构造形参类型切片并调用 `l.callArguments(args, paramIDs, sc, depth)` 按源码从左到右求值实参并收集准备语句 `pre`，随后返回 `&nir.Expr{Op: nir.OpNative, Function: binding.ID, Args: exprs, Type: binding.Result, Pos: l.pos(n.Start)}`。
- 在 `identifier` 中：若 `decl.Kind == frontend.DeclStdlib`（多文件合并路径）或命中 `l.stdlibUse`（单文件路径），为常量直接生成 `OpNumber`，为函数值报错退（正常已在 capability 阶段拦截）。
- 在 `call` 中：若 `callee` 指向 `DeclStdlib` 或命中 `l.stdlibUse`，解析 `exp.NativeID` 对应 `natives.Binding` 并调用 `l.nativeCall`。

## 8. 固定支持文件与 Go Bridge

### 8.1 `bridge/go/support/support.go`

- 为 22 个 `@tynel.math.*` 原语提供受控辅助函数 `tynelMath<Name>`（全纯 Go 实现，保持 `CGO_ENABLED=0`）：
  - `tynelMathAbs` → `math.Abs`
  - `tynelMathFloor` → `math.Floor`
  - `tynelMathCeil` → `math.Ceil`
  - `tynelMathTrunc` → `math.Trunc`
  - `tynelMathRound` → 显式实现 ECMA-262 舍入逻辑（保留 `NaN`/`±Inf`/`-0`，`[-0.5, 0)` 返回 `-0.0`，`|x| >= 2^52` 原样返回，否则比较 `x - math.Floor(x) >= 0.5`）
  - `tynelMathSign` → 显式处理 `NaN`、`-0`/`+0`、`<0 -> -1`、`>0 -> 1`
  - `tynelMathSqrt`、`tynelMathSin`、`tynelMathCos`、`tynelMathTan`、`tynelMathAsin`、`tynelMathAcos`、`tynelMathAtan`、`tynelMathExp`、`tynelMathLog`、`tynelMathLog2`、`tynelMathLog10` → 对应 Go `math.*`
  - `tynelMathMin` / `tynelMathMax` → Go `math.Min` / `math.Max`（已按规范处理 `±0` 与 `NaN`）
  - `tynelMathPow` → 先按 ECMA-262 拦截 `math.IsNaN(exponent)` 返回 `NaN` 及 `math.Abs(base) == 1 && math.IsInf(exponent, 0)` 返回 `NaN`，再转交 `math.Pow(base, exponent)`
  - `tynelMathAtan2` → `math.Atan2`
  - `tynelMathHypot` → `math.Hypot`

### 8.2 `bridge/go/gc/tynel_bridge.go`

- `supportSymbols` 新增 `natives map[string]*ir.Name`，在 `loadSupport` 中加载上述 22 个固定支持函数并建立从 Native ID（`"tynel.math.abs"` 等）到对应 `*ir.Name` 的映射表；
- `expr` 新增 `case "native"`：查表找到目标 `*ir.Name`，递归构建实参，生成 `ir.NewCallExpr(b.pos, ir.OCALL, target, args)`；
- `exprType` 新增 `case "native"`：按 `e.Type` 返回对应 `*types.Type`（`e.Type == typeVoid` 时拒绝值使用）；
- `isVoidCall` 支持 `e.Op == "native" && e.Type == typeVoid`。
- 修改后需重编编译器桥接（`./bridge/go/build`）。

## 9. 测试计划

### 9.1 单元测试与契约回归

- `compiler/natives/natives_test.go`：校验 ID 唯一性、与 `nir.Type*` 对齐、`native-abi-v1.json` 黄金快照一致性；
- `compiler/stdlib/stdlib_test.go`：校验 `math.d.ts` 中所有声明与导出表、常量位模式（对照 Go `math`）、`NativeID` 存在性一致；
- `compiler/nir/verify_test.go`：覆盖合法 `OpNative`、未知 `native` ID（`nir.unknown-native`）、错误实参数/类型、错误返回类型、多余字段拒绝；
- `compiler/capability/capability_test.go`、`compiler/merge/merge_test.go`、`compiler/modules/modules_test.go`：覆盖重命名、多文件引用 `@tynel/math` 不撞偏移、`type-only` 混用拦截、遮蔽变量不误识别。

### 9.2 源码到原生与 Node 数值等价验证

- 新增 `tests/source/testdata/math.ts`：覆盖全部 8 个常量、全部 22 个函数、函数内/顶层使用、`import { ... as ... }` 重命名、从左到右求值副作用、`round`/`pow`/`min`/`max`/`sign`/`abs`/`sqrt` 在 `NaN`、`+0`/`-0`、`+Inf`/`-Inf`、半整数与 `0.49999999999999994` 上的边界输出。
- 在 `tests/source/reference.json` 中为 `@tynel/*` 用例增加 `"comparison": "tynel-stdlib"` 语义（记录为何不能直接裸跑 Node 模块解析，并在 `math_reference_test.go` 或独立 Node 对照用例中直接对比对应 `Math.*` 数值与特殊值输出完全一致）。
- 多文件回归（`cmd/tynel/stdlib_test.go`）：
  - 两个文件同时导入 `@tynel/math` 并带不同别名与各自调用，验证 `tynel check`、`tynel build`、`tynel run`、`tynel dump graph`、`tynel dump modules`、`tynel dump init`、`tynel dump nir` 与产物输出；
  - `tynel dump natives` 与预期结构一致；
  - 全局 `Math.sin(1)` 仍按能力错误拒绝，未知 `@tynel/nope` 按源码错误（exit 1）拒绝。
- 负向用例（`tests/source/testdata/errors/`）：
  - `stdlib-unknown-module.ts`：`import { x } from "@tynel/nope"` → 源码错误 `TS2307`（CLI 路径同时报 `stdlib.unknown-module`，均退出 1）；
  - `stdlib-unknown-export.ts`：`import { nope } from "@tynel/math"` → `TS2305`；
  - `stdlib-bad-arg.ts`：`import { sin } from "@tynel/math"; sin("a");` → `TS2345`；
  - `stdlib-function-value.ts`：`import { sin } from "@tynel/math"; const f: (x: number) => number = sin;` → `cap.unsupported-syntax`；
  - `stdlib-namespace.ts`：`import * as M from "@tynel/math";` → `cap.unsupported-syntax`；
  - `stdlib-global-math.ts`：`console.log(Math.abs(-1));` → `cap.unknown-callee`（保持拒绝）。
- 桥接回归：`bridge/go/testdata/native-math.nir.json` 纳入 `./bridge/go/check`。

## 10. 验收命令

```zsh
# 代码格式与空白检查（实现阶段涉及的全部包）。
gofmt -l compiler/natives compiler/stdlib compiler/frontend compiler/graph compiler/modules compiler/merge compiler/nir compiler/capability compiler/lower internal/host internal/build cmd/tynel bridge/go/support bridge/go/gc bridge/tsgo/_adapter bridge/tsgo/consumer
git diff --check

# 重建修改版 Go 编译器桥接并校验。
./bridge/go/build
./bridge/go/check

# 同步前端适配层并运行前端适配回归。
./tools/toolchain/prep --frontend-only
./bridge/tsgo/check

# 全量串行回归。
go test -p 1 -count=1 ./compiler/... ./cmd/... ./internal/... ./tests/...
```

## 11. 文档同步

实现并全部验证通过后，按 [development.md](../../development.md) 更新：

- [stage-4.md](../../plans/stage-4.md)
- [support.md](../../reference/support.md)、[compatibility.md](../../language/compatibility.md)
- [capability.md](../../reference/capability.md)、[lowering.md](../../reference/lowering.md)、[nir.md](../../reference/nir.md)、[bridge.md](../../reference/bridge.md)、[modules.md](../../reference/modules.md)、[cli.md](../../reference/cli.md)
- [semantics/README.md](../../language/semantics/README.md) 与 [README.md](../../../README.md)
- 新增 `docs/validation/s4-01-math-module.md` 记录实际验证命令、输出与边界
