# S4.3 验收：`@tynel/process` 与 `@tynel/io`

> 验证日期：2026-11-17（本地实际运行时间，不是 Git 提交时间）
> 目标：darwin/arm64
> 关联：[Stage 4 计划](../plans/stage-4.md)、[S4.3 实施规格](../specs/s4-03-process-io-modules/spec.md)、[S4.3 任务清单](../specs/s4-03-process-io-modules/tasks.md)、[兼容性矩阵](../language/compatibility.md)、[命令行参考](../reference/cli.md)

## 1. 范围

本轮实现并验证：

- `compiler/natives`：扩展副作用标签 `EffectPure` / `EffectIO` / `EffectProcess` 与 `Effect.Valid()`，保留已有 43 项绑定不变并追加 7 项 `tynel.process.*` / `tynel.io.*` 原生绑定（总计 50 项），更新 `compiler/natives/testdata/native-abi-v1.json` 与 `natives_test.go`；
- `compiler/stdlib`：新增 `declarations/process.d.ts` 与 `declarations/io.d.ts`，抽取 `buildNativeModule` 辅助构造函数注册 `"@tynel/process"`（3 项）与 `"@tynel/io"`（4 项），并在 `stdlib_test.go` 完成零参数与 `: void` 返回声明的双向核对；
- `compiler/nir/verify_test.go`：覆盖零参数 `OpNative`（`tynel.process.arg_count`）与 `OpDiscard` 里的 `TypeVoid` `OpNative`（`tynel.io.write_stdout`、`tynel.process.exit`）正反向校验；
- `bridge/go/support` 与 `bridge/go/gc`：实现 7 个 `tynelProcess*` / `tynelIO*` 支持函数并注册到 `nativeSupportMap`；抽取 `tynelWriteStream` 与 `tynelRequireIntInRange` 共享助手，保证越界 `argAt` 与非 `[0, 255]` 或非整数 `exit` 均按数据错误退出 `6`；
- `cmd/tynel`：扩展 `tynel run <file.ts> [-- args...]` 透传用户命令行参数（其余命令禁止 `--` 并报 `cli.bad-flag` 退出 `2`），同步 `help.go` 与测试替身；
- 正反向测试、Node 22 对照与 CLI 集成验证：新增 `bridge/go/testdata/native-process-io.nir.json`、`tests/source/testdata/io-order.ts`、`3` 个 `errors/*` 负向用例、Node 22 `@tynel/io` / `@tynel/process` ESM loader，以及 `cmd/tynel/stdlib_test.go` 多文件参数透传与数据错误测试。

## 2. Native ABI 与 NIR 形状

```zsh
# 查看 Native ABI 快照中的绑定数量（期望 50 项）与 process / io 副作用标签。
go run ./cmd/tynel dump natives | grep -c '"id": "tynel\.'

# 导出 io-order.ts 经过验证的 NIR。
go run ./cmd/tynel dump nir tests/source/testdata/io-order.ts
```

`traceText` 中 `writeStdout(tag)` 降成的 NIR 节选（省略路径与位置细节）：

```json
{
  "op": "discard",
  "value": {
    "op": "native",
    "function": "tynel.io.write_stdout",
    "args": [
      { "op": "param", "name": "tag" }
    ],
    "type": 3
  }
}
```

## 3. 原生执行、Bridge 夹具与 Node 22 等价对照

```zsh
# 运行单文件 io-order.ts：验证 writeStdout / writeStdoutLine / console.log 顺序、argCount 与 exit(0)。
go run ./cmd/tynel run tests/source/testdata/io-order.ts

# 验证独立手工 NIR 原生夹具 native-process-io.nir.json（含参数透传、stderr 分离与 exit(42)）。
./bridge/go/build && ./bridge/go/check

# 验证与 Node v22.14.0（ESM @tynel/io 与 @tynel/process loader）的 stdout 逐字节一致。
go test ./tests/source -run 'TestPrograms/io-order$|TestNodeReference/io-order$' -v
```

