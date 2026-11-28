# Stage 6 综合验收报告：工具链与开发者体验

> 验证日期：2026-11-28（本地实际运行时间，不是 Git 提交时间）
> 宿主与主目标：`darwin/arm64`（Tier 1 实机运行验证）；交叉目标：`linux/arm64`、`linux/amd64`、`windows/amd64`（Tier 2 纯 Go `CGO_ENABLED=0` 交叉编译与二进制格式验证，未在目标机实机运行）
> 关联：[Stage 6 实施计划](../plans/stage-6.md)、[ADR 0005](../decisions/0005-developer-tooling-and-package-boundary.md)、[开发者工具链参考](../reference/tooling.md)、[分层跨平台目标支持参考](../reference/targets.md)、[ROADMAP.md](../../ROADMAP.md)

## 1. 阶段交付总览

Stage 6 将 Tynel 从「可自主构筑、支持多模块与 8 个标准库模块的原生编译器」建设为单个 `tynel` CLI 入口统一驱动的可持续工程工具链，全部 8 个工作包（S6.0–S6.7）均已完成实现并经过全量验证：

| 工作包 | 本地提交 / 状态 | 核心交付 | 规格与验收 |
| --- | --- | --- | --- |
| S6.0：工具链与边界决策 | `a2c7ef9`（已确认） | `ADR 0005` 与 `docs/plans/stage-6.md`，确认 Tynel 原生包协议、常驻前端隔离边界、零 `src/runtime` 补丁调试/采样方案与两级目标策略 | [ADR 0005](../decisions/0005-developer-tooling-and-package-boundary.md) / [计划](../plans/stage-6.md) |
| S6.1：项目清单、包管理与锁文件 | `30a1438`（已提交验证） | `compiler/manifest`（`tynel.json` / `tynel.lock` schema v1、semver 约束、安全归档解包、`.work/pkg/` 内容寻址缓存）、`tynel init` / `tynel pkg lock\|verify\|list\|cache` 与 `build.Identity` v4 | [规格](../specs/s6-01-manifest-pkg-lock/spec.md) / [验收](./s6-01-manifest-pkg-lock.md) |
| S6.2：代码格式化器 | `3f1e64c`（已提交验证） | `bridge/tsgo/_adapter/format.go`、`consumer -format`、`compiler/format`（纯 Go LCS 统一差异与原子写回）与 `tynel fmt`（`--check` / `--diff` / `--stdin` / `--json`） | [规格](../specs/s6-02-formatter/spec.md) / [验收](./s6-02-formatter.md) |
| S6.3：原生测试运行器与 `@tynel/test` | `27ef109`（已提交验证） | `runtime/testrt`（专用退出码 `7`）、第 9 个内置标准库模块 `@tynel/test`（10 项绑定）、`internal/testrunner`（`*.test.ts` 发现、单文件一次编译缓存、逐用例独立子进程超时）与 `tynel test` | [规格](../specs/s6-03-test-runner/spec.md) / [验收](./s6-03-test-runner.md) |
| S6.4：API 与标准库文档生成器 | `ba42069`（已提交验证） | `compiler/docgen`（JSDoc、`frontend.Facts` 与 `stdlib` / `natives` 契约聚合、私有防泄漏、确定性 Markdown/JSON 渲染）与 `tynel doc` | [规格](../specs/s6-04-docgen/spec.md) / [验收](./s6-04-docgen.md) |
| S6.5：Language Server Protocol | `22be862`（已提交验证） | `bridge/tsgo/_adapter/lsp.go`、`consumer -serve` 常驻 NDJSON 会话、`internal/host.Session`、`internal/lsp`（LSP 3.17、UTF-8 ↔ UTF-16、三源诊断合并与重启恢复）与 `tynel lsp` | [规格](../specs/s6-05-lsp/spec.md) / [验收](./s6-05-lsp.md) |
| S6.6：受控调试与性能分析 | `fa51381`（已提交验证） | `--debug`（`-gcflags=all=-N -l`、Fork 具名形参 DWARF 行号保留）与 `--profile=cpu\|mem`（`-tags tynelprof` + `runtime/prof`，默认零开销）、纯 Go `internal/debuginfo` / `internal/profile`、`tynel debug` / `tynel profile` | [规格](../specs/s6-06-debug-profile/spec.md) / [验收](./s6-06-debug-profile.md) |
| S6.7：分层跨平台与 Stage 6 综合验收 | `e96a447`（已提交验证） | `runtime/fs` 跨平台错误分类拆分、11 个 `runtime/...` 四目标编译验证、Tier 1 / Tier 2 单一真相源、`tynel dump targets`、`build` / `build-ir` 交叉构建与 `run` 宿主门禁、工具链/目标参考手册与全套收口验收 | [规格](../specs/s6-07-cross-targets-and-acceptance/spec.md) / 本报告 |

