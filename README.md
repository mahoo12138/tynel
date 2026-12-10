# Tynel

Tynel 是一门以 **TypeScript 语法为长期入口（TypeScript Syntax Superset）**、拥有独立语义层（`compiler/sema`）与解耦中间表示（NIR）、面向原生编译并支持编译器核心自举的编程语言与工具链。

## 当前工程基线与版本状态

> 以下版本状态由统一机器可读真源 [`docs/release-manifest.json`](docs/release-manifest.json) 自动生成，经 `go run ./tools/release-manifest --check` 与 CI 门禁防漂移守卫。

<!-- release-manifest:readme-status:start -->
| 维度 | 当前实测基线（由 `docs/release-manifest.json` 自动生成） |
| --- | --- |
| Compiler | `tynel 0.1.0`（**Stage 25**：全仓加固、RE2 正则字面量与 for-of 解构循环变量（冻结 NIR Schema 7 / Runtime ABI v4），基线 SHA `96a4179`） |
| Language Spec | `tynel-lang/1.0`（TS 7.0.2 全量 `351` 个 `ast.Kind`：`parse-tree` `72` supported / `40` partial / `0` planned，`114` 条 `GrammarForm` 全部绑定 `152` 条测试证据） |
| Frontend | `microsoft/typescript-go` `typescript/v7.0.2`（`2bd066d87f5b`，`Apache-2.0`） |
| NIR | **Schema 7**（`tynel-nir/7`，冻结；兼容读取 Schema `1..7`；Go + 自举 Tynel 双验证器） |
| Runtime ABI | 最新 `tynel-runtime-abi/4`（支持 `tynel-runtime-abi/1` / `tynel-runtime-abi/2` / `tynel-runtime-abi/3` / `tynel-runtime-abi/4`）；Native ABI `tynel-native-abi/1`（`333` 项绑定）；退出码 `0..8` |
| Standard Library | `tynel-stdlib/1`（**17** 个 `@tynel/*` 模块，摘要 `e7d8ddda93bd`） |
| Toolchain | `tynel-toolchain/1`（上游 `go1.27.3`，补丁集 `462004ead5de`，运行时 `4475daf19669`） |
| Backend & FeatureMatrix | `c99`（differential，`tynel-runtime-abi/4`，Types 13/13（+1 编译期擦除）、Stmts 28/28、Exprs 32/32）；`gofork`（production，`tynel-runtime-abi/4`，Types 13/13（+1 编译期擦除）、Stmts 28/28、Exprs 32/32） |
| Validation & CI | `130` 份验收报告、最新决策 `docs/decisions/0011-stage-24-language-and-abi-stabilization.md`；CI 矩阵（`darwin/arm64`、`linux/amd64`、`linux/arm64`、`windows/amd64`）：[`tier1-matrix.yml`](.github/workflows/tier1-matrix.yml) |
<!-- release-manifest:readme-status:end -->

核心文档导航：

- [语言宪章（LANGUAGE.md）](LANGUAGE.md)：语言定位、兼容性分层治理与决策流程；
- [长期路线图（ROADMAP.md）](ROADMAP.md)：里程碑台账、Stage 22–23 进展与长期 RFC 轨道；
- [TypeScript 兼容性与运行时能力矩阵](docs/language/compatibility.md) 与 [TS 7.0.2 Grammar Inventory](docs/language/grammar-inventory-ts702.md)：全量 351 个上游 `ast.Kind` 六层审计矩阵；
- [语义索引](docs/language/semantics/README.md) ｜ [版本冻结与契约规范](docs/reference/release-v1-freeze.md) ｜ [ADR 决策记录](docs/decisions/) ｜ [验收报告](docs/validation/)。

## 快速开始

```bash
# 准备隔离 Go 工具链与 TypeScript 前端源码
./tools/toolchain/prep

# 构建 Go Fork 编译器后端与 tynel CLI
./bridge/go/build
./tools/build

# 检查、构建并运行示例
./bin/tynel check examples/add.ts
./bin/tynel build examples/add.ts -o out/add && ./out/add

# 校验统一 Release Manifest 与 Grammar Inventory 零漂移
go run ./tools/release-manifest --check
go run ./tools/grammar-inventory --check
```

## 历史开发日志（MVP Stage 01 – Stage 6）

> 注：以下为项目早期 MVP（Stage 01–06）及 Stage 2–6 阶段性开发流水记录，保留用于追溯历史实验与验收文档；当前工程状态以上方自动生成的 Release Manifest 基线为准。

节点 01 已完成（`mvp/01-native-ir`）：`tools/toolchain` 能准备隔离工具链，`compiler/nir` 定义并验证最小中间表示，`bridge/go` 把手写 NIR 经修改版 Go 编译器编成原生程序，`tynel build-ir` 负责输入快照、临时输出后发布和构建记录，`tests/native` 用原生回归核对数值与反汇编——`add(40, 2)` 输出 42，改成 41 得到 43。第一篇笔记见[一份加法描述怎样成为二进制](docs/notes/01-native-ir.md)。

02.01 已完成：`tools/toolchain` 现在也按锁文件解压 TypeScript 前端源码并校验身份，`bridge/tsgo/_adapter` 在上游模块树内提供稳定的检查接口，外部宿主 `bridge/tsgo/consumer` 能检查单个 `.ts` 文件并拿到带错误码和字节位置的诊断。

02.02 已完成：`compiler/source` 把源文件固定成不可变快照，负责字节偏移与行列的换算、输入预算和诊断映射。中文注释之后的错误仍然指向正确的字符，检查期间不会重新读磁盘。

02.03 已完成：`compiler/frontend` 定义声明、引用、调用和表达式类型的事实，并校验它们是否自洽。同名参数拿到不同 ID，前向调用解析到后声明的函数，事实在会话关闭后仍可读取。

02.04 已完成：`compiler/capability` 按白名单检查所有函数体，包括没有被调用的函数。`any`、类型断言、对象、`eval`、动态 `Function`、未知库调用都按能力限制退出 3；`console.log` 只有在内置 `console` 上才被接受。

02.05 已完成：`compiler/lower` 把事实降低成 NIR，`consumer -nir` 是它的开发接口。`add.ts` 生成的 NIR 与手写版本运行结果相同（42），实参从左到右求值，一元负号折成负零的位模式。

02.06 已完成：void 函数、无值 `return`、正常结束和丢弃结果的表达式语句都落到 NIR 的 `discard` 上，`answer;` 不打印任何东西。打印器有明确的格式：有限值最短可回读，负零、NaN、正负无穷各有固定拼写。

02.07 已完成：主命令行的 `check`、`build`、`run`、`dump` 走同一条流程。`tynel build foo.ts -o out/app` 直接得到原生程序，`tynel run foo.ts` 编译并运行本次产物，`check` 不生成机器码也不需要后端。前端以子进程方式接入，构建记录串起源码、NIR 与产物的哈希。

02.08 已完成：`tests/source` 把 14 个源码用例编成原生程序并逐字节比较输出，覆盖加法、求值顺序、void、丢弃结果、特殊值与五类失败。参考输出与 Node v22.22.2 对照，唯一差异是无穷的拼写，且写进了 `reference.json`。计划分为 6 个主节点、48 个开发子节点和 6 篇主笔记：原生后端、真实源码、条件选择、局部状态与循环、静态模块、编译器交付。首版以 `number`、`boolean` 和结构化控制流为语言边界；字符串、对象和数组作为后续语言扩展，不要求先完成某个应用。

