# S4.3 `@tynel/process` 与 `@tynel/io` 实施规格

> 状态：已实现并验证
> 依赖：S4.1 `@tynel/math` 与 Native ABI 基础（`51dc1eb`）、S4.2 `@tynel/text` 基础切片（`a82c1b7`）
> 目标小节：[Stage 4 实施计划](../../plans/stage-4.md) S4.3「`@tynel/process` 与 `@tynel/io`」

## 1. 目标

在已验证的 `@tynel/*` 虚拟模块与 `tynel-native-abi/1` 契约基础上，补齐带可观察副作用的两类原生系统基础模块：

- **`@tynel/process`**：读取命令行用户参数（`os.Args[1:]`）与受控进程退出状态；
- **`@tynel/io`**：按源码求值顺序直接向标准输出（`stdout`）与标准错误（`stderr`）写入 UTF-8 文本，补充 `console.log` 之外的无自动换行输出及 stderr 错误报告能力。

同时扩展 `tynel run` 命令行支持 `-- <args...>` 透传被运行程序参数，使开发与构建两条路径都能传入真实 CLI 参数：

```ts
import { argCount, argAt, exit } from "@tynel/process";
import { writeStdout, writeStdoutLine, writeStderrLine } from "@tynel/io";

writeStdout("count=");
if (argCount() === 0) {
  writeStderrLine("missing arg");
  exit(2);
}

writeStdoutLine(argAt(0));
```

必须满足以下契约：

1. **命名空间、签名与导入边界**：
   - 支持从 `"@tynel/process"` 与 `"@tynel/io"` 命名导入及重命名导入，可在模块顶层、普通函数与箭头函数体中直接调用（函数体与模块顶层遵循现有作用域规则）；
   - **`@tynel/process` 导出（3 个固定签名原生函数，0 个常量）**：
     - `argCount(): number`（零参数）：返回用户传入的命令行参数个数（对应 `os.Args[1:]` 长度，`>= 0`，不含可执行程序自身路径）；
     - `argAt(index: number): string`：返回第 `index`（0 基）个用户参数，按 UTF-8 转 UTF-16 `string` 存储；若 `index` 非整数、`NaN`、`±Infinity`、`< 0` 或 `>= argCount()`，按 Tynel 运行时数据错误写入 stderr 并以退出状态 `6` 终止；
     - `exit(code: number): void`：立即刷出当前标准流后以受控退出码终止进程；若 `code` 非整数、`NaN`、`±Infinity`、`< 0` 或 `> 255`，按 Tynel 运行时数据错误以状态 `6` 终止，防止 POSIX 状态低 8 位截断把 `256` 静默变成 `0`；
   - **`@tynel/io` 导出（4 个固定签名原生函数，0 个常量）**：
     - `writeStdout(text: string): void`：将 `tynelString` 经 UTF-16 解码为 UTF-8 后写入 `os.Stdout`，不附加换行；
     - `writeStdoutLine(text: string): void`：写入 `text` 的 UTF-8 编码及末尾 `"\n"` 到 `os.Stdout`；
     - `writeStderr(text: string): void`：写入 `text` 的 UTF-8 编码到 `os.Stderr`，不附加换行；
     - `writeStderrLine(text: string): void`：写入 `text` 的 UTF-8 编码及末尾 `"\n"` 到 `os.Stderr`；
   - 保持现有语言控制流规则：`exit(code)` 在本切片声明为 `: void`，在值返回函数中若仅调用 `exit(code)` 仍由 TypeScript / 能力检查按原有 `return` 路径要求处理，不引入 `never` 不可达分支改写。
2. **副作用排序与 `void` 值边界**：
   - `writeStdout*` / `writeStderr*` / `exit` 与其它语句或嵌套实参严格按源码顺序执行，不被常量折叠或延迟重排；
   - 把 `: void` 的原生调用放到常量初始值、`console.log(...)`、实参或表达式操作数等值位置时，继续由前端或能力检查（`cap.void-value`）拒绝；
   - 原生函数仍禁止直接作为一等函数值使用（`cap.unsupported-syntax`）；全局 `process` / `Deno` / Go `os` 包均继续拒绝。