## 2. Stage 6 末期基线身份（2026-11-28）

| 维度 | 实测值 |
| --- | --- |
| 工具链版本 | `tynel-toolchain/1`（`overlay` 模式：`compilerSHA256: 9984ef1abac7783ca993e2aef21e1e4f4bfc398685b394b9d755200dec3de53d`） |
| 上游 Go 基线 | `go1.27.3`（标签 `go1.27.3`，提交 `2aae1000ea1d4b28923b96db28acf4e3b99d6aff`，BSD-3-Clause） |
| 上游前端基线 | `typescript-go` `typescript/v7.0.2`（提交 `2bd066d87f5bafd315be9f40889d0a60b9e58e0b`，Apache-2.0，严格隔离在 `bridge/tsgo`） |
| Fork 补丁集摘要（`patchSetSha256`） | `4e329261464b5dae68f85d3db0a9c04842d7a644b3751b6f09a139a710904ad7`（`src/runtime`、`cmd/link`、`cmd/asm` 补丁数均为 `0`） |
| 分层 Runtime 摘要（`runtimeSha256`） | `aada81f727cdf42ccd376f5c367ad1f7147524577caf199e03a5b836958eda49` |
| 标准库与 Native ABI | `tynel-stdlib/1`（9 模块，`917469c8e4850e555e3ca461084d60f1ffd896b255325881f239f95bab02cffa`）；`tynel-native-abi/1`（111 项绑定，`11c7fe4c7d1d3154f0935ae4795b30dc9bb19abdb652a94fe97dd64dd2cbe47c`）；`tynel-runtime-abi/1` |
| 身份与发行清单版本 | `build.Identity` schema `4`；`release.json` schema `3`；`tynel.json` / `tynel.lock` schema `1` |
| 外部 Go 依赖（`go.mod`） | `0` 项第三方依赖（全仓纯 Go 标准库实现） |
| 宿主 Go（全程未修改） | `/usr/local/go/bin/go`：`go version go1.27.0 darwin/arm64` |

## 3. 分层跨平台交叉构建实证

```zsh
# 导出单一真相源目标平台矩阵并核对受支持平台等级与实机可运行标记。
./bin/tynel dump targets

# 使用同一套跨模块标准库样例为 4 个目标平台构建原生二进制。
./bin/tynel build --root examples/stdlib main.ts --target=darwin/arm64 -o .work/smoke/s6-07/stdlib-darwin-arm64
./bin/tynel build --root examples/stdlib main.ts --target=linux/arm64 -o .work/smoke/s6-07/stdlib-linux-arm64
./bin/tynel build --root examples/stdlib main.ts --target=linux/amd64 -o .work/smoke/s6-07/stdlib-linux-amd64
./bin/tynel build --root examples/stdlib main.ts --target=windows/amd64 -o .work/smoke/s6-07/stdlib-windows-amd64.exe
```

### 3.1 `examples/stdlib/main.ts` 四目标实测产物表