02.09 已完成：节点 02 收尾。`examples/add.ts` 是一条命令走完的示例，`tynel build` 得到 42，改实参得到 43，存下 NIR 回放得到逐字节相同的产物；能力诊断的位置改为指向记号本身，不再指到上一行的空白。第二篇笔记见[从一份 TypeScript 源文件到二进制](docs/notes/02-source.md)，阶段验收见[节点 02 累计验证记录](docs/validation/02-source.md)。

03.01 已完成：`boolean` 成为完整的标量类型。常量、参数、返回值和 `console.log` 都接受 `boolean`，`!` 降成 NIR 的 `not`，`false` 用指针与「缺字段」区分；后端用 Go 的 `bool` 与 `ONOT`，不经过数字真假转换。`invert(false)` 输出 `true`，`!1` 按能力限制拒绝。验收记录见[03.01 验收记录](docs/validation/03-01-boolean.md)。

03.02 已完成：比较与严格相等。`<` `<=` `>` `>=` 只接受 `number`，`===` `!==` 要求两侧同为 `number` 或同为 `boolean`；结果都是 `boolean`，左右操作数按源码顺序求值。NaN、负零和无穷遵循 IEEE 754，`NaN < 1` 与 `NaN >= 1` 都是 `false`。宽松 `==` / `!=` 与 `true < false` 按能力限制拒绝。比较语义见[比较语义](docs/reference/comparison.md)，验收记录见[03.02 验收记录](docs/validation/03-02-compare.md)。

03.03 已完成：`if` / `else` / `else if` 与分支作用域。条件必须是 `boolean`，只求值一次；两条分支各自保留语句、各自开作用域，分支里的 `const` 降成 NIR 的 `let`。未选中的分支照样检查、照样保留，运行时只执行一条。`pick(true)` 与 `pick(false)` 分别输出 `1` 和 `2`，两边同名的 `x` 互不影响。双路径图见[分支的两条路径](docs/reference/branches.md)，验收记录见[03.03 验收记录](docs/validation/03-03-branch.md)。

03.04 已完成：提前返回与完整返回路径。有值函数不再要求最后一条语句是 `return`，而是检查每条路径是否结束：一条 `return` 直接结束，`if` 只有两臂都存在且都结束才算覆盖。`sign` 两臂都返回、`pick` 提前返回后补 `return`、嵌套分支和 void 正常结束都能构建；缺路径在 TypeScript、降低和 NIR 验证三处分别被拒绝。`return` 之后的不可达语句照样过能力检查，NIR 保留它们，bridge 生成时丢弃。规则见[返回路径](docs/reference/returns.md)，验收记录见[03.04 验收记录](docs/validation/03-04-returns.md)。

03.05 已完成：布尔短路。`&&` / `||` 降成 NIR 的 `short` 语句，左侧只求值一次，右侧的准备工作与右值留在条件内部，结果绑定到临时值后供 const、条件、实参和 return 使用。`false && mark(2)` 与 `true || mark(4)` 不打印 `2`、`4`；嵌套短路与实参顺序保持源码顺序。两侧都必须是 `boolean`，未选中的右侧照样过能力检查。规则见[短路求值](docs/reference/short-circuit.md)，验收记录见[03.05 验收记录](docs/validation/03-05-short.md)。

03.06 已完成：三元式。`cond ? a : b` 降成 NIR 的 `select` 语句，条件求值一次，只有选中的分支执行；两条分支各自带准备语句，结果绑定到临时值后可用于 const、条件、实参和 return。`true ? pick(1)` 与 `false ? pick(3) : pick(4)` 只调用被选中的分支；嵌套三元式与分支内部的短路保持各自的作用域。条件必须是 `boolean`，两臂必须同为 `number` 或同为 `boolean`。规则见[三元式](docs/reference/ternary.md)，验收记录见[03.06 验收记录](docs/validation/03-06-ternary.md)。

03.07 已完成：条件表达式的组合行为。优先级、括号、多层选择、实参顺序与输出顺序用源码差分和 NIR 回放核对；`f(7) + (条件 ? ...)` 暴露并修正了「右侧准备语句跑到左侧调用前面」的顺序问题。协议版本、深度预算、错误作用域和坏 NIR 直接交给 `build-ir` 的拒绝路径也纳入记录。完整组合表见[03.07 验收记录](docs/validation/03-07-combine.md)。

03.08 已完成：选择实验与第三篇。`examples/choices.ts` 从比较、分支、短路和三元式得到七行输出，`build` 与 `build-ir` 回放的产物逐字节相同；缺返回路径的 `TS2366` 在正文里可复现。[操作支持表](docs/reference/support.md)单独列出支持、拒绝与计划状态，第三篇笔记见[让程序自己选一条路](docs/notes/03-choices.md)，阶段验收见[03.08 验收记录](docs/validation/03-choices.md)。节点 03 建立完成标签 `mvp/03-choices`。

04.01 已完成：声明身份与可变存储。块内 `let` 带初始值声明，类型限 `number` / `boolean`，可读取、可遮蔽外层；事实和 NIR 的 `let` 都带 `mutable` 标记，为下一步赋值做准备。未初始化的 `let`、初始化读自身、越界作用域、模块级 `let` 与 `var` 都被拒绝。规则见[声明身份与可变存储](docs/reference/mutability.md)，验收记录见[04.01 验收记录](docs/validation/04-01-mutability.md)。

04.02 已完成：局部简单赋值。`x = value;` 降成 NIR 的 `set`，目标必须是可变的 `let`，右值先求值再写入；`x = x + 1` 读到写入前的值。数值累加与布尔改写都能构建，给 `const`、参数、未声明目标或不同类型赋值被拒绝，赋值表达式、复合赋值、自增自减也拒绝。规则见[从源码到 NIR](docs/reference/lowering.md)，验收记录见[04.02 验收记录](docs/validation/04-02-assignment.md)。

04.03 已完成：while 循环。`while (cond) { body }` 降成 NIR 的 `while`，条件的准备语句每轮重新执行，循环可能零次执行；`sumTo(0)`、`sumTo(1)`、`sumTo(10)` 分别得到 `0`、`1`、`55`，条件函数的打印次数与检查次数一致。循环体里的 `let` 不泄漏，只有循环体 `return` 的函数仍被判为返回路径不完整；原生测试用 5 秒超时防止错误实现挂住。验收记录见[04.03 验收记录](docs/validation/04-03-while.md)。

04.04 已完成：break、continue 与嵌套循环。NIR 的 `while` 带循环 id，`break` / `continue` 用 `target` 指向最近循环，验证器检查目标身份；内层 `break` 不结束外层，`continue` 回到条件检查，`return` 仍退出整个函数。带标签的跳转与循环外跳转被拒绝。跳转图见[循环跳转](docs/reference/jumps.md)，验收记录见[04.04 验收记录](docs/validation/04-04-jumps.md)。

