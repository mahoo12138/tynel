# Stage 4 综合验收报告：Tynel 标准库与 Native ABI v1

> 验证日期：2026-11-19（本地实际运行时间，不是 Git 提交时间）
> 目标：darwin/arm64
> 关联：[Stage 4 计划](../plans/stage-4.md)、[ROADMAP.md](../../ROADMAP.md)、[兼容性矩阵](../language/compatibility.md)、[操作支持表](../reference/support.md)、[Runtime ABI v1](../reference/runtime-abi.md)

## 1. 阶段交付总览

Stage 4 从零建立了编译器内置 `@tynel/*` 虚拟标准库命名空间、独立 Native ABI v1 契约、`tynel-stdlib/1` 清单版本以及 `release.json` v2 标准库摘要校验，全部 `6` 个工作包（S4.1–S4.6）均已完成实现与验证：

| 工作包 | 提交 / 状态 | 核心交付 | 规格与验收 |
| --- | --- | --- | --- |
| S4.1：`@tynel/math` 与 Native ABI 基础 | `51dc1eb`（已提交验证） | `compiler/natives`（`tynel-native-abi/1`）、`compiler/stdlib`、`tsgo` `@tynel/*` 虚拟模块解析、`OpNative`、`8` 常量 + `22` 数学原语、`dump natives` 与构建身份 `nativeABI` / `stdlibSha256` | [规格](../specs/s4-01-math-module/spec.md) / [验收](./s4-01-math-module.md) |
| S4.2：`@tynel/text` 基础切片 | `a82c1b7`（已提交验证） | `21` 个 UTF-16 纯文本函数，保留孤立代理项、`NaN` 与 ECMA-262 空白边界（非法 `repeat` 退出 `6`） | [规格](../specs/s4-02-text-module/spec.md) / [验收](./s4-02-text-module.md) |
| S4.3：`@tynel/process` 与 `@tynel/io` | `6e89e4f`（已提交验证） | `EffectIO` / `EffectProcess`、`argCount` / `argAt` / `exit`、`writeStdout*` / `writeStderr*` 与 `tynel run -- <args...>` 透传 | [规格](../specs/s4-03-process-io-modules/spec.md) / [验收](./s4-03-process-io-modules.md) |
| S4.4：`@tynel/collections` 基础切片 | `57b0065`（已提交验证） | `EffectAlloc` / `EffectRead` / `EffectMutate`、`TypePattern`、NIR `TypeKindList` / `OpNative.TypeArgs`、`List<T>` 品牌类型与 `17` 个多态集合/数组原语（`GOGC=1` 与 `clear` 清理） | [规格](../specs/s4-04-collections-module/spec.md) / [验收](./s4-04-collections-module.md) |
| S4.5：`@tynel/path` 与 `@tynel/fs` | `afcfe91`（已提交验证） | `PatternObject` 有序对象模式、字符串编译期常量 `SEP` / `DELIMITER`、POSIX 纯词法 `@tynel/path`（`12` 函数）与无异常 `@tynel/fs`（`13` 函数、`FsStatus` / `FsStat` / `FsResult<T>`） | [规格](../specs/s4-05-path-fs-modules/spec.md) / [验收](./s4-05-path-fs-modules.md) |
| S4.6：`@tynel/time` 与标准库发行验收 | `b54bf53`（Phase 1）+ 干净构建 `out/clean/s4-06`（Phase 2 已验证） | `EffectClock`、`@tynel/time`（`5` 常量、`2` 接口、`9` 函数）、`tynel-stdlib/1` 与 `dump stdlib`、`release.json` v2 校验、`examples/stdlib/` 与干净 worktree 发行验收 | [规格](../specs/s4-06-time-stdlib-release/spec.md) / [验收](./s4-06-time-stdlib-release.md) |

## 2. `tynel-stdlib/1` 与 `tynel-native-abi/1` 契约汇总

```zsh
# 查看 Runtime ABI v1、Native ABI v1 与标准库 v1 机器可读快照。
go run ./cmd/tynel dump abi
go run ./cmd/tynel dump natives
go run ./cmd/tynel dump stdlib
```

- **版本与总摘要**：
  - 标准库标识：`tynel-stdlib/1`（共 `8` 个内置模块，`digest`: `86422ab9b387e0865439d1cc68af74f0b5311e7c4ff8d730d43b0a214678dc47`）；
  - Native ABI 标识：`tynel-native-abi/1`（共 `101` 项绑定，`nativeDigest`: `186024deebfed7dffe679f03c59fe69f23f69dcbcee8919e31a116b59f831ff9`）；
  - Runtime ABI 标识：`tynel-runtime-abi/1`（唯一已验证目标 `darwin/arm64`）。
- **模块导出清单（按 `@tynel/*` 说明符升序）**：

