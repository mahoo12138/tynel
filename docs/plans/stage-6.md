# Stage 6 实施计划：工具链与开发者体验

> 状态：已完成（2026-11-28）—— S6.0（`a2c7ef9`）、S6.1（`30a1438`）、S6.2（`3f1e64c`）、S6.3（`27ef109`）、S6.4（`ba42069`）、S6.5（`22be862`）、S6.6（`fa51381`）与 S6.7（`e96a447`）全部实现并验证，详见 [Stage 6 综合验收报告](../validation/stage-6-tooling.md)、[开发者工具链参考](../reference/tooling.md) 与 [分层跨平台目标支持参考](../reference/targets.md)
> 前置：Stage 5 已收口（`1274c89`，S5.0–S5.6 全部实现并验证，详见 [Stage 5 综合验收报告](../validation/stage-5-toolchain-fork.md) 与 [Go Fork 维护手册](../reference/toolchain-fork.md)）
> 路线图：[ROADMAP.md](../../ROADMAP.md) 阶段 6
> 关联：[语言宪章](../../LANGUAGE.md)、[ADR 0001：首版目标平台](../decisions/0001-target-darwin-arm64.md)、[ADR 0004：Go 基础设施 Fork 边界](../decisions/0004-go-toolchain-fork-boundary.md)、[ADR 0005：开发者工具链、包管理与分层跨平台边界](../decisions/0005-developer-tooling-and-package-boundary.md)、[CLI 参考](../reference/cli.md)、[构建身份](../reference/build-identity.md)

## 1. 阶段目标

Stage 6 将 Tynel 从「具备自主工具链与标准库的原生编译器」建设为「可持续开发、测试、调试、分析与多平台交付的完整开发者工具链」，同时守住五条底线：

- **单一工具链入口，零未声明外部运行时**：所有新工具（计划中的 `init`、`pkg`、`fmt`、`test`、`doc`、`lsp`、`debug`、`profile`）统一收敛在 `tynel` 命令行下，复用现有诊断协议、退出码约定与锁定的前端/后端工具链，不依赖宿主 Node.js、`tsserver`、Prettier 或未声明宿主 Go 安装；
- **Tynel 原生包与可复现供应链**：建立 `tynel.json` 与 `tynel.lock`（计划中），支持本地路径与归档依赖的显式解析、版本约束、内容寻址缓存与 SHA-256 校验，纳入 `build.Identity`；明确保留不兼容 `package.json` / `node_modules` / npm 的语言边界；
- **守住前端隔离与零 `src/runtime` 补丁红线**：通过扩展 `bridge/tsgo/consumer` 常驻会话支撑 LSP，继续由 `internal/archtest` 守卫 `typescript-go` 不出 `bridge/tsgo`、Go 编译器内部包不出 `toolchain/go/overlay/cmd/compile/internal/tynel`；调试与性能分析基于 S5.3 源码位置与可选构建标签实现，默认构建零开销、零上游 `src/runtime` 补丁；
- **全部工具以单一真相源驱动**：格式化以语法校验与 NIR 等价为底线，测试运行器以真实原生编译执行为底线，文档生成器直接从 `frontend.Facts` 与 `compiler/stdlib` / `compiler/natives` 产出，LSP 实时诊断与 `tynel check` 共享同一前端与能力检查结论；
- **诚实的分层跨平台支持**：保持 `darwin/arm64` 为 Tier 1（编译与实机运行双验证），将 `linux/arm64`、`linux/amd64` 与 `windows/amd64` 升级为 Tier 2（纯 Go `CGO_ENABLED=0` 交叉编译与目标可执行格式校验），在 CLI、锁文件与文档中显式区分两级验证状态，绝不伪造未执行平台的运行结论。

## 2. 当前基础与缺口审计

### 已经具备（Stages 0–5，截至 `1274c89`）