04.05 已完成：直接递归与调用层。阶乘 `fact(7)` 得到 `5040`，相互递归的 `isEven` 可以调用后面声明的 `isOdd`，`sum(4)` 的每层局部值互不覆盖。降低器、NIR 验证器和 bridge 都先登记全部签名再生成函数体；编译器不执行递归，无终止程序只构建、不运行。规则见[直接递归与调用层](docs/reference/recursion.md)，验收记录见[04.05 验收记录](docs/validation/04-05-recursion.md)。

04.06 已完成：状态与控制组合。`sumTo(0/1/10)` 得到 `0/1/55`，迭代与递归阶乘在 `6`、`7` 上一致，分支赋值只走选中路径，`early(5)` 在循环内提前返回 `3`，短路与三元式组合的 `score` 分别得到 `15`、`6`。组合没有改变任何求值顺序或作用域规则；观察表见[状态与控制组合](docs/reference/combinations.md)，验收记录见[04.06 验收记录](docs/validation/04-06-combinations.md)。

04.07 已完成：状态实验与第四篇。设计记录只整理已验证的边界：可变 `let`、赋值先算右值、`while` 每轮检查、循环体作用域、无标签跳转、循环目标身份、递归签名预登记与调用层局部值，未实现的 `for` / `do` / 标签跳转和未知的栈深度、尾调用单独标出，见[状态、循环与调用](docs/design/state-and-loops.md)。真实源码实验 `examples/collatz.ts` 用循环和递归两种方式计算 Collatz 步数，`27`、`6`、`1` 分别得到 `111`、`8`、`0`，与 Node 逐行一致，NIR 可重放。失败记录保留在 `examples/collatz-mod.ts`：`%` 被 `cap.bad-operator` 拒绝；另一次用除法判断奇偶的写法虽然编译通过，却输出了错误的 `1075`，最后改用减法递归。叙述见[用一个小工具试状态与循环](docs/notes/04-loops.md)，验收记录见[04.07 验收记录](docs/validation/04-loops.md)。

05.01 已完成：项目根与路径解析。`--root` 固定项目根，入口按根解释而不是按工作目录解释；同一个根从仓库和 `/tmp` 构建出逐字节相同的产物。解析器只接受根内的显式 `.ts` 路径，大小写必须精确，符号链接目标不能越界；裸模块、目录遍历、绝对导入和错误大小写都拒绝，失败后不搜索别的文件。规则见[项目根与路径解析](docs/reference/project-paths.md)，验收记录见[05.01 验收记录](docs/validation/05-01-paths.md)。

05.02 已完成：依赖图与源码快照。`tynel dump graph` 从入口出发，用 tsgo 的语法树发现导入，把显式相对 `.ts` 依赖读成快照，记录类型边和值边，并输出稳定图哈希。线性依赖 3 个文件、2 条边，菱形依赖 5 个文件、5 条边，`shared.ts` 只保留一份；环报 `graph.cycle`，缺失目标报 `project.missing`。构建记录新增 `graphHash`。图与日志见[模块图与依赖快照](docs/reference/module-graph.md)，验收记录见[05.02 验收记录](docs/validation/05-02-graph.md)。

05.03 已完成：类型别名与纯类型导入。`type Amount = number` / `boolean` 只活在类型空间，不产生运行时值；`import type` 让两个文件共享同一别名，`main.ts` 输出 `42`，NIR 里没有导入动作。把别名改成 `string` 后使用方报 `TS2322`；联合、接口、`any`、类型名当值、纯类型导入被调用和循环别名都按预期拒绝。规则见[类型别名与纯类型导入](docs/reference/type-aliases.md)，验收记录见[05.03 验收记录](docs/validation/05-03-aliases.md)。

05.04 已完成：跨模块名称绑定。`tynel dump modules` 用模块绝对路径加模块内声明 ID 建立符号表；`a.ts` 和 `b.ts` 都导出 `helper`，`main.ts` 的 `h`、`h2` 分别绑定到两个模块，`base` 绑定到 `a.ts` 的顶层常量。缺导出报 `module.missing-export`，函数读取模块级 `const` 报 `module.captured-variable`。规则见[跨模块名称绑定](docs/reference/module-bindings.md)，验收记录见[05.04 验收记录](docs/validation/05-04-bindings.md)。

05.05 已完成：模块初始化顺序。`tynel dump init` 从入口按源码导入顺序深度优先，先值依赖、后当前模块，共享依赖只执行一次；`main.ts` 先导入 `b` 再导入 `a`，打印顺序是 `1 3 2 4`。纯类型依赖进入 `typeEdges`，不进入执行顺序，`types.ts` 里的 `console.log(9)` 不打印。规则见[模块初始化顺序](docs/reference/init-order.md)，验收记录见[05.05 验收记录](docs/validation/05-05-init.md)。

05.06 已完成：合并模块生成一个原生程序。拆分后的 `sumTo(10)` 输出 `55`；两个模块都导出 `helper` 时，`h` / `h2` 分别输出 `41`、`42`；初始化顺序 `1 3 2 4 23`，`shared.ts` 只执行一次。NIR 里的函数名带模块前缀，模块体变成 `__init$N`，入口 `main` 按顺序调度；`dump nir` 的结果可以脱离源码回放。规则见[合并模块与入口调度](docs/reference/merged-program.md)，验收记录见[05.06 验收记录](docs/validation/05-06-merge.md)。

05.07 已完成：依赖变化与构建身份。构建记录新增 `identity`：入口、全部类型和值依赖的路径与哈希、NIR、配置和工具链内容共同组成完整身份；产物输入身份单独记录并用作完整 build tag。改辅助函数后身份从 `b867…` 变为 `6c0a…`，输出从 `55` 变为 `56`；改类型或导出按 `TS2322`、`TS2724` 拒绝且保留旧产物；移动 `math.ts` 后身份记录新路径；从 `/tmp` 用同一项目根构建得到相同身份、标签和产物。构建前后还会复核依赖、NIR 快照、编译器、工具包装和支持目录。规则见[构建身份与依赖变化](docs/reference/build-identity.md)，验收记录见[05.07 验收记录](docs/validation/05-07-identity.md)。

05.08 已完成：多文件实验与第五篇。`examples/quote` 把报价程序拆成入口、折扣、运费和共享类型四个文件；`tynel build --root examples/quote main.ts -o out/quote` 得到一个 exe，输出 `90`、`10`、`100`。`dump init` 的执行顺序是 `discount.ts`、`shipping.ts`、`main.ts`，纯类型模块 `types.ts` 只出现在类型边里。把运费从 `5` 改成 `6` 后输出 `90`、`12`、`102`，完整身份从 `b0eb…` 变为 `605c…`；改回后身份恢复。合并 NIR 可以脱离源码回放，产物逐字节相同。缺导出和依赖环的诊断现在都给出完整文件路径。叙述见[把一个报价程序拆成四个文件](docs/notes/05-modules.md)，查询表见[多文件程序参考](docs/reference/modules.md)，阶段验收见[05.08 验收记录](docs/validation/05-modules.md)。节点 05 建立完成标签 `mvp/05-modules`。

06.01 已完成：固定用户命令与帮助契约。用户命令是 `version`、`check`、`build`、`run`；`dump`、`build-ir`、`toolchain` 是开发调试接口。`--root` 决定源文件根，`-o` 相对当前工作目录，`--target` 只接受 `darwin/arm64`，其他目标明确退出 3。`version` 现在同时显示 Go 和 typescript-go 身份；重复或未知选项按用法错误退出 2。`build` 从 `.work/validation/06-01/cwd` 用绝对项目根构建成功，产物和记录落在该工作目录。规则见[命令行参考](docs/reference/cli.md)，验收见[06.01 验收记录](docs/validation/06-01-cli.md)。