3. **`tynel run` 参数透传**：
   - 扩展 CLI `run` 语法为 `tynel run <file.ts> [--root <目录>] [--target <平台>] [-- <程序参数...>]`；
   - `--` 之后的所有参数原样作为被运行程序的用户参数（即 `os.Args[1:]`），不被 `tynel` 当作自身选项解析或拒绝；
   - `check`、`build`、`dump`、`build-ir` 出现 `--` 时明确按用法错误（退出 `2`）拒绝。

## 2. 非目标

- 不提供 `args(): string[]` 复合数组返回绑定或 `@tynel/collections` 集合操作。
- 不支持阻塞式 stdin 读取（`readLine` / `readAll`）、环境变量读写（`env`）、目录切换、信号捕获或子进程派生。
- 不开放任意文件描述符打开、文件系统操作（属于 S4.5 `@tynel/path` 与 `@tynel/fs`）。
- 不在本切片把 `exit` 设为 `never` 或改变 `BlockReturns` 终止路径分析。

## 3. Native ABI 副作用分类与绑定契约

### 3.1 `compiler/natives`

- 扩展 `Effect` 枚举以区分纯计算与带副作用原语（保留 `Version = 1` 与现有 `43` 条绑定不变）：
  - `EffectPure Effect = "pure"`（`@tynel/math`、`@tynel/text`）
  - `EffectProcess Effect = "process"`（进程参数与退出控制）
  - `EffectIO Effect = "io"`（标准流输出副作用）
- 注册 7 条新绑定（总计 `50` 条）：
  - `tynel.process.arg_count` (`[] -> TypeNumber`, `EffectProcess`)
  - `tynel.process.arg_at` (`[TypeNumber] -> TypeString`, `EffectProcess`)
  - `tynel.process.exit` (`[TypeNumber] -> TypeVoid`, `EffectProcess`)
  - `tynel.io.write_stdout` (`[TypeString] -> TypeVoid`, `EffectIO`)
  - `tynel.io.write_stdout_line` (`[TypeString] -> TypeVoid`, `EffectIO`)
  - `tynel.io.write_stderr` (`[TypeString] -> TypeVoid`, `EffectIO`)
  - `tynel.io.write_stderr_line` (`[TypeString] -> TypeVoid`, `EffectIO`)
- 同步更新 `compiler/natives/testdata/native-abi-v1.json` 与 `natives_test.go`（校验 `Effect` 合法性及全部 50 条绑定）。

### 3.2 `compiler/stdlib`

- 新增嵌入式声明文件 `compiler/stdlib/declarations/process.d.ts`（3 个函数）与 `compiler/stdlib/declarations/io.d.ts`（4 个函数）；
- 在 `compiler/stdlib/stdlib.go` 注册 `"@tynel/process"`（`VirtualPath: "/__tynel__/stdlib/process.d.ts"`）与 `"@tynel/io"`（`VirtualPath: "/__tynel__/stdlib/io.d.ts"`）；
- 更新 `compiler/stdlib/stdlib_test.go`，覆盖全部 4 个内置标准库模块（`@tynel/math`、`@tynel/text`、`@tynel/process`、`@tynel/io`），特别支持零参数函数（`argCount()`）与 `void` 返回值声明的双向核对。

## 4. 前后端链路检查与改造

1. **NIR 校验（`compiler/nir/verify_test.go`）**：
   - 验证零参数 `OpNative`（`tynel.process.arg_count`、`Args: nil`、`Type: TypeNumber`）与 `OpDiscard` 包裹 `TypeVoid` `OpNative`（`tynel.io.write_stdout`、`tynel.process.exit`）均可通过 `nir.Verify`；
   - 验证将 `TypeVoid` `OpNative` 写入 `OpLet` 或传入需 `number` / `string` 的实参位置时，按 `nir.local-type` / `nir.arg-type` / `nir.result-type` 拒绝。
2. **能力检查与合并校验（`compiler/capability`、`compiler/merge`、`compiler/frontend/validate.go`）**：
   - 验证零参数与 `void` 返回的合成 `DeclStdlib` 在多文件合并后仍通过 `Facts.Validate()`；
   - 验证把 `writeStdout("x")` 传入 `console.log(...)` 或 `const x = ...` 均按预期在前端或能力检查拒绝。