- **稳定前端、语义与 IR 底座**：`bridge/tsgo/_adapter` 已通过 `options.Paths` 支持 `@tynel/*` 虚拟模块映射；`compiler/frontend.Facts` 完整承载声明、参数、引用、调用、表达式类型、导入/导出与精确字节跨度；`compiler/capability` 与 `compiler/modules` 提供清晰的分层诊断；NIR schema 3 与 35 个 Go 测试包全绿；
- **可替换的模块解析接口**：`compiler/project.Resolver` 已抽象为 `ResolveEntry` / `ResolveImport` 接口，`compiler/graph.Load` 不耦合具体 `*project.Root`，并自动核对 `tsgo` 解析路径与项目解析路径的一致性（`graph.resolution-mismatch`）；
- **标准库与 Native ABI 单一真相源**：`compiler/stdlib` 已内置 8 个 `@tynel/*` 模块的 `.d.ts` 声明与导出目录（`tynel-stdlib/1`），`compiler/natives` 已登记 101 项绑定及其 `effect`、`targets` 与 `doc` 描述；
- **自主工具链与真实源码位置**：Stage 5 已落地 `tynel-toolchain/1`、`compiler/backend` 中立接口、`internal/backend/gofork`（`CGO_ENABLED=0` 隔离环境与编译型 `cmd/tynel-toolexec`）、NIR `Pos` → Go `src.PosBase` / `src.XPos` 及 `fn.Endlineno` 真实 `.ts` 行号映射，以及可直接 `go test` 的 9 个分层 `runtime/...` 包。

### 当前真实缺口（来自代码库实测）

1. **项目与包管理缺位**：`compiler/project/project.go` 对非 `./` / `../` 且非 `@tynel/*` 的导入一律返回 `project.bare-module`；无 `tynel.json` / `tynel.lock` 契约，无 `tynel init` 或 `tynel pkg` 命令，`build.Identity` v3 尚无锁文件与外部包来源身份字段。
2. **源码格式化与原生测试工具缺位**：尚无 TypeScript 子集格式化器；用户编写的 Tynel 程序没有测试发现、断言模块或隔离运行报告工具。
3. **API 文档生成工具缺位**：`compiler/stdlib/declarations/*.d.ts` 与用户代码里的 JSDoc 注释尚无统一提取与 Markdown / JSON 生成命令。
4. **缺少常驻前端会话与 LSP 服务**：`bridge/tsgo/consumer` 目前只接受一次性命令行文件参数，不支持内存未保存缓冲区（`didOpen`/`didChange`）与低延迟语义查询（Hover、跳转定义、引用查找、补全、重命名）。
5. **调试与性能分析前端闭环缺位**：`internal/backend/gofork/gofork.go` 尚未暴露 `--debug`（禁止内联/优化并保留完整 DWARF）或 `--profile`（按需链接 `runtime/prof` 采样钩子）的受控构建模式；尚无读取产物 DWARF 行号表 / 映射调用栈的 `tynel debug` 与解析 `.pprof` 热点并反解回 `.ts` 函数的 `tynel profile`。
6. **跨平台构建硬限制与运行时 POSIX 耦合**：`cmd/tynel/source.go` 的 `checkTarget` 目前仅允许 `darwin/arm64` 并将其他目标按 `target.unsupported` 拒绝；`runtime/fs/fs.go` 第 32–50 行直接 `switch` POSIX `syscall.Errno`（含 `syscall.ENOTEMPTY`），在交叉编译 `windows/amd64` 前需拆分为按平台适配的错误映射文件；`compiler/natives` 与 `tools/toolchain/go.lock.json` 尚未区分 Tier 1 与 Tier 2 验证级别。

## 3. 目标开发者工具链架构（计划中）