实际验证输出：

- `tests/source/testdata/io-order.ts` 输出 stdout `"A-B:C\nD\nE:F\n0\n42\nG:9\nH\n1\n"`（`exit(0)` 之后的 `"UNREACHABLE"` 不执行），`TestNodeReference/io-order` 与 Node v22.14.0 完全一致；
- `./bridge/go/check` 新增第 20 项 `PASS native 标准流写入、命令行参数计数与受控 exit(42)` 通过（stdout=`out:ok\n2`、stderr=`err:bad`、exit=`42`）。

## 4. 负向、参数透传与运行时数据错误用例

```zsh
# 检查 @tynel/io 与 @tynel/process 的负向源码/能力用例。
go test ./tests/source -run 'TestErrors/(io-void-value|process-function-value|process-global)$' -v

# 验证 4 个标准库多文件协作、tynel run -- <args...> 透传、stdout/stderr 分离与退出 6 边界。
go test ./cmd/tynel -run 'TestDumpNativesCommand|TestStdlibProcessAndIOMultiFileCLI|TestProcessDataErrorsExit6' -v
```

实际结果：

| 用例 | 退出状态 | 阶段 / 来源 | 诊断或行为 |
| --- | --- | --- | --- |
| `errors/io-void-value.ts` | 3 | `capability` | `cap.void-value`：`: void` 的 `writeStdout` 调用不能传给 `console.log` |
| `errors/process-function-value.ts` | 3 | `capability` | `cap.unsupported-syntax`：原生函数 `exit` 不能直接作为一等函数值使用 |
| `errors/process-global.ts` | 1 | `frontend` | `TS2591`：全局 `process` 未定义，必须从 `@tynel/process` 导入 |
| `tynel run ... -- "  alpha " "--flag" "-v" "中文😀"` | 42 | `cli` / `runtime` | `--flag` / `-v` 不触发选项错误，原样透传为 `argAt(0..3)`；stdout=`n=4\nalpha\n--flag\n-v\n中文😀\n`、stderr 含 `first=  alp\n` |
| `tynel check ... -- x` | 2 | `cli` | `cli.bad-flag`：非 `run` 命令拒绝 `--` |
| `argAt` 越界 / `exit` 非法码（`1.5` / `-1` / `256`） | 6 | `runtime` | 写 `"tynel: 数据错误：..."` 到 stderr 并以状态 `6` 退出，不产生 Go panic |

## 5. 全量验收命令与结果

```zsh
# 检查代码格式、空白字符与文档站内相对链接。
gofmt -l compiler internal cmd bridge/go/support bridge/go/gc bridge/tsgo/_adapter bridge/tsgo/consumer tests
git diff --check

# 严格串行重编并验证 bridge、前端适配消费者与全量 23 个 Go 包。
./bridge/go/build && ./bridge/go/check && ./tools/toolchain/prep --frontend-only && ./bridge/tsgo/check && go test -p 1 -count=1 ./compiler/... ./cmd/... ./internal/... ./tests/...
```

实际结果：

- `gofmt -l` 与 `git diff --check` 无输出，文档站内相对链接检查通过；
- `./bridge/go/check` 全部 20 项检查通过；
- `./tools/toolchain/prep --frontend-only && ./bridge/tsgo/check` 全部通过；
- 全量 Go 测试 23 个包全部通过（含 `compiler/natives`、`compiler/stdlib`、`compiler/nir`、`cmd/tynel`、`internal/archtest`、`tests/native`、`tests/source`）。

## 6. 本切片边界

- 命令行参数接口为 `argCount()` 与 `argAt(index)`，不返回 `string[]` 复合数组；不包含阻塞 stdin 读取与环境变量读取。
- `exit(code)` 声明为 `: void`，仅支持 `[0, 255]` 整数码；函数返回路径仍按既有规则判定，暂未开放 `: never` 不可达控制流分析。
- 仅在 `darwin/arm64` 完成原生与 Node 22 对照验收；Runtime ABI v1 保持不变。
