# S6B.5: 字面量类型、判别联合与 `switch` 语句

- **Task ID**: `S6B.5`
- **Status**: `in-progress`
- **Parent Plan**: `docs/plans/stage-6b.md`
- **ADR**: `docs/decisions/0006-bootstrap-readiness-language-and-stdlib.md`

## 1. 目标与边界

补齐编译器自举与状态机/AST 求值必需的三项核心语言能力：

1. **字面量类型（`string` / `number` / `boolean`）**：
   - 支持字符串字面量类型（`"add"`、`"add" | "sub" | "mul"`）、数字字面量类型（`0 | 1 | 2`）与布尔字面量类型（`true`、`false`）。
   - 在前端 `Facts` 中通过 `Type.Literal` 保留字面量身份（用于判别联合对象字面量消歧与文档/诊断），在 NIR 与 Go 布局中沿用底层 `string`/`number`/`boolean`。
2. **多成员联合与判别联合**：
   - 放开任意 `N >= 2` 成员联合（如 `string | number | boolean`、递归 AST 判别联合 `LiteralNode | BinaryNode | CallNode | ...`，支持 30+ 判别分支）。
   - 支持在联合值上读取所有对象成员共有的字段（如 `node.kind`），基于字段字面量标签（`node.kind === "binary"`、`switch (node.kind)`）以及 `typeof x === "string" | "number" | "boolean" | "undefined"`（及 `switch (typeof x)`）的前后端缩窄、显式拆箱、以及子联合↔超联合的重装箱转换。
   - 支持多成员联合与 `null` / `undefined` / 标量成员的 `===` / `!==` 比较。
3. **`switch` 语句**：
   - 支持 `number`、`string`、`boolean` 判别表达式（严格相等 `===` 语义，表达式仅求值一次）。
   - 支持合并空 `case`（`case "a": case "b": ...`）、`default`（可在任意位置，语义上在所有 `case` 未命中后执行）、无标签 `break`（退出当前 `switch`）、外层循环的 `continue` 与带标签 `break label` / `continue label`，以及无 `default` 时的穷尽 `return` 路径分析。
4. **明确负向边界**：
   - 非空 `case` / 非末尾 `default` 的隐式贯穿（fallthrough）在能力层拒绝（`cap.switch-fallthrough`）。
   - 拒绝模糊或不支持的 `typeof` 判断（如 `typeof fn === "object"`、`typeof x === "function"`、`typeof x === "symbol"`、非字面量比较）以及 `in` / `instanceof`，报明确 `cap.*` 错误码。
   - 联合运行时标签失配（`unwrap`）继续由 `tynelCheckUnionTag` 以退出状态 `6` 终止。

### 架构红线

- 零用户业务 `.go` 代码生成；
- 零 JS 引擎嵌入、零 `typescript-go` 句柄泄漏出 `bridge/tsgo`；
- 零上游 Go `src/runtime`、`cmd/link`、`cmd/asm` 补丁；
- 多成员联合指针字段全部保持 Go GC 可见（`GOGC=1` 验证）与 4 目标 `CGO_ENABLED=0` 兼容。

## 2. 技术设计

### 2.1 Frontend 与 `bridge/tsgo/_adapter`

- `factType` 与 `frontend.Type` 新增 `Literal string`（`json:"literal,omitempty"`），仅对 `TypeFlagsStringLiteral` / `TypeFlagsNumberLiteral` / `TypeFlagsBooleanLiteral` 填充。
- `bridge/tsgo/_adapter/facts.go`：
  - `TypeFlagsUnion` 中对标量成员（`number` / `boolean` / `string` / `null` / `undefined`）按底层种类去重（例如 `boolean` 在上游是 `false | true`，去重后为单一 `boolean`；`"a" | "b"` 去重后仅余 1 个 `string` 则直接坍缩为 `{Kind: "string"}`）；
  - `isStructure` 纳入 `ast.KindCaseBlock`、`ast.KindCaseClause`、`ast.KindDefaultClause`，使 `SwitchStatement` 完整进入语法骨架；
  - 提升预算：`maxFactTypeNodes = 2048`（`frontend/type.go` 中 `maxTypeNodes = 4096`），确保 30+ 分支判别联合 AST 不触碰节点上限。