```text
用户项目（tynel.json + tynel.lock + src/*.ts + tests/*.test.ts）
        │
        ├── tynel init / tynel pkg (lock | verify | list | cache)
        │         └── compiler/manifest + compiler/pkg (实现 project.Resolver，内容寻址缓存 .work/pkg/)
        │
        ├── tynel fmt (--check | --diff | --stdin)
        │         └── compiler/format (语法校验 + 注释/UTF-8 保真确定性打印)
        │
        ├── tynel doc (--stdlib | --format=markdown|json)
        │         └── compiler/docgen (消费 frontend.Facts + JSDoc + compiler/stdlib + compiler/natives)
        │
        ├── tynel test (--filter | --json | --fail-fast | --timeout)
        │         └── internal/testrunner (发现 *.test.ts + @tynel/test + 缓存原生构建 + 进程隔离执行)
        │
        ├── tynel lsp (stdio JSON-RPC 2.0 / LSP 3.17)
        │         └── internal/lsp ◀── internal/host 常驻会话 ◀── bridge/tsgo/consumer -serve
        │              （复用 capability / modules / compiler/format / stdlib 契约，tsgo 零外泄）
        │
        ├── tynel check / build [--debug] [--profile=cpu|mem] [--target=<os/arch>] / run
        │         └── internal/build (build.Identity v4) ──▶ compiler/backend ──▶ internal/backend/gofork
        │              ├── 默认构建：CGO_ENABLED=0，零 runtime/pprof 开销，零 src/runtime 补丁
        │              ├── --debug：受控 -N -l 保留完整 DWARF 与 .ts 行号映射
        │              └── --profile：-tags tynelprof 链接 runtime/prof，输出标准 .pprof
        │
        └── tynel debug (inspect | lines | stack | dap) / tynel profile (<file.pprof>) / tynel dump targets
                  └── 消费产物 Mach-O/ELF/PE + DWARF / pprof 归档，映射回 Tynel 函数与 .ts 行号
```

各版本与协议维度按 [LANGUAGE.md](../../LANGUAGE.md) 第 6 节继续解耦维护：

| 维度 | 当前基线（Stage 5 末） | Stage 6 变更（计划中） |
| --- | --- | --- |
| Language / NIR Schema | NIR schema `3` | 不变（`3`） |
| Runtime ABI | `tynel-runtime-abi/1` | 不变（`1`），默认构建零 `src/runtime` 补丁与零额外开销 |
| Native ABI | `tynel-native-abi/1`（101 项） | 保持现有 101 项签名向后兼容；扩展两级目标支持标记；若 `@tynel/test` 需最小断言原语则增补登记并更新黄金快照 |
| Standard Library | `tynel-stdlib/1`（8 模块） | 保持 `tynel-stdlib/1` 主版本不变，现有 8 模块签名不变，增补 `@tynel/test` 断言模块并同步更新黄金快照 |
| Toolchain Version | `tynel-toolchain/1` | 保持 `1`，扩展受控 `--debug` / `--profile` 与四目标交叉编译路由 |
| Project Manifest / Lockfile | 无 | 新增 `tynel.json` schema `1` 与 `tynel.lock` schema `1` |
| Build Identity | `build.Identity` schema `3` | 升级至 schema `4`（纳入可选 `lockSha256`、`debug`、`profile` 与显式 `target`） |

## 4. 工作包分解

工作包按依赖顺序推进；每个工作包须在开工前补齐 `docs/specs/s6-NN-*/spec.md` 与 `tasks.md`，完成后留存真实运行证据于 `docs/validation/`。

