# S6B.12 规格说明：`@tynel/io` 输入与 `@tynel/process` 完整化

> 状态：已定稿（2026-11-30）
> 关联决策：[ADR 0006](../../decisions/0006-bootstrap-readiness-language-and-stdlib.md)、[Stage 6B 实施计划](../../plans/stage-6b.md)

## 1. 目标与边界

在不破坏既有 12 个标准库模块与 188 项 Native ABI 绑定的前提下，补齐 `@tynel/io` 的标准输入读取能力与 `@tynel/process` 的参数数组、环境变量、当前目录及受控同步子进程 `exec` 能力（零 `any`、零反射、零 `unsafe`、零 `src/runtime` 补丁、四目标 `CGO_ENABLED=0` 交叉编译通过）。

- **零破坏兼容**：`tynel-stdlib/1` 维持 `12` 个模块；`tynel-native-abi/1` 从 `188` 项扩充至 **`196`** 项（`@tynel/io` `+3`、`@tynel/process` `+5`）。
- **无异常显式结果模型**：所有 I/O 错误与子进程启动/退出/超时状态均通过扁平结果对象返回，绝不 panic。

## 2. 模块导出契约

### 2.1 `@tynel/io`（`compiler/stdlib/declarations/io.d.ts`）

保留原有 4 项写入函数，新增 1 项 `TypeOnly` 类型 + 3 项原生函数（共 8 项导出）：

- `IoResult<T>`：`{ readonly ok: boolean; readonly value: T; readonly eof: boolean; readonly error: string; }`
- `readStdinAll(): IoResult<string>`（`tynel.io.read_stdin_all`）：读取当前 stdin 剩余全部字节并按 UTF-8 解码返回；到达末尾（空输入）返回 `{ ok: true, value: "", eof: true, error: "" }`，非空读取返回 `{ ok: true, value, eof: true, error: "" }`。
- `readStdinLine(): IoResult<string>`（`tynel.io.read_stdin_line`）：按缓冲逐行读取，去除行尾 `\n`（及 `\r\n` 中的 `\r`）；读到内容（含无换行尾行）返回 `{ ok: true, value: line, eof: false, error: "" }`；已在 EOF 且无剩余字节时返回 `{ ok: true, value: "", eof: true, error: "" }`。
- `readStdinBytes(): IoResult<Bytes>`（`tynel.io.read_stdin_bytes`）：读取当前 stdin 剩余全部原始字节为 `Bytes`。

### 2.2 `@tynel/process`（`compiler/stdlib/declarations/process.d.ts`）

保留原有 3 项函数（`argCount`、`argAt`、`exit`），新增 3 项 `TypeOnly` 类型 + 5 项原生函数（共 11 项导出）：

- `ProcessResult<T>`：`{ readonly ok: boolean; readonly value: T; readonly error: string; }`
- `ExecOptions`：`{ readonly program: string; readonly args: string[]; readonly cwd: string; readonly env: string[]; readonly clearEnv: boolean; readonly stdin: string; readonly timeoutMs: number; }`
  - `cwd` 为 `""` 时继承当前工作目录；
  - `clearEnv` 为 `false` 时继承父进程环境并追加 `env`（`"KEY=VALUE"` 条目）；`true` 时仅使用 `env`；
  - `stdin` 作为 UTF-8 字节流喂给子进程标准输入；
  - `timeoutMs === 0` 表示不设超时；`> 0` 表示毫秒超时上限；负数、非整数或非有限数按数据错误退出状态 `6`。
- `ExecResult`：`{ readonly ok: boolean; readonly exitCode: number; readonly stdout: string; readonly stderr: string; readonly timedOut: boolean; readonly errorMessage: string; }`
  - 子进程正常退出码为 `0` 时 `ok: true, exitCode: 0`；
  - 非零退出码时 `ok: false, exitCode: <n>, timedOut: false`（保留完整 `stdout`/`stderr`）；
  - 超时终止时 `ok: false, exitCode: -1, timedOut: true`；
  - 空命令名、不存在可执行文件、无效 `cwd` 或非法 `env` 条目（不含 `=`）时返回 `ok: false, exitCode: -1, timedOut: false, errorMessage: <说明>`。
- `args(): string[]`（`tynel.process.args`）：返回用户参数数组的新副本（不含 `argv[0]`）。
- `getEnv(name: string): string | undefined`（`tynel.process.get_env`）：精确区分「未设置」（`undefined`）与「设为空串」（`""`）。
- `envKeys(): string[]`（`tynel.process.env_keys`）：返回当前进程环境变量键名的去重字典序数组。
- `cwd(): ProcessResult<string>`（`tynel.process.cwd`）：返回当前工作目录路径。
- `exec(options: ExecOptions): ExecResult`（`tynel.process.exec`）：同步执行受控子进程并捕获输出与退出状态。

## 3. 验收标准

- 正向：管道喂入多行/中文/二进制 stdin 并由 `readStdinLine`/`readStdinAll`/`readStdinBytes` 完整读回；`args()` 返回隔离副本；`getEnv` 区分空串与未设置；`envKeys()` 严格升序；`cwd()` 返回有效路径；`exec` 覆盖正常退出、非零退出、stdin 透传、环境变量覆盖/隔离（`clearEnv: true`）、自定义 `cwd` 与超时终止；`GOGC=1 GOMAXPROCS=1` 压测通过。
- 负向：空命令名、不存在程序、不存在 `cwd`、非法 `env` 返回 `ExecResult`（`ok: false`）；`timeoutMs` 为负/小数/`NaN` 按数据错误退出 `6`；`console.log(cwd())` 被 `cap.bad-console-call` 拒绝；非法实参被 TS2345 拒绝；四目标 `CGO_ENABLED=0` 交叉编译通过。