| 目标平台 | 分级 | 状态 | 格式 / 架构 | 文件大小（字节） | `identity.hash`（前 12 位） | `artifactSha256`（前 12 位） | DWARF 与零 cgo / 零 `pprof` | 实机运行实证 |
| --- | --- | --- | --- | --- | --- | --- | --- | --- |
| `darwin/arm64` | Tier 1 | `compile-and-run-verified` | `macho` / `arm64` | `2,658,354` | `7c1e274d0da3` | `f6330d8c091c` | `CGO_ENABLED=0`，无 `pprof`，仅 `libSystem` / `libresolv` | 本机执行输出完整 6 行且退出 `0` |
| `linux/arm64` | Tier 2 | `cross-compile-verified` | `elf` / `arm64`（`EM_AARCH64`） | `2,663,571` | `5ac276a68bee` | `47573b15725e` | `CGO_ENABLED=0`，`DT_NEEDED=0`，含 DWARF，无 `pprof` | 未在 Linux ARM64 真机执行 |
| `linux/amd64` | Tier 2 | `cross-compile-verified` | `elf` / `amd64`（`EM_X86_64`） | `2,740,888` | `c675636c39d0` | `2955addd3f64` | `CGO_ENABLED=0`，`DT_NEEDED=0`，含 DWARF，无 `pprof` | 未在 Linux x86_64 真机执行 |
| `windows/amd64` | Tier 2 | `cross-compile-verified` | `pe`（PE32+ `0x20b`） / `amd64` | `2,954,752` | `fd42e2d2c284` | `80c6171da9a6` | `CGO_ENABLED=0`，含 DWARF，无 `pprof` | 未在 Windows x86_64 真机执行 |

### 3.2 `runtime/...` 编译与负向能力门禁

- **11 个 `runtime/...` 包四目标交叉编译**（`TestRuntimeAllPackagesCrossCompile`）：在锁定 `go1.27.3` 隔离 SDK 与 `CGO_ENABLED=0` 下，`runtime/{collections,fs,io,math,path,process,prof,testrt,text,time,tynelrt}` 针对 `darwin/arm64`、`linux/arm64`、`linux/amd64` 与 `windows/amd64` 全部零错误编过；`runtime/fs` 的 Win32 `errno` 映射表（`classifyWindowsErrno`）与 POSIX `ENOTEMPTY`/`ENOTDIR` 单测全部通过；
- **多目标二进制深检与 `build-ir` 交叉回放**（`TestCrossTargetBuildMatrixAndBinaryVerification`）：覆盖 `@tynel/{math,text,collections,path,fs,time,io}` 7 模块样例与 `tynel build-ir --target=linux/amd64`，经 Go `debug/macho`、`debug/elf`、`debug/pe` 与 `internal/debuginfo` 核对头部字段、DWARF `.ts` 源码、零 `pprof` 符号、零外部动态库及四目标独立身份；
- **负向目标诊断实测**：`./bin/tynel run examples/add.ts --target=linux/amd64` 以 `target.not-host-runnable` 退出 `3`（单测同步覆盖 `linux/arm64`、`linux/amd64`、`windows/amd64` 且后端调用次数为 `0`）；`./bin/tynel build examples/add.ts -o .work/smoke/s6-07/bad --target=freebsd/amd64` 以 `target.unsupported` 退出 `3`。

## 4. 全量回归与新用户端到端闭环

在提交 `e96a447` 前完成的完整测试矩阵结果如下：

| 验证入口 | 实测结果 |
| --- | --- |
| `./tools/toolchain/build-fork --test-fork` | `cmd/compile/internal/tynel` 9/9 单测通过 |
| `./bridge/go/check` | 26/26 独立 NIR 后端回归夹具通过 |
| `./bridge/tsgo/check` | 前端源码一致性、`tyneladapter` 单测与全套 AST/诊断/能力/模块/构建回归全部通过 |
| `./tools/test` | 44/44 Go 测试包全部通过（含 `internal/archtest`、`tests/native`、`tests/source` 与新增 `TestStage6NewUserEndToEndWorkflow`） |
| `./tools/build` | 成功构建提交 `e96a447` 的 `./bin/tynel`，且 `./bin/tynel version` 与 `dump targets` 一致 |

`TestStage6NewUserEndToEndWorkflow` 在全新临时目录内完整验证了新用户 10 步工程闭环：`tynel init` → 创建本地依赖包 `@demo/calc` 并执行 `pkg lock` / `pkg verify` / `pkg list --json` → 未规范代码触发 `fmt --check` 退出 `1` 并通过 `fmt` 修复后再检通过 → `check` → `test --json`（1/1 用例通过） → `doc`（项目导出与 `@module` 文档生成） → `lsp`（真实双向管道完成 `initialize`/`didOpen`/`hover`/`definition` 跨包跳转/`formatting`/`shutdown`/`exit`） → `build --debug` + `debug inspect --require-debug` + `debug lines` → `run --profile=cpu --profile-out` + `profile --json`（采集非空热点并归因） → 交叉构建 `linux/amd64`、`windows/amd64` 及拒绝 `run --target=linux/amd64`。