| ID | 工作包 | 依赖 | 核心交付物（计划中） | 主要验收（正向与负向） |
| --- | --- | --- | --- | --- |
| S6.0 | 工具链与开发者体验边界决策 | Stage 5（`1274c89`） | 本实施计划、[ADR 0005](../decisions/0005-developer-tooling-and-package-boundary.md) | 评审并确认单一 CLI + 前端常驻会话隔离边界、Tynel 原生 `tynel.json`/`tynel.lock` 范围、零 `src/runtime` 补丁调试/分析方案与两级跨平台目标策略 |
| S6.1 | 项目清单、包管理与供应链锁文件（`tynel init`、`tynel pkg`） | S6.0 | `compiler/manifest`（`tynel.json` schema v1 与 `tynel.lock` schema v1、语义化版本约束校验）、包感知 `project.Resolver`（支持 `path` 与 `archive` 本地/归档包、显式 `exports`、`.work/pkg/` 内容寻址缓存与 `tyneladapter` `Paths` 注入）、`tynel init` 与 `tynel pkg lock\|verify\|list\|cache`、`build.Identity` v4（纳入 `lockSha256` 与包文件逻辑身份） | 正向：`tynel init` 项目可直接 `check`/`build`/`run`；多包本地依赖与归档依赖锁定后在离线及目录搬移下复现一致构建身份，无 `tynel.json` 既有单文件流程零回归；负向：未声明裸模块、锁文件篡改、版本约束冲突、包依赖环、路径逃逸、尝试解析 `node_modules` 或 `package.json` 均以明确错误码拒绝 |
| S6.2 | 代码格式化器（`tynel fmt`） | S6.0 | `compiler/format` 确定性格式化引擎（结合前端语法校验与词法/注释保真规范化打印）；`tynel fmt` 支持文件/目录递归、`--check`、`--diff`、`--stdin` 与原子临时文件替换 | 正向：覆盖全部已支持 TypeScript 语法、中文注释、字符串、模板字符串、泛型、对象/数组与导入导出；满足严格幂等 `fmt(fmt(x)) == fmt(x)`，格式化前后 `tynel check` 与 NIR 语义一致；负向：语法错误源码退出 `1` 且绝不改写原文件，非法 UTF-8 或超限文件拒绝且不留半成品 |
| S6.3 | 原生测试运行器（`tynel test` 与 `@tynel/test`） | S6.1 | 内置断言模块 `@tynel/test`（`assert`、`assertEqual`、`assertNotEqual`、`assertApprox`、`fail` 等）；`internal/testrunner` 测试发现器（`*.test.ts` 中导出无参 `test*` 函数）、按 `build.Identity` 缓存的原生测试构建、子进程隔离运行、超时控制与结果聚合；`tynel test [--filter] [--json] [--fail-fast] [--timeout]` | 正向：发现并运行多文件原生测试，支持 `--filter` 精确筛选与 `--json` 机器可读报告；单个用例断言失败或触发退出 `6` 数据错误不影响其余用例继续执行并汇总非零退出码；负向：测试文件编译/能力错误准确归类为编译失败，超时用例可靠终止且不留僵尸进程，空匹配过滤器给出清晰提示 |
| S6.4 | API 与标准库文档生成器（`tynel doc`） | S6.1 | `compiler/docgen`（源码 JSDoc / `/** ... */` 注释解析 + `frontend.Facts` 签名合成 + `compiler/stdlib` / `compiler/natives` 契约提取）；`tynel doc [<file\|dir>\|--stdlib\|@tynel/<mod>] [--format=markdown\|json] [-o <path>]` | 正向：对用户多模块项目与全部 `@tynel/*` 模块重复生成 Markdown 与 JSON 文档，输出按符号确定性排序且逐字节可复现；私有未导出声明不泄漏；负向：语法/类型错误源码拒绝生成文档（退出 `1`），未知标准库模块或无效格式参数返回清晰用法/源码诊断，不产出残缺文件 |
| S6.5 | Language Server Protocol（`tynel lsp`） | S6.1, S6.2 | `bridge/tsgo/consumer -serve` 常驻 stdio JSON 会话与 `internal/host` 会话生命周期管理（保持 `archtest` 对 `typescript-go` 零外泄守卫）；`internal/lsp` 实现 LSP 3.17（`didOpen`/`didChange`/`didSave`/`didClose`、UTF-8 ↔ UTF-16 坐标转换、实时 `publishDiagnostics` 合并 TS + `capability` + `modules` 诊断、`hover`、`definition`、`references`、`documentSymbol`、`completion`、`prepareRename`/`rename` 与复用 `compiler/format` 的 `formatting`）；`tynel lsp` 命令 | 正向：自动化 JSON-RPC stdio 端到端测试覆盖未保存缓冲区实时诊断、含中文/emoji 行的精准定位、跨文件与本地包跳转定义、引用查找、`@tynel/*` 补全、安全重命名与文档格式化，会话退出干净；负向：畸形帧/未知方法/未初始化请求返回标准 JSON-RPC 错误码不崩溃，重命名标准库符号或保留字被安全拒绝，前端子进程异常退出可检测并恢复，`internal/archtest` 全绿 |
| S6.6 | 调试信息、符号检查与性能分析（`--debug`、`--profile`、`tynel debug`、`tynel profile`） | Stage 5（`S5.3`–`S5.5`） | `compiler/backend` 与 `internal/backend/gofork` 受控 `--debug`（`-gcflags=all=-N -l`，保留完整 DWARF 与局部符号）和 `--profile=cpu\|mem`（`-tags tynelprof` 链接隔离包 `runtime/prof`，默认构建零开销、零 `src/runtime` 补丁）；`cmd/compile/internal/tynel` 补充局部/参数源码位置细节；`tynel debug inspect\|lines\|stack`（基于 `debug/macho`、`debug/elf`、`debug/pe`、`debug/dwarf` 的源码行/符号/调用栈还原）与最小 `tynel debug dap` 协议适配；`tynel profile <file.pprof>`（解析标准 `pprof` 并归因至 Tynel 函数与 `.ts` 源码行） | 正向：`--debug` 产物经 `debug/dwarf` 验证包含真实 `.ts` 路径与行号，栈地址可还原为 `.ts` 文件与行号；`--profile=cpu\|mem` 对计算与分配样例采集非空样本并由 `tynel profile` 正确归因；默认构建不含 `runtime/pprof` 符号且 Mach-O 动态库白名单与零 `src/runtime` 补丁检查全绿；负向：损坏/非调试产物、`--debug` 与默认构建混淆、非法 `.pprof` 文件或宿主调试器缺失均给出清晰诊断 |
| S6.7 | 分层跨平台交叉构建与 Stage 6 综合验收 | S6.1–S6.6 | `runtime/fs` 错误分类拆分为跨平台实现文件（消除 POSIX `syscall.Errno` 在 Windows 下的编译阻断）；核查并记录 `runtime/{path,process,io,time}` 跨平台边界；`compiler/natives`、`tools/toolchain/go.lock.json` 与 `tynel dump targets` 落地 Tier 1（`darwin/arm64`）与 Tier 2（`linux/arm64`、`linux/amd64`、`windows/amd64`）两级验证状态；`tynel build --target` / `build-ir --target` 解禁四目标交叉编译并校验 ELF / PE32+ / Mach-O 格式与零 cgo 依赖；新用户全流程端到端回归、`docs/reference/tooling.md`、`docs/reference/targets.md` 与 `docs/validation/stage-6-tooling.md` | 正向：同一程序成功构建 `darwin/arm64`（Mach-O arm64，本机实跑通过）、`linux/arm64`（ELF AArch64）、`linux/amd64`（ELF x86-64）与 `windows/amd64`（PE32+ AMD64），跨平台构建身份与记录完整；新用户端到端闭环（`init` → `pkg` → `fmt` → `check` → `test` → `doc` → `lsp` → `debug` → `profile` → `build`）与 `./tools/clean-build`、`./tools/independent-run` 全绿；负向：`tynel run --target=<非本机>` 明确按 `target.not-host-runnable` 拒绝，未登记目标按 `target.unsupported` 拒绝，任何 Tier 2 目标不得被误标为实机运行通过 |