| 模块 | 导出总数 | 常量 | 纯类型接口（`TypeOnly`） | 原生函数 | 模块 SHA256 |
| --- | ---: | ---: | ---: | ---: | --- |
| `@tynel/collections` | 18 | 0 | 1 | 17 | `ca33e03c0c3bb6fba0dec5fdb0c4a872590543a9872da370ea13dba59dc25dcb` |
| `@tynel/fs` | 16 | 0 | 3 | 13 | `efbe840b10c83d32a35229151d3fd945ac7a959bf6ed026e5e0ae75542fe813b` |
| `@tynel/io` | 4 | 0 | 0 | 4 | `faa1980a0a07d6d38232bd72e1c374b4a64cd721d6a43a033fe792931ac94f61` |
| `@tynel/math` | 30 | 8 | 0 | 22 | `bc464a30b15c5da53e8d8675c10f58fbbf0cfcfe4e4f487466811de1f2380f0a` |
| `@tynel/path` | 15 | 2 | 1 | 12 | `544e2d46d5f2a09da85965cd30d8bfec907c4b8d2a6c66bc90708e52dc8f169a` |
| `@tynel/process` | 3 | 0 | 0 | 3 | `3cac6021bb10a27ef027e55dd0f8b1a3420e8bcae761ffd3af932148b8bd065e` |
| `@tynel/text` | 21 | 0 | 0 | 21 | `c799a6aa3ecda93d5ce51de0176374696ac6852651794355e61fbd204c9b3908` |
| `@tynel/time` | 16 | 5 | 2 | 9 | `8b99ac14ffeb2170d6e909f43b2875f9e0fc2c3217154f899e71769f8701dd6a` |

- **Native ABI v1 副作用分布（`101` 项绑定）**：
  - `pure`: `65` 项（`math 22` + `text 21` + `collections 6` + `path 12` + `time 4`）
  - `io`: `16` 项（`io 4` + `fs 12`）
  - `process`: `4` 项（`process 3` + `fs.cwd 1`）
  - `alloc`: `4` 项（`collections 4`）
  - `read`: `3` 项（`collections 3`）
  - `mutate`: `4` 项（`collections 4`）
  - `clock`: `5` 项（`time 5`）

## 3. 发行完整性与干净 worktree 实证

- **`release.json` v2 校验机制**：[release.go](../../internal/release/release.go) 要求发行包使用 `schemaVersion: 2` 并强制记录 `stdlib`（`version`、`digest`、`runtimeABI`、`nativeABI`、`nativeDigest`、`modules[]`）；运行 `build` / `check` 时 `VerifyIfSealed` 会同时校验文件摘要与内置标准库/ABI 摘要。将发行目录中 `stdlib.digest` 篡改为全零后，包内 `bin/tynel build` 立即以退出状态 `4`（`release.stdlib-mismatch`）拒绝且不写产物，`./tools/package --verify` 同样拒绝。
- **综合示例 `examples/stdlib/`**：跨文件 `format.ts` + `main.ts` 同时调用全部 `8` 个 `@tynel/*` 模块，`./tools/package` 在 `smoke` 阶段自动编译运行该示例并核对 `dump stdlib` 与构建记录中的 `stdlibSha256`。
- **干净 worktree 发行构建（`./tools/clean-build --out out/clean/s4-06 --tests`）**：
  - 在 `b54bf53` 的干净 detached worktree（`out/clean/s4-06/source`）中重新下载校验 Go SDK `go1.27.3`、Go 源码与 `typescript-go` `typescript/v7.0.2`，编译 `.work/bridge/compile` 与 `bin/tynel`；
  - `./tools/test`（`-p 1` 串行执行）通过全部 `24` 个含测试 Go 包；
  - 构建并运行 `examples/add.ts`、`examples/choices.ts`、`examples/collatz.ts`、`examples/quote` 与 `examples/stdlib` 全部 `5` 个示例；
  - 组装发行包 `tynel-b54bf53-darwin-arm64`（`15,676` 个文件，`release.json` `manifestSha256` `d1e85a0f7859...`），完整搬移到含空格与中文的路径 `out/clean/s4-06/搬移 后的编译器` 后，`--verify` 与包内构建运行 `examples/add.ts`、`examples/stdlib/main.ts` 均通过，详细记录见 [S4.6 验收](./s4-06-time-stdlib-release.md)。

## 4. 明确边界与未覆盖项

- 当前唯一已验证目标为 `darwin/arm64`；`windows/amd64` 与 Linux 目标仍未支持或排期；
- 不提供 npm 包查找、`package.json`、`node_modules` 搜索或任意 Go 标准库/第三方包直接导入；
- 未开放全局 `Math` / `process` / `fs` / `Date`，原生绑定函数暂不可直接作为一等函数值或方法语法使用，通用 C FFI、异常（`throw` / `try-catch`）与异步事件循环仍为 `deferred`；
- 已完成模块内暂不含 `Map` / `Set`、`@tynel/fs` 流句柄与二进制 `bytes`、`@tynel/time` 本地/IANA 时区与异步定时器；
- `release.json` 提供强一致性哈希清单以探测单方面篡改或残缺打包，不包含密码学数字签名。
