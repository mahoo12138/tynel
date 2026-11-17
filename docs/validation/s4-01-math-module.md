# S4.1 验收：`@tynel/math` 与 Native ABI 基础

> 验证日期：2026-11-17（本地实际运行时间，不是 Git 提交时间）
> 目标：darwin/arm64
> 关联：[Stage 4 计划](../plans/stage-4.md)、[S4.1 实施规格](../specs/s4-01-math-module/spec.md)、[S4.1 任务清单](../specs/s4-01-math-module/tasks.md)、[操作支持表](../reference/support.md)、[兼容性矩阵](../language/compatibility.md)

## 1. 范围

本轮实现并验证：

- 独立契约包 `compiler/natives`：建立 `tynel-native-abi/1` 契约与 22 个纯数学原生绑定（`"tynel.math.*"`），提交 `compiler/natives/testdata/native-abi-v1.json` 黄金快照并暴露 `tynel dump natives`；
- 内置标准库目录 `compiler/stdlib`：嵌入虚拟声明 `compiler/stdlib/declarations/math.d.ts`（8 个 IEEE 754 binary64 编译期常量 `PI`、`E`、`LN2`、`LN10`、`LOG2E`、`LOG10E`、`SQRT1_2`、`SQRT2` 与 17 个一元 + 5 个二元函数），提供 `IsSpecifier` / `Lookup` / `Digest`；
- 前端与项目路径集成：`bridge/tsgo/_adapter` 通过虚拟模块与 `CompilerOptions.Paths` 解析 `@tynel/math`，`internal/host` 将 `compiler/` 下非测试 `.d.ts` 纳入前端宿主哈希；
- 多文件图、符号表与合并路径：`compiler/graph` 识别 `@tynel/*` 并把标准库摘要写入 `g.Stdlib`（拒绝未知 `@tynel/*`），`compiler/modules`、`compiler/frontend`（`DeclStdlib`）与 `compiler/merge` 在跨模块降低前去重并安全重映射；
- NIR `OpNative` 与固定支持实现：在 `compiler/nir` 增加 `OpNative = "native"` 编解码与绑定校验，在 `compiler/lower` 将常量内联为 `OpNumber`、原生调用按从左到右求值降为 `OpNative`，在 `bridge/go/support` 补齐 22 个 `tynelMath*` 函数（含 ECMA-262 `round` / `pow` / `min` / `max` 边界）；
- 构建身份联动：`internal/build` 在 `Toolchain.StdlibSHA256` 与 `Record.NativeABI` 记录标准库摘要与 Native ABI 版本，同时保持 `Runtime ABI v1` 契约不变。

## 2. Native ABI 与 NIR 形状

```zsh
# 查看 Native ABI v1 契约快照（前 25 行）。
go run ./cmd/tynel dump natives | head -n 25
```

快照节选：

```json
{
  "schemaVersion": 1,
  "name": "tynel-native-abi",
  "version": 1,
  "target": "darwin/arm64",
  "bindings": [
    {
      "id": "tynel.math.abs",
      "params": [
        1
      ],
      "result": 1,
      "effect": "pure",
      "targets": [
        "darwin/arm64"
      ],
      "doc": "绝对值"
    }
  ]
}
```

```zsh
# 导出 math.ts 经过验证的 NIR。
go run ./cmd/tynel dump nir tests/source/testdata/math.ts
```

常量 `PI` 与双参数原生调用 `pow(trace(101, 2), trace(102, 3))` 在 NIR 中的节选（路径按实际工作区路径输出）：

```json
{
  "op": "binary",
  "operator": "*",
  "left": {
    "op": "binary",
    "operator": "*",
    "left": {
      "op": "number",
      "bits": "0x400921fb54442d18"
    },
    "right": {
      "op": "param",
      "name": "r"
    }
  },
  "right": {
    "op": "param",
    "name": "r"
  }
}
```

```json
{
  "op": "print",
  "value": {
    "op": "native",
    "function": "tynel.math.pow",
    "args": [
      {
        "op": "call",
        "function": "trace",
        "args": [
          { "op": "number", "bits": "0x4059400000000000" },
          { "op": "number", "bits": "0x4000000000000000" }
        ]
      },
      ...
    ],
    "type": 1
  }
}
```

## 3. 原生执行、Bridge 夹具与 Node 22 等价对照

```zsh
# 运行单文件 math.ts 全部 8 个常量、22 个数学函数与边界用例。
go run ./cmd/tynel run tests/source/testdata/math.ts

# 验证独立手工 NIR 原生夹具 native-math.nir.json。
./bridge/go/build && ./bridge/go/check

# 验证单文件与 Node v22.14.0（ESM @tynel/math loader）的数值与拼写归一一致。
go test ./tests/source -run 'TestPrograms/math$|TestNodeReference/math$' -v
```

`tests/source/testdata/math.ts` 输出覆盖：