## 5. 已落地的 Stage 6 切片

### S6.1：项目清单、包管理与锁文件供应链校验

> 状态：已实现并验证（2026-11-26），详见 [S6.1 实施规格](../specs/s6-01-manifest-pkg-lock/spec.md)、[任务清单](../specs/s6-01-manifest-pkg-lock/tasks.md) 与 [S6.1 验收记录](../validation/s6-01-manifest-pkg-lock.md)。

S6.1 新增零后端依赖包 `compiler/manifest`（`tynel.json` / `tynel.lock` schema v1、语义化版本约束、安全 `.tar.gz` 归档解包、`.work/pkg/` 内容寻址缓存与实现 `compiler/project.Resolver` 的 `Workspace`），扩展 `bridge/tsgo/_adapter`、`bridge/tsgo/consumer` 与 `internal/host` 透传包导出路径映射，升级 `internal/build` 的 `build.Identity` 至 schema v4（纳入 `LockSHA256` 与不落盘的外部文件核验路径 `File.DiskPath`），并在 `cmd/tynel` 交付 `tynel init`、`tynel pkg lock|verify|list|cache` 以及 `tynel.json` 自动根发现与默认入口；全量 8 项 Fork 单测、36 个 Go 测试包、26 项 `bridge/go/check`、全部 `bridge/tsgo/check` 与中文/空格搬移逐字节一致回归全绿。

### S6.2：代码格式化器（`tynel fmt`）

> 状态：已实现并验证（2026-11-26），详见 [S6.2 实施规格](../specs/s6-02-formatter/spec.md)、[任务清单](../specs/s6-02-formatter/tasks.md) 与 [S6.2 验收记录](../validation/s6-02-formatter.md)。