06.02 已完成：统一诊断与外部进程故障。源码、能力、环境、工具和运行失败现在共用一份诊断描述，带类别、稳定代码、阶段、文件、行列和原始原因；`--diagnostics=json` 把失败写成标准错误上的单个信封，并隐藏宿主重建进度。依赖文件里的类型错误按 `math.ts:1:14` 报告，人类输出与 JSON 条目的位置和错误码一致；修复前同一错误会落到 `lower.bad-type`。工具崩溃按内部故障、启动超时和找不到工具按环境缺失、输出不可写按环境缺失，原始 stderr 保留在原因里；缺导出和依赖环都给出完整路径。规则见[诊断协议](docs/reference/diagnostics.md)，验收见[06.02 验收记录](docs/validation/06-02-diagnostics.md)。

06.03 已完成：加固构建事务、并发与缓存策略。同一输出现在由 `flock` 锁保护，第二个构建按 `build.output-busy` 退出 4；产物和记录先写临时文件，再经 `.pending` 标记、旧文件备份和最终哈希复核发布，记录失败会恢复旧的一对而不是删掉旧产物。快照按完整内容哈希原子写入，后端支持 context 取消，发布前会再次复核 `go`、编译器、工具包装和支持目录。两次相同构建得到相同产物哈希 `7e591c43…`，失败构建前后旧产物哈希不变。规则见[构建事务、并发与清理](docs/reference/build-transactions.md)，验收见[06.03 验收记录](docs/validation/06-03-transactions.md)。

06.04 已完成：组装编译器发行目录。`./tools/package` 现在把 CLI、预构建前端宿主、修改版编译器、Go SDK、支持文件、锁文件、示例和许可证收进一个目录，并生成记录每个文件 sha256、大小和权限的 `release.json`。发行报告使用相对路径；把 339 MB、15,674 个文件的目录搬移后，包内 `tynel build examples/add.ts` 仍输出 `42`，记录中的 go、compiler、toolexec 都来自搬移目录。删文件、改支持库、写回开发机绝对路径分别以 `release.missing`、`release.mismatch`、`toolchain.path-escape` 退出 4。规则见[编译器发行目录](docs/reference/release.md)，验收见[06.04 验收记录](docs/validation/06-04-release.md)。