3. **Runtime 支持与 Go Bridge（`bridge/go`）**：
   - 在 `bridge/go/support/support.go` 实现 `tynelProcessArgCount`、`tynelProcessArgAt`、`tynelProcessExit`、`tynelIOWriteStdout`、`tynelIOWriteStdoutLine`、`tynelIOWriteStderr`、`tynelIOWriteStderrLine`；
   - 抽取共享整数参数索引校验辅助函数供数组索引与 `argAt` 复用，抽取共享 UTF-16→UTF-8 流写入辅助函数供 `tynelPrintString` 与 4 个 I/O 函数复用；
   - 在 `bridge/go/gc/tynel_bridge.go` 的 `nativeSupportMap` 注册上述 7 个映射（`isVoidCall` 已支持 `OpNative` 且 `e.Type == typeVoid`）。
4. **CLI 参数透传（`cmd/tynel`）**：
   - 更新 `programRunner.Run(path string, args []string, stdout, stderr io.Writer) (int, error)` 及其实现与测试替身；
   - 扩展 `parseSourceArgs` 与 `help.go`，支持 `tynel run ... -- <args...>`，其余命令禁止 `--`。

## 5. 测试与验收计划

1. **单元测试与契约回归**：
   - `compiler/natives/natives_test.go`：校验 50 条绑定与 `EffectPure` / `EffectIO` / `EffectProcess`；
   - `compiler/stdlib/stdlib_test.go`：校验 `@tynel/process`（3 个导出）与 `@tynel/io`（4 个导出）；
   - `compiler/nir/verify_test.go`：覆盖零参数与 `void` 返回的 `OpNative` 正反向检查。
2. **Bridge 独立夹具与源码回归**：
   - 新增 `bridge/go/testdata/native-process-io.nir.json` 并接入 `./bridge/go/check`（核对 stdout、stderr 分离输出与非 0 退出码）；
   - 新增 `tests/source/testdata/io-order.ts`（无参数、验证 `writeStdout`、`writeStdoutLine`、`writeStderr`、`writeStderrLine`、`console.log` 与带副作用实参的交替执行顺序、`argCount() === 0` 与 `exit(0)`），纳入 `tests/source` 并在 `reference.json` 通过 Node 22 `@tynel/io` + `@tynel/process` loader 对照 stdout；
   - 新增 `tests/source/testdata/errors/` 负向用例：
     - `process-global.ts`：`console.log(process.argv.length);` → `TS2304` / `cap`；
     - `io-void-value.ts`：`import { writeStdout } from "@tynel/io"; console.log(writeStdout("a"));` → `cap.void-value`（退出 3）；
     - `process-function-value.ts`：`import { exit } from "@tynel/process"; const f = exit;` → `cap.unsupported-syntax`（退出 3）。
3. **多文件 CLI 参数透传、stderr 分离与退出码测试（`cmd/tynel/stdlib_test.go`）**：
   - 多文件项目同时导入 `@tynel/process`、`@tynel/io`、`@tynel/text` 与 `@tynel/math`：
     - 分别通过 `tynel build` 产出后传参执行，以及 `tynel run --root dir main.ts -- alpha --beta "中文😀"` 运行；
     - 核对 stdout 精确内容、stderr 精确内容以及受控退出状态（如 `0`、`42`）；
     - 核对越界 `argAt`（负数 / 超过 `argCount()`）与非法 `exit` 码（`-1`、`1.5`、`256`）退出 `6` 并写出 `"tynel: 数据错误："`；
     - 核对非 `run` 命令传 `--` 报用法错误退出 `2`。

## 6. 验收命令与文档同步

```zsh
# 检查代码格式、空白字符与文档站内相对链接。
gofmt -l compiler internal cmd bridge/go/support bridge/go/gc bridge/tsgo/_adapter bridge/tsgo/consumer tests
git diff --check

# 严格串行重编并验证 bridge、前端适配消费者与全量 23 个 Go 包。
./bridge/go/build && ./bridge/go/check && ./tools/toolchain/prep --frontend-only && ./bridge/tsgo/check && go test -p 1 -count=1 ./compiler/... ./cmd/... ./internal/... ./tests/...
```

全部通过后再更新 [stage-4.md](../../plans/stage-4.md)、[support.md](../../reference/support.md)、[compatibility.md](../../language/compatibility.md)、[capability.md](../../reference/capability.md)、[lowering.md](../../reference/lowering.md)、[nir.md](../../reference/nir.md)、[cli.md](../../reference/cli.md)、[semantics/README.md](../../language/semantics/README.md)、[README.md](../../../README.md) 及新增 `docs/validation/s4-03-process-io-modules.md`。