S6.2 在隔离适配层 `bridge/tsgo/_adapter/format.go` 封装基于 AST 增量空白编辑的规范 2 空格格式化与二次语法自检，通过 `consumer -format` 与 `internal/host.FormatBatch` 实现单次进程批量格式化；新增 `compiler/format`（行尾/BOM 归一化、纯 Go LCS 统一差异 `UnifiedDiff`、目录递归过滤与同目录原子替换）与 `cmd/tynel/fmt.go`（默认事务性写回、`--check`、`--diff`、`--stdin`、`--json` 与 `tynel.json` 自动发现）；全量 37 个 Go 测试包、12 份语法语料的幂等及 NIR 语义等价验证、`bridge/go/check` 与 `bridge/tsgo/check` 全绿。

### S6.3：原生测试运行器（`tynel test` 与 `@tynel/test`）

> 状态：已实现并验证（2026-11-26），详见 [S6.3 实施规格](../specs/s6-03-test-runner/spec.md)、[任务清单](../specs/s6-03-test-runner/tasks.md) 与 [S6.3 验收记录](../validation/s6-03-test-runner.md)。

S6.3 新增独立分层运行时包 `runtime/testrt`（专用断言失败退出码 `7` 与 10 个类型安全断言实现），在保持 `tynel-stdlib/1` 与 `tynel-native-abi/1` 主版本及既有签名零破坏的前提下增补第 9 个标准库模块 `@tynel/test`（总计 111 项原生绑定）并刷新黄金快照；新增 `internal/testrunner`（`*.test.ts` 发现、无参 `void` `test*` 签名校验、单文件一次编译的受 `nir.Verify` 校验分派入口注入、`.work/test-cache/` 内容寻址缓存与逐用例独立子进程超时隔离）与 `cmd/tynel/test_cmd.go`（`--root`、`--filter`、`--timeout`、`--fail-fast`、`--json`）；全量 8 项 Fork 单测、39 个 Go 测试包、26 项 `bridge/go/check` 与 `bridge/tsgo/check` 全绿。

### S6.4：API 与标准库文档生成器（`tynel doc`）

> 状态：已实现并验证（2026-11-28），详见 [S6.4 实施规格](../specs/s6-04-docgen/spec.md)、[任务清单](../specs/s6-04-docgen/tasks.md) 与 [S6.4 验收记录](../validation/s6-04-docgen.md)。

S6.4 新增零后端与前端句柄隔离的编译器包 `compiler/docgen`（文档 IR schema v1、词法安全 JSDoc 提取与私有防泄漏规则、`frontend.Facts` 公开导出合成、9 个 `@tynel/*` 标准库与 111 项 `compiler/natives` 元数据聚合、`*.test.ts` 过滤目录发现、确定性 Markdown/JSON 渲染与原子写回），并在 `internal/archtest` 收紧分层边界；在 `cmd/tynel` 交付 `tynel doc [<file|dir>...|--stdlib|@tynel/<mod>] [--root] [--format=markdown|json] [-o <路径>]`；全量 8 项 Fork 单测、40 个 Go 测试包、26 项 `bridge/go/check`、`bridge/tsgo/check` 与跨目录搬移逐字节一致回归全绿。

### S6.5：Language Server Protocol（`tynel lsp`）

> 状态：已实现并验证（2026-11-28），详见 [S6.5 实施规格](../specs/s6-05-lsp/spec.md)、[任务清单](../specs/s6-05-lsp/tasks.md) 与 [S6.5 验收记录](../validation/s6-05-lsp.md)。

S6.5 在隔离适配层 `bridge/tsgo/_adapter/lsp.go` 基于上游 `internal/ls` 封装纯数据 `Hover`、`Definition`、`References`、`DocumentSymbols`、`Completions`、`PrepareRename` 与 `Rename`（保护 `@tynel/*` 标准库与保留字），保持根模块零 `typescript-go` 导入；在 `bridge/tsgo/consumer -serve` 与 `internal/host.Session` 实现常驻 NDJSON 会话、三源诊断合并（TS + `capability` + `modules`）与崩溃自动重启重放；新增 `internal/lsp`（`Content-Length` 传输、双向 UTF-8 ↔ UTF-16 换算、LSP 3.17 生命周期与复用 `compiler/format` 的格式化）与 `cmd/tynel/lsp_cmd.go`；全量 8 项 Fork 单测、41 个 Go 测试包、26 项 `bridge/go/check`、`bridge/tsgo/check` 与实机 stdio 烟测全绿。