06.05 已完成：在干净目录重建工具和示例。`./tools/clean-build --tests` 从提交 `236cbe6` 建立新的 detached worktree，拒绝已有输出和未提交的跟踪文件；在全新的 `.work`、Go 构建缓存和模块缓存中下载并核验 go1.27.3 SDK、Go 源码和 typescript-go 归档，重建 bridge 与 CLI，18 个 Go 测试包通过。四个示例和新打包的 15,674 文件发行目录都通过；把发行目录复制到 `搬移 后的编译器` 后，`tynel build examples/add.ts` 仍输出 `42`。缺网退出 5、同尺寸坏哈希退出 6、错误 SDK 退出 8，旧式 `.tynel/compile` 诱饵没有参与构建。步骤见[复现指南](docs/reproducing.md#在干净目录重建)，验收见[06.05 验收记录](docs/validation/06-05-clean.md)。

06.06 已完成：四个 06.05 产物在限制性 macOS Seatbelt 环境中脱离源码、NIR、Node 和编译器目录运行，`add`、`choices`、`collatz`、`quote` 全部退出 0 且输出逐字节匹配；源码与 Node 拒绝探针也实际生效。产物只动态依赖 `libSystem` 和 `libresolv`。完整结果见[06.06 验收记录](docs/validation/06-06-independent.md)。

06.07 已完成：最终源码通过 517 项 Go 测试、96 项前端检查、13 项后端检查、49/49 个 Node 差分、9 项 CLI 故障与边界检查和 15 秒 NIR 模糊测试。验收中修正了 `-x` 与用户函数 `main` 被误报为内部故障的问题，现在分别按 `cap.bad-unary` 和 `cap.entry-name` 退出 3。能力追踪见[06.07 验收记录](docs/validation/06-07-mvp.md)。

06.08 已完成：MVP 交付实验从当前源码打包 15,674 个文件的 `darwin/arm64` 编译器目录，搬到含空格和中文的路径后复核清单；包内编译器成功构建独立的四文件项目，只复制 exe 到空目录并清空环境后仍输出 `90,10,100`。类型错误构建退出 1 且保留旧产物，修正后重建得到 `42`。第六篇见[把编译器交给下一位使用者](docs/notes/06-compiler-mvp.md)，最终验收见[06.08 验收记录](docs/validation/06-compiler-mvp.md)。节点 06 建立完成标签 `mvp/06-compiler-mvp`。

S2.0 / S2.1 已实现：NIR schema 3 用模块级类型表描述对象、数组、元组、联合和函数类型，参数、结果、`select` 与调试局部变量改为类型 ID；v1/v2 文件在解码时显式迁移。字符串最小闭环使用 UTF-16 code unit 语义，支持字面量、无插值模板、`+` 拼接、`===` / `!==`、`length` 和 `console.log`；`"😀".length` 是 2，`"a" + 1` 按能力限制拒绝。原生夹具输出 `hello, 世界 / 2 / true / true / 空行`，源码用例与 Node 22 逐字节一致。规则见[NIR 格式](docs/reference/nir.md)、[字符串 RFC](docs/language/semantics/strings.md)和[bridge 说明](docs/reference/bridge.md)，验收见[S2.0 / S2.1 验收记录](docs/validation/s2-01-nir-schema-3-string.md)。

S2.2 第一个对象切片已实现：接口和对象别名展开成静态形状，对象字面量、字段读取、嵌套对象、对象参数/返回值/局部值和引用身份都能生成原生程序。字段按源码顺序求值，结构相同的形状在类型表里去重；两个内容相同的对象 `===` 是 false，`p === p` 是 true。可选属性、字段写入、对象输出和结构性放宽当时仍按能力限制拒绝，等待 `undefined` 表示和第二个对象切片。规则见[对象与数组 RFC](docs/language/semantics/objects-arrays.md)、[NIR 格式](docs/reference/nir.md)与[bridge 说明](docs/reference/bridge.md)，验收见[S2.2 验收记录](docs/validation/s2-02-objects.md)。

S2.3 数组与元组第一个切片已实现：同质数组字面量、索引、`length`、嵌套数组、对象数组、数组参数/返回值/局部值和对象字段都能生成原生程序；元组支持字面量、常量索引、参数和返回值。数组索引先求值数组再求值下标，运行时检查整数性和边界，越界按数据错误退出 6，而不是 Go panic 或 JavaScript `undefined`；元组越界在编译期拒绝。数组方法、展开、赋值、扩容和身份比较仍拒绝。规则见[对象与数组 RFC](docs/language/semantics/objects-arrays.md)、[NIR 格式](docs/reference/nir.md)与[bridge 说明](docs/reference/bridge.md)，验收见[S2.3 验收记录](docs/validation/s2-03-arrays.md)。

S2.4 可空联合第一个切片已实现：`T | null` 和 `T | undefined` 可以作为局部值、参数和返回值；`null` / `undefined` 的赋值、严格相等比较和前端控制流缩窄都能生成原生程序。bridge 用 `tag int32` 加成员 payload 表示联合，`unwrap` 前检查标签，标签不一致按数据错误退出 6。多成员联合、判别联合、`?.` 和可选属性当时仍拒绝；`??` 已在 S3.1 落地。规则见[联合与空值 RFC](docs/language/semantics/unions-null.md)、[NIR 格式](docs/reference/nir.md)与[bridge 说明](docs/reference/bridge.md)，验收见[S2.4 验收记录](docs/validation/s2-04-nullable-unions.md)。

S2.5 函数值第一个切片已实现：顶层函数可以作为值传递和返回，无捕获的表达式体箭头函数在降低时提升成合成具名函数；函数类型可以出现在参数、返回值、局部值和三元式结果里，通过函数值调用按函数类型核对实参。函数值不能输出，也还没有身份比较；闭包捕获、块体箭头和 `void` 箭头仍拒绝。规则见[函数与闭包 RFC](docs/language/semantics/functions.md)、[NIR 格式](docs/reference/nir.md)与[bridge 说明](docs/reference/bridge.md)，验收见[S2.5 验收记录](docs/validation/s2-05-function-values.md)。

S2.6 泛型函数第一个切片已实现：`function identity<T>(value: T): T` 这样的泛型函数在调用点从实参推断类型实参，按具体类型单态化成 `identity$t1` 这样的独立函数；同一组类型实参复用同一个实例，NIR 的类型表和函数签名里不保留类型参数。类型参数可以出现在参数、数组、元组、对象属性和函数类型里，递归泛型调用也能收敛。泛型接口、泛型类型别名、默认类型参数和约束驱动操作仍拒绝。规则见[泛型 RFC](docs/language/semantics/generics.md)、[NIR 格式](docs/reference/nir.md)与[降低器](docs/reference/lowering.md)，验收见[S2.6 验收记录](docs/validation/s2-06-generics.md)。

S2.7 Runtime ABI v1 布局快照已实现：`tynel dump abi` 输出稳定的 JSON 快照，固定 `number`、`boolean`、`string`、对象、数组、元组、可空联合和函数值的物理表示与 GC 可见指针；构建记录写入 `runtimeABI` 版本。GC 压力回归在 `GOGC=1` 下反复分配对象、数组、元组、联合和字符串，跨模块对象布局也有原生产物验证。当前只验证 `darwin/arm64`，独立 GC、闭包环境和生产级 ABI 仍是后续工作。规则见[Runtime ABI v1](docs/reference/runtime-abi.md)、[bridge 说明](docs/reference/bridge.md)与[构建身份](docs/reference/build-identity.md)，验收见[S2.7 验收记录](docs/validation/s2-07-runtime-abi.md)。

S3.1 空值合并 `??` 已实现：左侧是可空联合 `T | null` / `T | undefined` 或非空具体类型，右侧必须能赋给可执行成员，结果类型是 `T`。左侧只求值一次并物化成临时值，`is` 检查空值标签，`select` 的非空分支 `unwrap`、空值分支才求值右侧；NIR 不新增操作。`const b: number | null = null; b ?? 7` 在缩窄后仍按存储联合生成一次标签检查。多成员联合左侧和 `?.` 仍拒绝。规则见[联合与空值 RFC](docs/language/semantics/unions-null.md)与[降低器](docs/reference/lowering.md)，验收见[S3.1 验收记录](docs/validation/s3-01-nullish-coalescing.md)。

S3.2 经典 `for` 循环第一个切片已实现：`for (let i = 0; cond; i = i + 1)` 降低成初始化 `let` 加一个 `while`；循环变量使用 `i$forN` 唯一名字，循环结束后同名局部值可以重新声明；`continue` 在跳转前补执行更新，`break` 和 `return` 跳过更新。初始化必须是单个 `let`，条件必填，更新只支持简单赋值；表达式初始化、`const` / `var`、`i++`、省略条件和当时的 `for...of` 仍拒绝。规则见[Stage 3 计划](docs/plans/stage-3.md)与[降低器](docs/reference/lowering.md)，验收见[S3.2 验收记录](docs/validation/s3-02-for-loop.md)。

S3.3 尾部可选参数第一个切片已实现：`b?: number` 的参数类型是 `number | undefined`，调用点省略或显式传 `undefined` 都由降低器补 `wrap undefined`，函数体用 `??` 或空值比较处理。多个连续尾部可选参数、字符串可选参数和循环组合都能生成原生程序。默认参数、泛型函数的可选参数、函数类型里的可选参数和剩余参数仍拒绝。规则见[能力检查](docs/reference/capability.md)与[降低器](docs/reference/lowering.md)，验收见[S3.3 验收记录](docs/validation/s3-03-optional-parameters.md)。

S3.4 块体箭头与匿名函数表达式已实现：无捕获的 `(x: number): number => { ... }` 和 `function (x: number): number { ... }` 会提升成 `_arrow_N` 合成函数；块内 `const` / `let`、`if`、经典 `for`、赋值和 `return` 都按普通函数体降低。事实层补上了匿名函数体和模块级初始化里的局部声明。闭包捕获、`void` 匿名函数、命名嵌套函数和函数值身份比较仍拒绝。规则见[函数与闭包 RFC](docs/language/semantics/functions.md)与[降低器](docs/reference/lowering.md)，验收见[S3.4 验收记录](docs/validation/s3-04-block-functions.md)。

S3.5 可选链 `?.` 第一个切片已实现：`obj?.field`、`s?.length` 和 `arr?.length` 在左侧为空值时直接得到 `undefined`，否则才访问字段或长度。左侧只求值一次，结果类型是 `T | undefined`，可与 `??` 组合；NIR 复用 `is`、`select`、`unwrap`、`wrap`、`field`、`strlen` 和 `len`。事实层用 `op: "?."` 标记可选链。当时 `?.()`、嵌套链、非空具体类型左侧和可选属性仍拒绝。规则见[联合与空值 RFC](docs/language/semantics/unions-null.md)与[降低器](docs/reference/lowering.md)，验收见[S3.5 验收记录](docs/validation/s3-05-optional-chaining.md)。

S3.6 可选元素访问 `?.[]` 已实现：`xs?.[i]` 支持 `number[] | null` / `number[] | undefined` 和字符串数组，结果 `T | undefined`。左侧只求值一次；下标只放在非空分支，左侧为空时不会执行。NIR 复用 `is`、`select`、`unwrap`、`wrap` 和 `index`。元组/字符串可选索引、非空具体类型左侧、多成员结果和嵌套链仍拒绝。规则见[联合与空值 RFC](docs/language/semantics/unions-null.md)与[降低器](docs/reference/lowering.md)，验收见[S3.6 验收记录](docs/validation/s3-06-optional-index.md)。

S3.7 可选调用 `?.()` 已实现：`fn?.(args)` 支持 `F | null` / `F | undefined` 的可空函数值，结果类型是 `R | undefined`。被调用者只求值一次；实参只放在非空分支，左侧为空时不会执行。NIR 复用 `is`、`select`、`unwrap`、`wrap` 和 `invoke`。`void` 函数值、非联合左侧、嵌套链和多成员结果仍拒绝。规则见[联合与空值 RFC](docs/language/semantics/unions-null.md)与[降低器](docs/reference/lowering.md)，验收见[S3.7 验收记录](docs/validation/s3-07-optional-call.md)。

S3.8 数组 `for...of` 已实现：`for (const x of xs)` 和 `for (let x of xs)` 支持同质数组，可迭代对象只求值一次，元素类型必须与循环变量一致。循环体开头读出元素，`break` / `continue` / `return` 和嵌套循环都可生成原生程序；`continue` 在跳转前先递增隐藏下标。NIR 复用 `len`、`index`、`while` 和 `set`。字符串、元组、`var` 循环变量、解构和 `for...in` 仍拒绝。规则见[能力检查](docs/reference/capability.md)与[降低器](docs/reference/lowering.md)，验收见[S3.8 验收记录](docs/validation/s3-08-for-of.md)。

S3.9 可选属性已实现：`y?: T` 存储为 `T | undefined`，`o.y` 和 `o?.y` 都得到 `T | undefined`；对象字面量可以省略可选字段，降低器补 `wrap undefined`。注解变量、返回值、实参、数组元素和嵌套对象上的字面量按目标形状构造，NIR 复用 `wrap` / `field` / `select`。显式 `undefined` 字段值、多成员可选类型、字段写入和结构性放宽仍拒绝。规则见[对象与数组 RFC](docs/language/semantics/objects-arrays.md)与[降低器](docs/reference/lowering.md)，验收见[S3.9 验收记录](docs/validation/s3-09-optional-properties.md)。

S3.10 `do...while` 已实现：循环体至少执行一次，条件在每轮末尾重新求值。降低成 `while (true)` 加末尾 `if (!cond) break`；`continue` 在跳转前先执行一次相同的条件检查，条件为假时直接退出。`break` 和 `return` 跳过条件。NIR 复用 `while`、`if`、`not` 和 `break`。模块级 `do...while` 和条件不是 `boolean` 的写法仍拒绝。规则见[能力检查](docs/reference/capability.md)与[降低器](docs/reference/lowering.md)，验收见[S3.10 验收记录](docs/validation/s3-10-do-while.md)。

S3.11 循环标签已实现：`outer: while`、`do...while`、经典 `for` 和 `for...of` 都可以带标签，`break outer` 直接退出目标循环，`continue outer` 先执行目标循环的更新表达式、`for...of` 下标递增或 `do...while` 尾部条件。栈式标签 `a: b: for` 的两个名字指向同一个循环。降低器在循环帧里记录标签，跳转由内向外解析目标；验证器接受任意外层循环 id；bridge 只为被跳转指向的循环生成 Go 标签。块标签、`if` 标签和模块级标签循环仍拒绝。规则见[循环跳转](docs/reference/jumps.md)与[降低器](docs/reference/lowering.md)，验收见[S3.11 验收记录](docs/validation/s3-11-labeled-loops.md)。

S3.12 复合赋值与自增自减已实现：独立语句与经典 `for` 更新支持 `x += expr`、`x -= expr`、`x *= expr`、`x /= expr` 以及 `x++`、`++x`、`x--`、`--x`。目标必须是可变的局部 `let`；`+=` 支持两个 `number` 加法或两个 `string` 拼接，其余复合赋值与自增自减支持 `number`。降低器先执行右侧准备语句，再用 `binary` 或 `concat` 组合目标当前值并生成 `set` 写回，`for` 循环的无标签与带标签 `continue` 同步执行更新。值位置的复合赋值与自增自减、字段/元素目标和 `%=` 等其他复合赋值仍拒绝。规则见[能力检查](docs/reference/capability.md)与[降低器](docs/reference/lowering.md)，验收见[S3.12 验收记录](docs/validation/s3-12-compound-assign-inc-dec.md)。

S4.1 `@tynel/math` 与 Native ABI 基础已实现：引入编译器内置虚拟命名空间 `@tynel/*` 与独立 Native ABI 注册契约（`compiler/natives`、`tynel-native-abi/1`），提供第一个内置标准库 `@tynel/math`（8 个编译期 binary64 常量与 22 个一元/二元纯数学函数）。命名与重命名导入可在单文件、多文件、函数与泛型函数内部使用，并在 `bridge/go/support` 显式补齐 `round` / `pow` 等 ECMA-262 binary64 与 `-0` / `NaN` 边界；`tynel dump natives` 输出契约快照，构建记录保存 `nativeABI` 与 `identity.toolchain.stdlibSha256`。未知 `@tynel/*` 模块报源码错误，`Math.*` 全局调用仍报 `cap.unknown-callee`，原生函数暂禁止直接作为函数值使用。规划见[Stage 4 计划](docs/plans/stage-4.md)，验收见[S4.1 验收记录](docs/validation/s4-01-math-module.md)。

S4.2 `@tynel/text` 基础切片已实现：在 `tynel-native-abi/1` 与 `@tynel/*` 体系下新增 `@tynel/text`，导出 21 个定长 UTF-16 code unit 纯文本函数（`slice`/`sliceFrom`、`substring`/`substringFrom`、`indexOf`/`indexOfFrom`、`lastIndexOf`/`lastIndexOfFrom`、`includes`/`includesFrom`、`startsWith`/`startsWithAt`、`endsWith`/`endsWithAt`、`trim`/`trimStart`/`trimEnd`、`charAt`、`charCodeAt`、`fromCharCode`、`repeat`）。切片分配独立拷贝并保留孤立代理项，空白裁剪使用 ECMA-262 WhiteSpace 与 LineTerminator（显式保留 `\u0085` 与 `\u180e`），`repeat` 非法次数在运行时按数据错误退出 `6`。语言层字符串下标、`s.slice(...)` 方法与 `split` 仍拒绝。规划见[Stage 4 计划](docs/plans/stage-4.md)，验收见[S4.2 验收记录](docs/validation/s4-02-text-module.md)。

S4.3 `@tynel/process` 与 `@tynel/io` 已实现：`tynel-native-abi/1` 扩展 `EffectIO` 与 `EffectProcess` 副作用标签并登记 7 项新绑定（总计 50 项）。`@tynel/process` 导出 `argCount()`、`argAt(index)` 与 `exit(code): void`（越界参数或非法退出码 `[0, 255]` 之外按数据错误退出 `6`），`@tynel/io` 导出 `writeStdout`、`writeStdoutLine`、`writeStderr` 与 `writeStderrLine`（按源码顺序写入 UTF-8 标准流）；`tynel run` 新增 `-- <args...>` 透传被运行程序参数，全局 `process` 与 `: void` 值位置使用继续拒绝。规划见[Stage 4 计划](docs/plans/stage-4.md)，验收见[S4.3 验收记录](docs/validation/s4-03-process-io-modules.md)。

S4.4 `@tynel/collections` 基础切片已实现：`tynel-native-abi/1` 新增 `EffectAlloc` / `EffectRead` / `EffectMutate`、`TypePattern` 参数化契约及 17 条多态与数组绑定（总计 67 项），NIR 新增 `TypeKindList = "list"` 与 `OpNative.TypeArgs`（支持 `List<T>` 的 `===` / `!==` 引用身份比较）。`@tynel/collections` 导出唯一符号不变品牌类型 `List<T>`（强制 `import type`）与 17 个函数（`listNew`/`listWithCapacity`/`listFromArray`/`listLen`/`listCap`/`listGet`/`listSet`/`listPush`/`listPop`/`listClear`/`listToArray` 与复制语义 `arrayFilled`/`arrayRange`/`arrayAppend`/`arrayConcat`/`arraySlice`/`arraySliceFrom`），对 `listSet`/`listPush`/`arrayAppend` 使用 `NoInfer<T>`，并在 Go bridge 为每个具体元素类型生成无 `any` 装箱的静态 Go IR 辅助函数（弹出与清空槽位使用 `clear` 释放指针引用，越界或非法容量退出 `6`）。`Map` / `Set`、`.push()` 方法与未确定泛型 `listNew()` / `listFromArray([])` 继续拒绝。规划见[Stage 4 计划](docs/plans/stage-4.md)，验收见[S4.4 验收记录](docs/validation/s4-04-collections-module.md)。

S4.5 `@tynel/path` 与 `@tynel/fs` 已实现：`natives.TypePattern` 新增 `PatternObject` 有序对象模式并在 `tynel-native-abi/1` 追加 12 条 `tynel.path.*`（`EffectPure`）与 13 条 `tynel.fs.*`（`EffectIO` / `EffectProcess`）绑定（总计 92 项）；`@tynel/path` 导出编译期字符串常量 `SEP` / `DELIMITER`、`ParsedPath` 与 12 个对齐 POSIX / Node 词法的 UTF-16 纯路径函数；`@tynel/fs` 采用无异常扁平结果模型 `FsStatus`、`FsStat` 与 `FsResult<T>`（`ok` / `code` / `error` / `value`）提供 13 个同步 UTF-8 文本、目录与元数据操作（失败返回 `ENOENT` / `EACCES` / `EISDIR` / `ENOTDIR` / `ENOTEMPTY` / `EEXIST` / `EINVAL` / `EFBIG` 且保留非空安全零值，不退出 `6`），bridge 通过 `OAS2` 多值接续与 `info.fields` 自动构造结果结构体。规划见[Stage 4 计划](docs/plans/stage-4.md)，验收见[S4.5 验收记录](docs/validation/s4-05-path-fs-modules.md)。

S4.6 `@tynel/time` 与标准库发行验收已全部实现并验证：`tynel-native-abi/1` 新增 `EffectClock` 副作用分类与 9 条 `tynel.time.*` 绑定（总计 101 项）；`@tynel/time` 导出 5 个毫秒单位常量（`MILLISECOND`..`DAY`）、`TypeOnly` 接口 `UtcDateTime` / `TimeResult<T>`、5 个时钟/休眠原语（`nowUnixMs` / `nowUnixSec` / `monotonicMs` / `monotonicNs` / `sleepMs`，非法休眠按数据错误退出 `6`）与 4 个严格 UTC 历法/RFC 3339 解析格式化函数（越界与非法日期返回 `ok: false`）。同时确立标准库版本 `tynel-stdlib/1`（8 个模块，`tynel dump stdlib` 输出黄金清单快照），将 `release.json` 升级至 `schemaVersion: 2` 强制校验 `stdlib` / `nativeABI` / `runtimeABI` 摘要（不符按 `release.stdlib-mismatch` 退出 `4`），并把覆盖全部 8 个标准库模块的多文件示例 `examples/stdlib/` 纳入 `./tools/package` 打包自测与 `./tools/clean-build`（干净 worktree `out/clean/s4-06` 全量重建、24 个测试包与空格/中文目录搬移全部通过）。规划见[Stage 4 计划](docs/plans/stage-4.md)，阶段总览与明细见[Stage 4 综合验收报告](docs/validation/stage-4-stdlib.md)及[S4.6 验收记录](docs/validation/s4-06-time-stdlib-release.md)。

S5.1 `toolchain/go/` 补丁清单、锁文件 v2 与 Fork 构筑器已实现并验证：确立 [ADR 0004](docs/decisions/0004-go-toolchain-fork-boundary.md) 与 [Stage 5 计划](docs/plans/stage-5.md)，将原补丁迁移至 `toolchain/go/patches/0001-gc-tynel-inject.patch` 并由 `toolchain/go/patches/manifest.json` 统一登记；将 `tools/toolchain/go.lock.json` 升级至 `schemaVersion: 2`，补齐 `fork`（`tynel-toolchain/1`、规范 `patchSetSha256` 与补丁列表）校验并拒绝游离补丁；新增 `internal/toolchain/fork.go` 与 `./tools/toolchain/build-fork`（支持 `--verify-patches` 严格 `-F 0` 干跑、基于锁定 `go1.27.3-src` 的 `overlay` 构筑与 `--go-bin` 隔离 Go 解析），替代原有 shell + Python 胶水与目录通配；`.work/bridge/stamp.json` 升级至 `schemaVersion: 2` 并在 `internal/build` 与 `internal/release` 联动验证（23 项 bridge 夹具、前端检查、24 个 Go 测试包与空格/中文发行包搬移全绿）。规格见 [S5.1 实施规格](docs/specs/s5-01-toolchain-fork-manifest/spec.md)，验收见 [S5.1 验收记录](docs/validation/s5-01-toolchain-fork-manifest.md)。

S5.2 `cmd/compile/internal/tynel` 模块化与 Go API 隔离层已实现并验证：将原 2,490 行单体 `bridge/go/gc/tynel_bridge.go` 迁出上游 `gc` 包并拆分为 `toolchain/go/overlay/cmd/compile/internal/tynel/` 下的 7 个生产文件（`goir_adapter.go`、`inject.go`、`nir.go`、`types.go`、`natives.go`、`collections.go`、`lower.go`）与单元测试 `tynel_test.go`，上游补丁 `0001-gc-tynel-inject.patch` 收敛为在 `gc/main.go` 仅增加 1 行 import 与 1 行 `tynel.Inject(typecheck.Target)` 调用；全部 Go 编译器内部 API 访问集中隔离在 `goir_adapter.go` 并由 `internal/archtest` 新增的 `TestForkTynelIsolatesGoCompilerInternals` 静态守卫；新增 `./tools/toolchain/build-fork --test-fork`（经 `go test -c -vet=off -tags tynelgc -overlay=...` 直接执行 Fork 内部包单测）并接入 `./tools/test` 与 `./tools/clean-build`（6 项内部包单测、23 项 bridge 夹具、前端检查、24 个 Go 测试包与搬移发行包全绿）。规格见 [S5.2 实施规格](docs/specs/s5-02-compile-internal-tynel/spec.md)，验收见 [S5.2 验收记录](docs/validation/s5-02-compile-internal-tynel.md)。

S5.3 NIR `Pos` → Go `src.XPos` 源码位置映射已实现并验证：在 `toolchain/go/overlay/cmd/compile/internal/tynel/pos.go` 新增纯标准库位置映射与确定性路径规范化（自动剥离模块内绝对路径公共目录前缀，绝不将宿主绝对路径写入 `src.PosBase`），经 `goir_adapter.go` 隔离封装把真实 `.ts` 相对路径与行列号贯穿函数、`fn.Endlineno`、参数、语句、表达式及编译期坏 NIR 报错；单文件（`examples/add.ts`）、多文件合并（`examples/quote/main.ts`）与泛型单态化（`generic.ts`）在 `go tool objdump` 中均输出真实 `.ts` 相对路径与行号，跨工作目录构建与 NIR 快照回放保持逐字节一致，非法/负行列或缺失 `pos` 安全回退且坏 NIR 报错可精确定位（8 项内部包单测、25 项 bridge 夹具、前端检查、24 个 Go 测试包与搬移发行包全绿）。规格见 [S5.3 实施规格](docs/specs/s5-03-nir-pos-xpos/spec.md)，验收见 [S5.3 验收记录](docs/validation/s5-03-nir-pos-xpos.md)。

S5.4 Tynel Runtime 适配层与模块化原生支持已实现并验证：将 1,594 行单体 `bridge/go/support/support.go` 拆分为可直接 `go test` 的核心适配包 `runtime/tynelrt`（UTF-16 `String`、binary64 格式化、退出 `6` 无 panic 栈的 `DataError` 与边界检查）及 8 个原生域支持包 `runtime/{math,text,io,process,collections,path,fs,time}`，`bridge/go/support/support.go` 收敛为 211 行极薄 `package main` 转发入口（零 `src/runtime` 补丁）；`internal/build` 的 `SupportSHA256`、`tools/release` 与 `internal/release` 同步覆盖 `runtime/` 非测试源码，`internal/archtest` 新增 `TestRuntimePackagesStayIsolated` 与 `TestNoUpstreamRuntimePatches`，`tests/native` 新增 `TestRuntimeBoundaries` 验证 `GOGC=1`、深递归栈增长、退出 `6` 与栈溢出隔离及 Mach-O 白名单（8 项 Fork 单测、26 项 bridge 夹具、前端检查、33 个 Go 测试包与搬移发行包全绿）。适配契约见 [Runtime 适配契约](docs/reference/runtime-adapter.md)，规格见 [S5.4 实施规格](docs/specs/s5-04-runtime-adapter/spec.md)，验收见 [S5.4 验收记录](docs/validation/s5-04-runtime-adapter.md)。

S5.5 `compiler/backend` 抽象、编译型 Go 工具包装器与 `tynel-toolchain/1` 已实现并验证：新增零 `internal/` 依赖的中立后端接口包 `compiler/backend` 与 Go Fork 后端实现 `internal/backend/gofork`，将 `goBuildEnv`、`-toolexec` 引号编码、`checkStamp` 与显式 `go`/`compile`/`link`/`asm`/`toolexec` 路由从 `internal/build` 剥离；新增编译型 Go 工具包装器 `cmd/tynel-toolexec`（随 `./tools/toolchain/build-fork` 同步构筑至 `.work/bridge/toolexec` 并纳入 `.work/bridge/stamp.json`，替代并删除 `/bin/sh` `bridge/go/toolexec`，强制工具白名单与根内/符号链接边界）；落地 `tynel-toolchain/1` 确定性快照、`tynel dump toolchain` 与黄金快照 `internal/toolchain/testdata/toolchain.golden.json` 并统一 `version`/`toolchain` 展示；升级 `build.Identity` 与 `release.json` 至 schema v3（篡改 `toolchain` 按 `release.toolchain-mismatch` 退出 `4`），并扩展 `internal/archtest` 守卫后端中立性、前后端单向依赖与 `internal/build` 零 `-toolexec` 耦合（8 项 Fork 单测、26 项 bridge 夹具、前端检查、35 个 Go 测试包、搬移发行包与篡改/逃逸探针全绿）。规格见 [S5.5 实施规格](docs/specs/s5-05-backend-toolexec-toolchain/spec.md)，验收见 [S5.5 验收记录](docs/validation/s5-05-backend-toolexec-toolchain.md)。

S5.6 全源码自举（`source-bootstrap`）、上游同步演练与 Stage 5 综合验收已完成：新增 `internal/toolchain/bootstrap.go`（`./tools/toolchain/bootstrap`）与 `internal/toolchain/sync.go`（`./tools/toolchain/sync-check`），从锁定 `go1.27.3-src` 与补丁集经受控 `src/make.bash` 完整自举 `go`/`compile`/`link`/`asm`/`runtime`（耗时 66.1 秒，写入 `source-bootstrap` 戳记并在 `toolchain.json` 保留 `seed-sdk` 支持一键回滚至 `overlay`），同步扩展 `tools/clean-build --bootstrap` 与 `tools/independent-run`；在 `source-bootstrap` 与 `overlay` 双模式下均通过 8 项 Fork 单测、26 项 bridge 夹具、前端检查、35 个 Go 测试包、5 个示例（输出逐字节一致且 `objdump` 携带 `.ts` 行号）、15,704 文件搬移发行包（`release.json` v3）与 macOS Seatbelt 独立运行验收；对模拟漂移上游执行 `sync-check` 明确报 `fork.sync-conflict`（退出 `4`）并输出冲突 hunk，回滚后恢复 `overlay` 黄金快照，宿主 Go 与锁定上游源码树全程未改。维护与升级回滚步骤见 [Go Fork 维护手册](docs/reference/toolchain-fork.md)，Stage 5 全部 S5.0–S5.6 总结见 [Stage 5 综合验收报告](docs/validation/stage-5-toolchain-fork.md)。

Stage 6 工具链与开发者体验（S6.0–S6.7）已全部实现并收口：沿 [ADR 0005](docs/decisions/0005-developer-tooling-and-package-boundary.md) 与 [Stage 6 实施计划](docs/plans/stage-6.md) 收敛单个 `tynel` CLI 入口，依次交付 `tynel init` / `tynel pkg`（原生 `tynel.json` 与 `tynel.lock` 供应链锁校验、`.work/pkg/` 内容寻址缓存与 `build.Identity` v4）、`tynel fmt`（AST 增量规范化、幂等与语法自检）、`tynel test` 与第 9 个标准库模块 `@tynel/test`（111 项 Native ABI 绑定、子进程隔离与退出码 `7`）、`tynel doc`（JSDoc、`frontend.Facts` 与标准库确定性文档）、`tynel lsp`（`bridge/tsgo/consumer -serve` 常驻会话与 `internal/lsp` 双向 UTF-16 协议，守住 `typescript-go` 零外泄）、受控 `--debug` / `--profile=cpu|mem` 与零第三方依赖 `tynel debug` / `tynel profile`（严守 ADR 0004 零 `src/runtime` 补丁与默认构建零 `runtime/pprof` 符号），以及 S6.7 分层跨平台交叉构建（`runtime/fs` Win32/POSIX 拆分、全部 11 个 `runtime/...` 包四目标编译通过、Tier 1 `darwin/arm64` 实机运行验证与 Tier 2 `linux/arm64` / `linux/amd64` / `windows/amd64` 纯 Go `CGO_ENABLED=0` ELF/PE32+ 交叉构建及 `tynel dump targets`）；全量 9 项 Fork 单测、44 个 Go 测试包（含新用户端到端闭环回归）、26 项 `bridge/go/check`、全部 `bridge/tsgo/check`、`./tools/clean-build --out out/clean/s6-07`（15,703 文件搬移发行包）与 `./tools/independent-run` 全部通过。详见 [开发者工具链参考](docs/reference/tooling.md)、[分层跨平台目标支持参考](docs/reference/targets.md) 与 [Stage 6 综合验收报告](docs/validation/stage-6-tooling.md)。
