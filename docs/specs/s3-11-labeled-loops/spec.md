# S3.11 循环标签实施规格

> 状态：已实现并验证
> 依赖：S3.2 经典 for、S3.8 数组 for...of、S3.10 do...while（均已提交）
> 目标小节：PLAN.md S3.11「循环标签」

## 1. 目标

支持把标签放在四种循环上，并用带标签的 `break` / `continue` 跨层跳转：

```ts
outer: for (let i = 0; i < 3; i = i + 1) {
  for (let j = 0; j < 3; j = j + 1) {
    if (i * 3 + j === target) {
      break outer;
    }
  }
}
```

必须保持 JavaScript 语义：

- `continue outer` 跳到外层循环的「下一轮入口」，因此外层是经典 `for` 时先执行它的更新表达式，是 `for...of` 时先执行隐藏下标递增，是 `do...while` 时先检查尾部条件。
- `break outer` 结束外层循环，不再执行该循环的更新或条件。
- 栈式标签 `a: b: for (...)` 等价于两个标签都指向同一个循环。
- 标签只允许修饰循环语句；块标签、`if` 标签按能力限制拒绝。

## 2. 非目标

- 不新增 NIR 操作或 ABI 变更。`break` / `continue` 的 `Target` 字段可以指向任意外层循环；验证器原先要求目标等于最内层循环，本轮放宽为「目标在当前循环栈里」。bridge 原先忽略 `Target`，本轮只在需要时生成 Go 标签。
- 不修改前端适配层。已确认事实形状：`LabeledStatement` 的 `children` 是 `[Identifier(label, type any, target 0), 内层语句]`；`BreakStatement` / `ContinueStatement` 带标签时 `children` 是单个 `Identifier`。
- 不实现 `switch`、`for...in`、字符串/元组迭代。
- 不支持在标签跳转中携带值或返回值。

## 3. 能力检查

文件：`compiler/capability/capability.go`

### 3.1 状态

`checker` 增加：

```go
labels []string // 当前函数内由内到外的循环标签
```

在 `Check` 的函数体与模块体开始处与 `loopDepth` 一起清零；`anonymousFunction` 进入块体时保存、清零、恢复，避免标签跨函数泄漏（TypeScript 本身也不允许）。

### 3.2 `LabeledStatement`

把当前「一律拒绝」替换为 `labeledStatement(n)`：

1. 子节点必须恰好 2 个，第一个必须是 `Identifier` 且 `Name` 非空，否则 `cap.unsupported-syntax` / `cap.bad-label`。
2. 内层语句只接受 `LabeledStatement`、`WhileStatement`、`DoStatement`、`ForStatement`、`ForOfStatement`；其他形状报 `cap.unsupported-syntax`，消息说明「标签只能用于循环语句」。
3. 把标签名压入 `c.labels`，调用 `c.node(inner)`，再弹出。
4. 模块级标签循环由内层循环原有的「模块级 X 不在本阶段子集内」诊断拒绝，不新增错误码。

### 3.3 带标签跳转

`BreakStatement` / `ContinueStatement`：

- `len(children) == 0`：保持现有 `loopDepth` 检查。
- `len(children) == 1`：子节点必须是 `Identifier` 且名字非空；在 `c.labels` 中由内向外查找，找到即通过，未找到报 `cap.bad-label`。
- `len(children) > 1`：`cap.unsupported-syntax`。

标签只可能修饰循环，因此找到标签就无需再检查 `loopDepth`。

## 4. 降低

文件：`compiler/lower/lower.go`

### 4.1 状态

- `lowerer` 增加 `nextLoopLabels []string`：标签语句降低内层语句之前登记，循环构造器建立循环帧时消费一次。
- `loopFrame` 增加 `labels []string`。

### 4.2 `labeledStatement`

在 `statement` 的 `switch` 增加 `case "LabeledStatement"`：

1. 形状校验同上；内层只接受标签语句或四种循环，否则 `lower.bad-label`。
2. 保存 `prev := l.nextLoopLabels`，追加当前标签名，`l.statement(inner, sc)`，随后恢复 `prev`。
3. 调试作用域不新增；标签不产生运行时值。

### 4.3 循环构造器消费标签

四个构造器（`whileStatement`、`doStatement`、`forStatement`、`forOfStatement`）在建立 `loopFrame` 时调用同一 helper：

```go
func (l *lowerer) takeLabels() []string {
	labels := l.nextLoopLabels
	l.nextLoopLabels = nil
	return labels
}
```

写入 `loopFrame.labels`。`a: b: for` 因为外层标签先登记、内层再登记，得到 `[a, b]`。

### 4.4 跳转目标与 continue 步骤

- 新增 `jumpTarget(stmt)`：
  - 无标签：取 `l.loops` 栈顶；栈空报 `lower.loop-target`。
  - 有标签：校验单个 `Identifier` 子节点，从 `l.loops` 由内向外找 `labels` 含该名字的帧；找不到报 `lower.bad-label`。