### S6.6：调试信息、符号检查与性能分析（`--debug`、`--profile`、`tynel debug`、`tynel profile`）

> 状态：已实现并验证（2026-11-28），详见 [S6.6 实施规格](../specs/s6-06-debug-profile/spec.md)、[任务清单](../specs/s6-06-debug-profile/tasks.md) 与 [S6.6 验收记录](../validation/s6-06-debug-profile.md)。

S6.6 严守 ADR 0004 零 `src/runtime` 补丁与默认构建零开销原则，在 Go Fork `types.go` / `inject.go` 补充具名形参符号位置与条件采样入口包装，新增可独立测试包 `runtime/prof` 及条件编译文件 `bridge/go/support/prof_{cpu,mem}.go`，将 `Debug` / `Profile` 纳入 `build.Identity` v4，并在 `internal/backend/gofork` 受控启用 `-gcflags=all=-N -l` 与 `-tags tyneldebug|tynelprof`；新增纯 Go `internal/debuginfo` 与 `internal/profile` 交付 `tynel debug inspect|lines|stack|dap` 与 `tynel profile`，经全量 9 项 Fork 单测、44 个 Go 测试包、26 项 `bridge/go/check`、`bridge/tsgo/check`、`go tool nm` 零 `pprof` 检查及实机烟测全部通过。

### S6.7：分层跨平台交叉构建与 Stage 6 综合验收

> 状态：已实现并验证（2026-11-28），详见 [S6.7 实施规格](../specs/s6-07-cross-targets-and-acceptance/spec.md)、[任务清单](../specs/s6-07-cross-targets-and-acceptance/tasks.md) 与 [Stage 6 综合验收报告](../validation/stage-6-tooling.md)。

S6.7 将 `runtime/fs/fs.go` 的 POSIX `syscall.Errno` 分支拆分为按构建标签隔离的 `errno_{unix,windows,other}.go` 与可宿主单测的 `errno_windows_map.go`，并验证全部 11 个 `runtime/...` 包在 `darwin/arm64`、`linux/arm64`、`linux/amd64`、`windows/amd64` 四目标下以 `CGO_ENABLED=0` 零错误编译；在 `compiler/natives`、`tools/toolchain/go.lock.json` 与 `internal/toolchain` 落地 Tier 1（`compile-and-run-verified`）与 Tier 2（`cross-compile-verified`，`hostRunnable: false`）单一真相源，透传 `Target` 至 `build` / `build-ir` / `internal/backend/gofork` 并交付 `tynel dump targets`、`target.not-host-runnable`（退出 `3`）及 `target.unsupported`（退出 `3`）门禁；刷新 `native-abi-v1.json`、`stdlib-v1.json` 与 `toolchain.golden.json`，交付 [开发者工具链参考](../reference/tooling.md) 与 [分层跨平台目标支持参考](../reference/targets.md)，并经全量 9 项 Fork 单测、44 个 Go 测试包（含四目标 Mach-O / ELF / PE32+ 格式与零 cgo 校验及 Stage 6 新用户端到端闭环）、26 项 `bridge/go/check`、`bridge/tsgo/check`、`./tools/clean-build`（15,703 文件密封包与含空格中文目录搬移）与 `./tools/independent-run` 全绿完成 Stage 6 收口。

## 6. 明确不在本阶段

- 不实现 npm、`package.json`、`node_modules` 解析或 Node.js 兼容层（参见 [LANGUAGE.md](../../LANGUAGE.md) 第 9 节与 [ROADMAP.md](../../ROADMAP.md) 第 10.1 节）；
- 不建设公网包注册表服务端、用户鉴权系统或在线发布平台（本阶段包管理聚焦本地路径、归档依赖、离线锁文件与供应链校验）；
- 不开发独立的 VS Code / JetBrains 插件商店发布包（本阶段交付标准 stdio `tynel lsp` 与最小 `tynel debug dap` 协议服务端及客户端接入示例配置）；
- 不在未具备真实 Linux / Windows 运行环境前将 Tier 2 目标宣称为实机运行已验证（`run-verified`）；
- 不顺带引入新的重型 TypeScript 语言特性（如闭包、`class`、`throw`/`try-catch`、`async`/`await`）或新的网络/加密标准库模块（`@tynel/crypto`、`@tynel/net`）；
- 不修改上游 Go `src/runtime`、`cmd/link` 或 `cmd/asm`；
- 不进入 Stage 7（编译器核心自举）。