- 8 个常量与函数内使用（`PI`、`E`、`LN2`、`LN10`、`LOG2E`、`LOG10E`、`SQRT1_2`、`SQRT2`、`circleArea(2)` 得到 `12.566370614359172`）；
- 一元基础函数（`abs(-0) -> 0`、`ceil(-0.5) -> -0`、`trunc(-0.5) -> -0`）；
- ECMA-262 `round` 边界：`round(2.5) -> 3`、`round(-2.5) -> -2`、`round(-0.5) -> -0`、`round(0.49999999999999994) -> 0`、`round(4503599627370497) - 4503599627370496 -> 1`、`round(-4503599627370497) + 4503599627370496 -> -1`；
- 二元边界：`min(0, -0) -> -0`、`max(0, -0) -> 0`、`pow(1, NaN) -> NaN`、`pow(1, +Inf) -> NaN`、`pow(-1, -Inf) -> NaN`、`pow(NaN, 0) -> 1`、`pow(-0, 3) -> -0`、`atan2(0, -0) -> 3.141592653589793`、`hypot(3, 4) -> 5`、`hypot(+Inf, NaN) -> +Inf`；
- 从左到右实参求值顺序（先打印 `101`、`102` 再打印 `8`）、同名局部函数遮蔽 `abs`（输出 `10`）、泛型函数内调用 `abs` 与读取 `PI`（输出 `77`）以及无捕获箭头函数包装调用（输出 `5`）。

`./bridge/go/check` 第 18 项 `PASS native 数学绑定输出与特殊值语义` 通过；`TestNodeReference/math` 在 Node v22.14.0 下通过 `--import` 钩子将 `@tynel/math` 映射到原生 `Math` 并归一 `Infinity` 拼写后与 Tynel 原生产物输出逐行一致。

## 4. 负向与多文件 CLI 用例

```zsh
# 检查全部 stdlib-* 负向用例的诊断退出状态与稳定错误码。
go test ./tests/source -run 'TestErrors/stdlib-' -v

# 验证多文件别名导出、dump natives / graph / modules / init / nir 与 build.json 记录。
go test ./cmd/tynel -run 'TestDumpNativesCommand|TestStdlibMathMultiFileCLI|TestStdlibNegativeMultiFileCLI' -v
```

负向用例结果：

| 用例 | 退出状态 | 阶段 | 诊断代码与行为 |
| --- | --- | --- | --- |
| `errors/stdlib-unknown-module.ts` | 1 | `frontend` / `graph` | 单文件前端报 `TS2307`；CLI 依赖图路径报 `stdlib.unknown-module`（不落回 `project.bare-module`） |
| `errors/stdlib-unknown-export.ts` | 1 | `frontend` | `TS2305`：`Module '"@tynel/math"' has no exported member 'notDefined'.` |
| `errors/stdlib-bad-arg.ts` | 1 | `frontend` | `TS2345`：实参类型不匹配拒绝 |
| `errors/stdlib-type-only.ts` | 1 | `frontend` | `TS1361`：`import type` 引入的值在运行时使用被拒绝 |
| `errors/stdlib-function-value.ts` | 3 | `capability` | `cap.unsupported-syntax`：原生函数不能直接作为一等函数值传递 |
| `errors/stdlib-namespace.ts` | 3 | `capability` | `cap.unsupported-syntax`：命名空间导入仍拒绝 |
| `errors/stdlib-global-math.ts` | 3 | `capability` | `cap.unknown-callee`：全局 `Math.abs` 继续拒绝 |
| 普通裸模块导入（CLI 测试） | 1 | `project` | `project.bare-module`：非 `@tynel/*` 裸模块契约不变 |

## 5. 全量验收命令与结果

```zsh
# 检查代码格式与空白字符。
gofmt -l compiler internal cmd bridge/go/support bridge/go/gc bridge/tsgo/_adapter bridge/tsgo/consumer tests
git diff --check

# 重建并验证修改版 Go 编译器桥接与前端适配消费者。
./bridge/go/build && ./bridge/go/check
./tools/toolchain/prep --frontend-only && ./bridge/tsgo/check

# 全量串行回归（含单元测试、架构边界检查、原生产物与 Node 对照）。
go test -p 1 -count=1 ./compiler/... ./cmd/... ./internal/... ./tests/...
```

实际结果：

- `gofmt -l` 与 `git diff --check` 无输出；
- `./bridge/go/check` 全部 18 项检查通过；
- `./tools/toolchain/prep --frontend-only && ./bridge/tsgo/check` 全部通过；
- 全量 Go 测试 23 个包全部通过（含 `compiler/natives`、`compiler/stdlib`、`compiler/graph`、`compiler/modules`、`compiler/merge`、`compiler/nir`、`compiler/capability`、`cmd/tynel`、`internal/archtest`、`tests/native`、`tests/source`）。

## 6. 本切片边界

- 仅覆盖 `@tynel/math` 的 8 个编译期常量与 22 个固定签名（17 个一元、5 个二元）纯数学原语；`min` / `max` / `hypot` 不含可变参数，未包含其余全局 `Math`、ES 扩展函数或平台差异敏感的高级超越函数保证。
- `@tynel/*` 仅支持命名导入与重命名导入；不支持默认导入、命名空间导入，且原生绑定函数仍不能直接作为一等函数值传递（可通过无捕获箭头函数包装）。
- `Runtime ABI v1`（`compiler/abi`）未发生破坏性变更；多平台分发仍限定 `darwin/arm64`。