## 5. 干净构建（`clean-build`）与独立运行（`independent-run`）实证

```zsh
# 1. 从提交 e96a447 建立干净 detached worktree，在隔离缓存中下载并从零重建全套工具与发行目录。
./tools/clean-build --out out/clean/s6-07

# 2. 在限制性 macOS Seatbelt 沙箱中只携带 4 个产物，验证脱离源码、Node 与编译器独立运行。
./tools/independent-run --artifacts out/clean/s6-07/outputs --out out/independent/s6-07
```

实测数据（引自 `out/clean/s6-07/report.json` 与 `out/independent/s6-07/report.json`）：

- **Clean Build（`out/clean/s6-07`）**：从 `e96a44771ae05632e6608a28094d0dabff6a0115` 新建 worktree，重下并逐字节校验 `go1.27.3.darwin-arm64.tar.gz`、`go1.27.3.src.tar.gz` 与 `typescript-go-2bd066d8.tar.gz`，通过 `sync-check`、9/9 Fork 单测、`add`/`choices`/`collatz`/`quote`/`stdlib` 5 个示例；打包得到 `15,703` 个文件的密封发行目录 `tynel-e96a447-darwin-arm64`（`release.json` schema `3`），复制到含空格和中文的 `out/clean/s6-07/搬移 后的编译器` 后清单校验与 `space-add`/`space-stdlib` 构建运行全部通过（`space-add` 产物 `sha256: 1abab05ba69c01a4b9a158ec7692025a427311cdfcade82a3b9fddc2a78b7a09`）；
- **Seatbelt 独立运行（`out/independent/s6-07`）**：`status: "passed"`；在 `PATH=/nonexistent` 且禁止读取宿主源码与 Node 的沙箱下，`preflight`（退出 `0`）、`source-read`（`Operation not permitted` 退出 `1`）与 `node-read`（`Operation not permitted` 退出 `1`）3/3 探针生效；`add`（42）、`choices`（7 行）、`collatz`（5 行）与 `quote`（90 / 10 / 100）4/4 程序全部退出 `0`，动态链接库仅 `/usr/lib/libSystem.B.dylib` 与 `/usr/lib/libresolv.9.dylib`。

## 6. Stage 6 达成判定与明确限制

对照 [ROADMAP.md](../../ROADMAP.md) 阶段 6 完成标准「新用户可以通过可复现的安装和包管理流程建立项目，完成检查、测试、构建、调试和发布；文档明确标记每个目标平台的真实验证状态」，Stage 6 全部交付目标均已取得代码与实测证据：

1. 新用户工程闭环（`init`、`pkg`、`fmt`、`check`、`test`、`doc`、`lsp`、`debug`、`profile`、`build`/`package`）全部落地在单个 `tynel` CLI 下，不依赖未声明的外部运行时，前后端与 Go Fork 边界由 `internal/archtest` 持续守卫；
2. 目标矩阵与文档诚实区分 `darwin/arm64`（Tier 1 实机运行已验证）与 `linux/arm64` / `linux/amd64` / `windows/amd64`（Tier 2 交叉编译与二进制格式已验证）；
3. 既有 `mvp/01-native-ir` 至 `mvp/06-compiler-mvp`、Stage 4 收口（`4cbc205`）与 Stage 5 收口（`1274c89`）历史提交和标签保持完整不可变。

当前明确边界与未覆盖项：

- Tier 2 目标尚未在真实 Linux 或 Windows 主机上执行实机测试；未获得对应硬件实证前，任何工具和文档不得将其标为 `compile-and-run-verified`；
- 不支持 npm、`package.json`、`node_modules`、在线公网包注册表、VS Code 打包插件或闭包/类/异常/异步等后续阶段特性；
- Stage 7（编译器核心自举）将在下一阶段单独规划推进。