## 7. 主要风险与缓解

- **跨包路径与 `build.Identity` 相对路径约束冲突**：当前 `internal/build/identity.go` 的 `normalizeFiles` 只接受项目内规范相对路径并拒绝 `../`。若本地 `path` 依赖位于项目根目录之外，直接传入磁盘路径会破坏构建身份确定性；缓解方式是在 S6.1 为外部包建立规范的逻辑包路径空间（例如 `pkg/<name>@<version>/<rel>.ts`）并在 `tynel.lock` 中锁定包树摘要，同时通过项目/包根目录句柄核验真实文件内容，杜绝磁盘绝对路径进入构建身份与 `src.PosBase`。
- **`bridge/tsgo/consumer -serve` 常驻进程的稳定性与内存增长**：长期运行的 `typescript-go` 会话可能因频繁编辑产生旧 `compiler.Program` 内存滞留；缓解方式是在单文档更新时采用显式关闭旧 `Session` / 替换内存快照机制、限定并发请求队列深度，并由 `internal/host` 监控进程退出与超时重启。
- **LSP 中文/代理对行列号与格式化范围偏差**：TypeScript 诊断和 `frontend.Facts` 使用 UTF-8 字节偏移，LSP 使用 UTF-16 code unit；缓解方式是在 `internal/lsp` 复用 `compiler/source` 集中实现经充分单测的双向坐标换算，禁止各处理器自行计算列号。
- **格式化器引入非预期语义变化**：手写打印机容易在运算符优先级、模板字符串转义或自动分号插入边界出错；缓解方式是在 S6.2 对每条语料执行「格式化后重新经 `tynel check` 校验 + 对比格式化前后 NIR 语义 + 二次格式化逐字节幂等」三重验证。
- **交叉编译目标隐藏的 OS 差异**：`runtime/fs/fs.go` 已暴露 POSIX `syscall.Errno` 依赖，`runtime/path` 与 `runtime/process` 也可能存在路径分隔符或环境变量边界差异；缓解方式是在 S6.7 对全部 9 个 `runtime/...` 包执行四目标 `GOOS`/`GOARCH` 编译测试与静态审计，并将各目标已知边界明确写入 `docs/reference/targets.md`。

## 8. S6.0 决策确认记录

- Stage 5 收口提交（`1274c89`）已在本地分支就位；
- [ADR 0005](../decisions/0005-developer-tooling-and-package-boundary.md) 的五项基线决策已于 2026-11-26 确认：
  1. 包管理采用 Tynel 原生 `tynel.json` + `tynel.lock`（支持 `path` 与 `archive` 本地/归档依赖、显式导出映射、semver 约束与 SHA-256 校验，不兼容 `package.json` / `node_modules` / 公网注册表）；
  2. `@tynel/test` 保持 `tynel-stdlib/1` 主版本不变，作为纯增补模块登记并同步刷新黄金快照（不改动既有 8 个模块导出签名）；
  3. 通过扩展 `bridge/tsgo/consumer -serve` 常驻 stdio 会话支撑 `tynel lsp`，继续由 `internal/archtest` 守卫根模块零 `typescript-go` 导入；
  4. 调试与性能分析继续坚持 [ADR 0004](../decisions/0004-go-toolchain-fork-boundary.md) 零上游 `src/runtime` 补丁红线，通过 `--debug`（DWARF + `tynel debug`）与可选构建标签 `tynelprof`（默认构建零开销）实现；
  5. 跨平台采用 Tier 1（`darwin/arm64` 编译+本机运行双验证）与 Tier 2（`linux/arm64`、`linux/amd64`、`windows/amd64` 交叉编译与 ELF/PE 二进制头验证，明确标示未实机运行并拒绝 `tynel run --target=<非本机>`）两级策略；
- 按 S6.1 → S6.7 顺序串行推进；首个实施工作包为 S6.1（项目清单、包管理与锁文件供应链校验）。