- `compiler/frontend/type.go`：
  - `SameTypeSubst` 忽略 `Literal`（运行时形状等价），并将 `KindUnion` 顺序无关等价推广至任意 `N >= 2` 成员集合匹配。

### 2.2 Capability 检查

- `checkUnion`：放行任意 `len(Members) >= 2` 的非嵌套联合（成员允许 `null`、`undefined` 或任意合法值类型，联合边界计入可终止阻断深度）。
- `assignableToSubst` 与 `checkSameShape`：支持成员→多成员联合、子联合→超联合，以及对象/数组字面量按联合中匹配成员形状检查（结合 `Literal` 字段消歧）。
- `objectField`：当基址为联合类型且所有成员均为包含该属性的 `object` 时放行，检查各成员属性类型可赋给节点类型。
- `typeof`（`TypeOfExpression`）：
  - 在 `typeof expr === "string"|"number"|"boolean"|"undefined"`（及 `!==`、反转操作数）中校验右侧为受支持字面量，拒绝 `"object"` / `"function"` / `"symbol"` / `"bigint"` 等模糊判断；
  - 独立 `typeof expr`（如 `switch (typeof x)`）仅允许操作数存储类型为 `{string, number, boolean, undefined}` 及其子集联合，拒绝对象/函数/数组/null 模糊 `typeof`。
- `SwitchStatement`：
  - 要求判别表达式为 `number` / `string` / `boolean` 且各 `case` 表达式同类型；
  - 校验非空非末尾子句在全部控制流路径上显式以 `break` / `continue` / `return` 终止，否则报 `cap.switch-fallthrough`；
  - 跟踪 `switchDepth`，允许无标签 `break` 退出 `switch`，`continue` 仍要求位于外层循环内。

### 2.3 NIR 与 Lowering

- `compiler/nir/codec.go`：将 `DefaultLimits().MaxDepth` 提升至 `128`、`MaxNodes` 提升至 `50000`，以容纳大型 AST 求值器与 30+ 分支判别联合。
- `compiler/nir/returns.go`：`OpWhile` 返回分析增加 `!blockBreaksTo(s.Body, s.ID)` 校验，保证含 `break` 的 `while(true)` 不会误判为必然返回。
- `compiler/lower/types.go`：`buildUnion` 对成员 NIR ID 排序后去重；若所有成员去重后仅剩 1 个 ID（如 `AddOp | SubOp` 运行时同布局），直接返回该 ID。
- `compiler/lower/lower.go`：
  - 多成员联合的 `valueAs`（成员装箱、子联合→超联合重装箱、对象/数组字面量匹配成员后装箱）与 `narrowedRead`（单成员拆箱、超联合→子联合重装箱）；
  - 联合对象共有字段读取（`objectField` 生成按标签分派的 `OpSelect` 链）；
  - `typeof` 比较与独立 `typeof` 降低（`OpIs` / `OpSelect` 链）；
  - 多成员联合与 `null` / `undefined` / 标量成员的 `===` / `!==` 降低；
  - `switch` 降低为单次迭代 `OpWhile(true)` + 扁平 `if` 分派序列（深度 O(1)，天然支持 30+ `case`、合并空 `case`、任意位置 `default`、无标签 `break`、外层循环 `continue` 与带标签跳转、以及无 `default` 穷尽 `return`）。

### 2.4 Go Fork 后端核查

- 核查 `toolchain/go/overlay/cmd/compile/internal/tynel/{types,lower}.go` 多成员 `unionInfo` 的装箱/拆箱/标签检查（`tynelCheckUnionTag` 越界/失配退出 `6`），补充多成员联合单元测试并重编 Fork 与 `./bin/tynel`。

## 3. 验证策略

- Frontend / Capability / Lower / NIR 单元测试；
- Go Fork `--test-fork`；
- 端到端程序：32 标签判别联合 AST/NIR 求值器、`string | number | boolean` 与 `typeof` 缩窄、`switch`（合并 `case`、`default`、带标签跳出外层循环、无 `default` 穷尽返回）、`GOGC=1` 压测；
- 负向用例：非空 `switch` fallthrough（`cap.switch-fallthrough`）、`typeof fn === "object"`（`cap.unsupported-syntax`）、`in` / `instanceof`；
- 全量核心测试与桥接检查。
