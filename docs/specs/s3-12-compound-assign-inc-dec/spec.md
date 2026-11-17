# S3.12 复合赋值与自增自减实施规格

> 状态：已实现并验证
> 依赖：04.02 局部简单赋值、Stage 2 字符串最小闭环、S3.2 经典 for、S3.11 循环标签（均已提交）
> 目标小节：docs/plans/stage-3.md S3.12「复合赋值与自增自减」

## 1. 目标

支持独立语句与经典 `for` 更新子句中的算术/字符串复合赋值（`+=`、`-=`、`*=`、`/=`）和前缀/后缀自增自减（`++`、`--`）：

```ts
let total = 0;
let label = "v";
for (let i = 0; i < 4; i++) {
  total += i * 2;
  label += "-";
}
total -= 2;
total *= 3;
total /= 2;
++total;
total--;
```

必须保持 JavaScript / TypeScript 语义：

- `x += expr` 在 `x` 与 `expr` 同为 `number` 时做 IEEE 754 binary64 加法，同为 `string` 时做 UTF-16 字符串拼接，结果写回可变的局部 `let`。
- `x -= expr`、`x *= expr`、`x /= expr` 要求 `x` 与 `expr` 都是 `number`，按对应算术运算求值后写回。
- `x++`、`++x`、`x--`、`--x` 作为独立语句或 `for` 更新表达式时，要求 `x` 是 `number` 类型的可变 `let`，等价于 `x = x + 1` 或 `x = x - 1`。
- 经典 `for` 的更新子句支持上述复合赋值与自增自减；无标签 `continue` 与带标签 `continue label` 在跳转前同样执行该更新步骤。
- 右侧表达式带副作用（如函数调用、短路、三元式）时，先执行右侧准备语句，再计算新值并写回目标 `let`。

## 2. 非目标

- 不新增 NIR 操作或修改 Runtime ABI，不修改 `bridge/tsgo` 或 `bridge/go`。
- 不支持把复合赋值或 `++` / `--` 用在值/表达式位置（如 `const y = (x += 1)`、`return x++`、`console.log(++x)`），避免引入前后缀返回值差异与表达式内副作用顺序复杂性。
- 不支持对象字段或数组元素上的复合赋值与自增自减（如 `obj.x += 1`、`xs[i]++`）；目标仍必须是直接标识符且指向可变的局部 `let`。
- 不支持 `%`、`**`、位运算与逻辑赋值（`%=`、`**=`、`&=`、`|=`、`^=`、`<<=`、`>>=`、`>>>=`、`&&=`、`||=`、`??=`）。
- 不支持字符串与数字混合的 `+=`（如 `s += 1`），不生成隐式类型转换。

## 3. 能力检查

文件：`compiler/capability/capability.go`

### 3.1 入口分派

`ExpressionStatement`：

- `inner` 为 `BinaryExpression` 且 `Op == "="`：`c.assignment(inner)`。
- `inner` 为 `BinaryExpression` 且 `isSupportedCompoundAssignment(inner.Op)`（`+=`、`-=`、`*=`、`/=`）：`c.compoundAssignment(inner)`。
- `inner` 为 `PrefixUnaryExpression` 或 `PostfixUnaryExpression` 且 `Op` 为 `"++"` 或 `"--"`：`c.incDecStatement(inner)`。
- 其他情况继续走 `c.node(inner)`。

`ForStatement`：

- 3 个子节点且第 2 个子节点是赋值、复合赋值或自增自减时，仍按「省略条件的无限循环不在本阶段子集内」报 `cap.unsupported-syntax`。
- 4 个子节点时，更新表达式 `update` 接受简单赋值 `=`、支持的复合赋值 `+=` / `-=` / `*=` / `/=`、以及 `++` / `--`；其他复合赋值报 `cap.compound-assignment`，其余表达式报 `cap.unsupported-syntax`。

### 3.2 `compoundAssignment` 与 `incDecStatement`

- 目标检查与 `assignment` 共用：目标必须是 `Identifier`，解析到本文件的 `DeclLet`；否则分别报 `cap.assign-target`、`cap.unknown-name`、`cap.assign-immutable`。
- `compoundAssignment`：
  - `+=`：目标声明类型解析后必须是 `number` 或 `string`；右侧不能是 `void`（`cap.void-value`），且解析后类型必须与目标相同（两 `number` 或两 `string`），否则报 `cap.bad-type`；随后调用 `c.node(rhs)` 检查右侧子树。
  - `-=`、`*=`、`/=`：目标声明类型解析后必须是 `number`，否则报 `cap.bad-type`；右侧走 `c.numberOperand(rhs, ...)`。