- 把现有 continue 的更新 / `continues` / `check` 处理抽成 `continueSteps(frame, sc, pos)`，目标帧由 `jumpTarget` 决定，行为不变。
- `jumpStatement` 先取目标帧，continue 时执行该帧的步骤，再生成 `OpBreak` / `OpContinue`，`Target` 用目标帧 id。

### 4.5 验证器与 bridge

- `compiler/nir/verify.go`：`OpBreak` / `OpContinue` 的目标从「等于最内层循环」放宽为「在当前循环栈里」；负向用例改为指向循环栈外的 id。
- `bridge/go/gc/tynel_bridge.go`：先扫描函数体收集被跳转指向的循环 id；只给这些循环设置 `ForStmt.Label`（Go 拒绝未使用的标签），带标签跳转用同一个标签符号生成 `ir.NewBranchStmt`。
- 新增 `bridge/go/testdata/labeled-jump.nir.json`，在 `bridge/go/check` 里验证跨层 `break` / `continue` 的 Go 标签。

## 5. 测试

### 5.1 正向程序

新增 `tests/source/testdata/labeled-loop.ts`，覆盖：

1. 嵌套经典 `for` 的 `break outer`。
2. `continue outer` 执行外层 `for` 的更新表达式（`skipRow`）。
3. `while` 标签的 `continue` / `break`。
4. `do...while` 标签的 `continue` 先检查尾部条件。
5. 栈式双标签 `a: b: for` 的 `continue a`。
6. 嵌套 `for...of` 的 `break rows`。
7. 嵌套 `for...of` 的 `continue next`。

黄金输出：

```text
12
3
24
4
22
6
13
```

在 Node 22 上用 `node --experimental-strip-types` 复核后写入清单。初稿估算的第五个值是 21，Node 实跑为 22：`stacked` 每轮都累加 `i * 10 + 1`，以 Node 输出为准。

### 5.2 负向用例

- `tests/source/testdata/errors/labeled-block.ts`：`outer: { ... break outer; }` → `cap.unsupported-syntax`。
- `tests/source/testdata/errors/labeled-module.ts`：模块级 `outer: for (...)` → `cap.unsupported-syntax`。
- 删除已转为正向的 `errors/labeled-break.ts`、`errors/labeled-continue.ts` 及清单条目，避免同一写法既是错误用例又被正向用例覆盖。

### 5.3 清单

- `cases.json`：新增 `labeled-loop`、`labeled-block`、`labeled-module`；移除 `labeled-break`、`labeled-continue`。
- `tests/source/reference.json`：新增 `"labeled-loop": {"comparison": "shared"}`。

## 6. 文档

- `docs/plans/stage-3.md`：状态行、工作包表新增 S3.11；在 S3.10 之后新增 §14；原「明确不在本阶段」后移为 §15、「风险」后移为 §16。
- `docs/reference/support.md`：`LabeledStatement`、带标签 `break` / `continue` 改为支持，注明只支持循环标签。
- `docs/language/compatibility.md`：更新标签行与阶段计数。
- `docs/reference/capability.md`：`cap.labeled-jump` 退役说明；`cap.bad-label` 仅作内部兜底；块标签报 `cap.unsupported-syntax`。
- `docs/reference/lowering.md`、`docs/reference/jumps.md`：说明标签栈、`loopFrame.labels`、`jumpTarget` 与 continue 步骤。
- `docs/language/semantics/README.md`：索引新语义段（如有）。
- `README.md`：当前能力概述加一句标签循环。
- 新增 `docs/validation/s3-11-labeled-loops.md`：实际命令、输出、Node 对照、边界。

## 7. 验收命令

```zsh
# Go 格式与空白检查。
gofmt -l compiler/capability compiler/lower
git diff --check

# 全量测试：共享构建产物，必须串行。
go test -p 1 -count=1 ./compiler/... ./cmd/... ./internal/... ./tests/...

# bridge 自身的构建与检查。
./bridge/go/build
./bridge/go/check
./bridge/tsgo/check
```

预期：全部通过；`labeled-loop` 的 Node 对照与黄金输出逐字节一致。

## 8. 风险与回退

- `continueSteps` 重构必须保持无标签路径逐字节等价；现有 `for`、`for-of`、`do-while` 用例是回归网。
- 标签消费依赖「`labeledStatement` 内层语句同步降低」；若循环构造器未消费标签，`nextLoopLabels` 会泄漏到后续语句。`takeLabels` 在四个构造器统一消费，测试中的栈式标签专门覆盖该路径。
- 若 Node 对照失败，以 Node 22 输出为准修正黄金输出，并记录实际版本。

## 9. 审批

请确认本规格后开始实现。实现完成后报告验证证据，不自动提交；等待用户明确指示后再按 `Task: S3.11` 提交。