- `incDecStatement`：
  - 目标声明类型解析后必须是 `number`，否则报 `cap.bad-type`。

### 3.3 表达式位置的拒绝诊断

- `+=`、`-=`、`*=`、`/=` 出现在值位置时，在 `BinaryExpression` 分支报 `cap.assignment-value`（与 `=` 一致）。
- `%=`、`&&=`、`??=` 等未实现的复合赋值继续报 `cap.compound-assignment`。
- `++`、`--` 出现在值位置时，在 `PrefixUnaryExpression` / `PostfixUnaryExpression` 分支继续报 `cap.inc-dec`。

## 4. 降低

文件：`compiler/lower/lower.go`

### 4.1 入口与 `forUpdate`

- `statement` 的 `ExpressionStatement` 分支与 `forUpdate` 同步识别 `=`、`+=` / `-=` / `*=` / `/=`、以及前/后缀 `++` / `--`。
- `forStatement` 的更新节点合法性检查放宽为 `isSupportedForUpdate(update)`。
- `continueSteps` 复用 `forUpdate`，因此无标签与带标签 `continue` 自动支持 `i++`、`++i`、`i += step` 等更新。

### 4.2 目标解析与语句生成

- 提取 `mutableTarget(target, sc)`：核对 `Identifier`、`DeclLet`、值类型 ID、当前作用域名字与 `isMutable`，返回 `(decl, nirName, typeID, error)`。
- `compoundAssignment(n, sc)`：
  - `+=` 且目标为 `nir.TypeString`：核对右侧为 `string`，求值右侧得到 `(right, pre)`，生成 `OpSet{Name: name, Value: OpConcat(local(name), right)}`。
  - 其余算术复合赋值：核对目标与右侧均为 `number`，求值右侧得到 `(right, pre)`，生成 `OpSet{Name: name, Value: OpBinary(op, local(name), right)}`。
- `incDecStatement(n, sc)`：
  - 核对目标为 `nir.TypeNumber`，按 `++` / `--` 选择 `"+"` / `"-"`，生成 `OpSet{Name: name, Value: OpBinary(op, local(name), number(1))}`。

## 5. 测试

### 5.1 正向程序

新增 `tests/source/testdata/compound-assign.ts`，覆盖：

1. `+=`、`-=`、`*=`、`/=` 在 `number` 局部变量上的顺序计算。
2. 右侧带函数调用副作用时的求值顺序。
3. 字符串 `let` 上的 `+=` 拼接（含循环内累积）。
4. 独立语句中的 `x++`、`++x`、`x--`、`--x`。
5. 经典 `for` 使用 `i++`、`--i`、`i += step`，以及 `continue` / 带标签 `continue outer` 触发更新。

与 Node 22 的 `--experimental-strip-types` 输出对照一致后写入 `cases.json` 与 `reference.json`。

### 5.2 负向用例

- 更新 `tests/source/testdata/errors/assign-compound.ts`：改测 `x %= 2;` → `cap.compound-assignment`。
- 更新 `tests/source/testdata/errors/assign-inc.ts`：改测值位置 `const y: number = x++;` → `cap.inc-dec`。
- 新增 `tests/source/testdata/errors/assign-compound-type.ts`：`let s: string = "a"; s += 1;` → `cap.bad-type`。
- 新增 `tests/source/testdata/errors/assign-inc-target.ts`：对象属性 `p.x++;` → `cap.assign-target`。
- 删除已转为正向能力的 `tests/source/testdata/errors/for-increment.ts` 及清单条目。

## 6. 文档

- `docs/plans/stage-3.md`：更新状态、缺口、工作包表，新增 §15「S3.12 第一个切片：复合赋值与自增自减」，后移后续小节。
- `docs/reference/support.md`、`docs/language/compatibility.md`、`docs/reference/capability.md`、`docs/reference/lowering.md`、`docs/reference/mutability.md`、`docs/language/semantics/README.md`、`README.md`：同步更新状态与边界说明。
- 新增 `docs/validation/s3-12-compound-assign-inc-dec.md`：记录实际命令、NIR 节选、输出、Node 对照与边界。

## 7. 验收命令

```zsh
gofmt -l compiler/capability compiler/lower
git diff --check
go test -p 1 -count=1 ./compiler/... ./cmd/... ./internal/... ./tests/...
./bridge/go/check
./bridge/tsgo/check
```
