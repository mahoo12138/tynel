# 0005 开发者工具链、包管理与分层跨平台构建边界

> 状态：已确认（2026-11-26，Stage 6 基线决策）
> 关联：[ROADMAP.md](../../ROADMAP.md) 阶段 6、[LANGUAGE.md](../../LANGUAGE.md)、[Stage 6 实施计划](../plans/stage-6.md)、[ADR 0001](0001-target-darwin-arm64.md)、[ADR 0002](0002-language-and-compatibility-policy.md)、[ADR 0004](0004-go-toolchain-fork-boundary.md)

## 背景

Stage 0 至 Stage 5 已交付 Tynel 的语言宪章、值模型（NIR schema 3、Runtime ABI v1）、日常 TypeScript 语法子集、8 个 `@tynel/*` 内置标准库模块（`tynel-stdlib/1`、`tynel-native-abi/1` 共 101 项绑定），以及可从锁定上游 Go 源码与补丁集完整自举的底层工具链（`tynel-toolchain/1`、`compiler/backend` 接口、NIR `Pos` → Go `src.XPos` 源码位置映射、分层可测 `runtime/...`、`build.Identity` v3 与 `release.json` v3），并在 `1274c89` 完成 Stage 5 收口。

进入 [ROADMAP.md](../../ROADMAP.md) 阶段 6（工具链与开发者体验）后，目标不再是继续扩张表层语法，而是把 Tynel 从「能编译单个或多个 `.ts` 文件的编译器原型」升级为「新用户可初始化项目、声明依赖、格式化、测试、查文档、在编辑器里实时交互、调试、做性能分析并交叉构建多平台产物的完整工程工具链」。代码库实测显示当前存在七个边界缺口：

1. **缺少项目清单与包解析协议**：当前 `compiler/project` 仅支持项目根内显式相对 `.ts` 路径，裸模块名一律按 `project.bare-module` 拒绝；没有 `tynel.json`、`tynel.lock`、`tynel init` 或包缓存/校验流程，跨项目复用代码只能手工复制文件。
2. **缺少代码格式化器与原生测试运行器**：用户代码没有统一的确定性格式化入口（`tynel fmt`），也没有原生测试发现、隔离执行、过滤与断言框架（`tynel test`）；仓库现有的 `./tools/test` 只测 Go 实现的编译器本身。
3. **缺少从单一真相源生成的 API 文档工具**：`compiler/stdlib` 已嵌入 8 份 `.d.ts` 声明，`compiler/natives` 已携带 `effect`、`targets` 与 `doc` 字段，但尚无 `tynel doc` 把用户模块导出与标准库契约输出为确定性 Markdown / JSON 文档。
4. **前端宿主仅支持一次性子进程调用**：`internal/host` 每次命令都重新拉起 `.work/frontend/bin/consumer`；这种方式足以支撑 CLI 构建，但无法满足 LSP（`tynel lsp`）在编辑器键入时的内存缓冲区增量同步、低延迟诊断、Hover、跳转定义、引用查找、补全与重构需求。
5. **源码位置已落盘但缺少调试与性能分析工作流**：S5.3 已将 `.ts` 相对路径与行号写入 Go `src.XPos` 与行号表，但尚无受控的 `--debug` 构建模式、DWARF / 符号检验与调试适配入口，也尚无零默认开销的 CPU / 内存采样分析链路。
6. **跨平台构建尚未分级解禁**：`cmd/tynel/source.go` 的 `checkTarget` 目前仅接受 `darwin/arm64`；同时代码库审计发现 `runtime/fs/fs.go` 直接引用了 POSIX `syscall.Errno`（如 `syscall.ENOTEMPTY`），在扩展到 `windows/amd64` 交叉编译前必须完成跨平台错误分类适配，且必须诚实区分「仅交叉编译验证」与「实机运行验证」。
7. **工具链能力扩张容易冲破既有架构隔离**：如果不先锁定边界，LSP 容易诱惑代码在根 Go 模块直接导入 `typescript-go`，包管理器容易滑向不受控的 npm / `node_modules` 兼容泥潭，性能分析与调试容易诱发无节制的上游 Go `src/runtime` 补丁。

按照 [LANGUAGE.md](../../LANGUAGE.md) 第 7.1 节与 [ADR 0001](0001-target-darwin-arm64.md)、[ADR 0004](0004-go-toolchain-fork-boundary.md) 的复评条件，在开工实现 Stage 6 各工具子系统前，先用本 ADR 固化架构边界与兼容契约。

## 选项

### 1. 开发者工具的交付形态与前端会话边界

1. **拆分为多个独立命令行与第三方包装工具**：分别提供 `tynel-fmt`、`tynel-test`、`tynel-lsp`、`tynel-pkg` 等独立二进制，或把 LSP 与格式化直接外包给外部 Node.js / `tsserver` / Prettier 进程。会立刻引入外部运行时依赖、分裂诊断与解析规则，破坏「不依赖宿主 Node/JS 引擎」和单一工具链体验。
2. **在根模块直接引入 `typescript-go` 实现 LSP 与格式化**：打破 Stage 1 与 Stage 5 由 `internal/archtest` 守卫的前端隔离边界，让上游内部类型重新耦合到 `cmd/tynel` 和 `compiler/`。
3. **统一收敛在 `tynel` 单一命令行入口，扩展受控前端常驻会话（推荐）**：所有开发者子命令均作为 `tynel` 子命令交付（计划中的 `init`、`pkg`、`fmt`、`test`、`doc`、`lsp`、`debug`、`profile`），复用同一套 `compiler/*`、`internal/build` 与锁定的前端适配层；针对 LSP 交互延迟，在 `bridge/tsgo/consumer` 增加受控 stdio 常驻会话模式，通过 `internal/host` 以纯数据 JSON 协议通信，继续由 `internal/archtest` 保证 `typescript-go` 句柄不出 `bridge/tsgo`。

### 2. 包管理边界

1. **直接兼容 `package.json`、`node_modules` 与 npm 注册表**：按照 [LANGUAGE.md](../../LANGUAGE.md) 第 9 节与 [ROADMAP.md](../../ROADMAP.md) 第 10.1 节，npm 生态隐含大量 CommonJS / 动态加载 / Node.js 宿主 API 约定，与 Tynel 原生编译契约严重冲突，会拖垮主线。
2. **只做 Tynel 原生项目清单 `tynel.json` 与离线可验锁文件 `tynel.lock`（推荐）**：首版包管理面向本地路径依赖（`path`）与本地/归档包（`archive`，带 SHA-256 校验与内容寻址缓存 `.work/pkg/`），提供显式包导出映射、语义化版本约束、依赖图环检测与供应链摘要校验；通过实现 `compiler/project.Resolver` 接入既有 `graph.Load` / `merge` 与 `tyneladapter` 的 `Paths` 映射，明确保留「不解析 `node_modules`、不读 `package.json`、不建设公网包仓库服务」的边界。

### 3. 调试与性能分析对 Go Runtime 的影响

1. **通过修改上游 Go `src/runtime` 植入自定义调试器与采样器**：会打破 [ADR 0004](0004-go-toolchain-fork-boundary.md) 确立的「零投机 `src/runtime` 补丁」原则，抬高上游 Go 升级成本，并给所有默认构建引入额外运行时风险。
2. **保持零 `src/runtime` 补丁，通过显式构建模式与可选构建标签分层接入（推荐）**：
   - 调试能力基于 S5.3 的真实 `src.XPos`，通过计划中的 `tynel build --debug` 传递受控后端编译选项（禁止内联/优化，保留完整 DWARF `.debug_line` 与符号表），配合纯 Go `debug/macho` / `debug/elf` / `debug/pe` / `debug/dwarf` 检验工具与最小 DAP / 宿主调试器桥接；
   - 性能分析能力通过独立构建标签（如 `tynelprof`）按需链接隔离的 `runtime/prof` 适配包（复用 Go 标准库 `runtime/pprof` 与内存统计），默认构建完全不链接采样代码，保持零性能与体积开销，且不触碰 `src/runtime`。

### 4. 跨平台构建与验证口径

1. **继续仅允许 `darwin/arm64`，把跨平台整体推迟到 Stage 7 之后**：无法满足 [ROADMAP.md](../../ROADMAP.md) 阶段 6 对多目标构建的规划，也会让 `runtime/fs` 等隐藏平台假设继续累积。
2. **直接把 `linux/amd64`、`linux/arm64`、`windows/amd64` 全部标为 `supported`**：违背 [LANGUAGE.md](../../LANGUAGE.md) 第 5.3 节「测试没有执行或只覆盖单一平台时，不能标记为 `supported`」的诚实原则。
3. **实行两级诚实目标矩阵，复用纯 Go `CGO_ENABLED=0` 交叉编译（推荐）**：保持 `darwin/arm64` 为 **Tier 1（`compile-and-run-verified`）**，将 `linux/arm64`、`linux/amd64` 与 `windows/amd64` 纳入 **Tier 2（`cross-compile-verified`）**，在 `darwin/arm64` 宿主上通过锁定 Go 工具链执行真实交叉编译，并用二进制头（ELF / PE32+）、零 cgo 动态库依赖与符号/DWARF 检查做自动验收；`tynel run --target` 对非本机目标明确拒绝，文档与计划中的 `tynel dump targets` 始终显式区分两级验证状态。

## 决定

对四项议题均采用推荐方案，确立以下 Stage 6 基线约束：

- **统一 CLI 与前端隔离守卫**：所有 Stage 6 开发者能力收敛在 `tynel` CLI 下（计划中的 `init`、`pkg`、`fmt`、`test`、`doc`、`lsp`、`debug`、`profile` 以及 `dump targets`），统一复用 `--diagnostics=human|json` 与现有退出码契约（源码错 `1`、用法错 `2`、能力不支持 `3`、环境/锁/发行错 `4`、内部故障 `5`、用户程序数据错 `6`）。`bridge/tsgo/consumer` 仅在受控 stdio 常驻会话协议下向 `internal/host` 暴露纯数据交互查询，根 Go 模块不得导入 `typescript-go` 任何包。
- **Tynel 原生包与清单边界**：引入计划中的 `tynel.json`（schema v1）与 `tynel.lock`（schema v1），仅支持显式声明的本地路径依赖（`path`）与归档依赖（`archive`）及内容寻址缓存；拒绝 `node_modules`、`package.json` 与未声明裸模块名。包解析通过新的 `compiler/project.Resolver` 实现接入 `graph.Load`，并同步注入 `tyneladapter` 的 `Paths`，使前端与依赖图对包文件路径保持单一共识。锁文件摘要与跨包逻辑文件身份进入 `build.Identity`（升级至 schema v4）。
- **确定性格式化、原生测试与单一真相源文档**：
  - 计划中的 `tynel fmt` 面向 Tynel TypeScript 子集提供幂等格式化、注释与 UTF-8 保真、`--check` / `--diff` / `--stdin` 模式与原子写盘，语法错误文件一律拒绝且不覆写；
  - 计划中的 `tynel test` 发现并原生编译运行 `*.test.ts` 用例，提供进程隔离、测试过滤（`--filter`）、超时控制与 JSON 报告，并以内置 `@tynel/test` 提供最小类型安全断言原语（不破坏 Stage 4 已验收的 8 个模块与 101 项绑定签名）；
  - 计划中的 `tynel doc` 直接消费 `frontend.Facts` + 源码文档注释（用户模块）与 `compiler/stdlib` / `compiler/natives` 契约（内置标准库），输出确定性 Markdown 与 JSON 文档。
- **零 `src/runtime` 补丁的调试与性能分析**：继续守住 [ADR 0004](0004-go-toolchain-fork-boundary.md) 零 `src/runtime` 补丁红线与 `internal/archtest` 检查。`--debug` 与 `--profile` 作为显式构建配置进入 `build.Identity.Config` 与 `compiler/backend`，确保调试/采样产物与默认构建产物隔离缓存；默认构建保持零 `runtime/pprof` 依赖与既有 Mach-O 动态库白名单不变。
- **两级诚实跨平台策略（更新 [ADR 0001](0001-target-darwin-arm64.md) 复评路径）**：`darwin/arm64` 为 Tier 1（编译与本机运行双验证），`linux/arm64`、`linux/amd64`、`windows/amd64` 为 Tier 2（纯 Go `CGO_ENABLED=0` 交叉编译、目标可执行格式与零 cgo 依赖验证，未实机运行）。补齐 `runtime/fs` 的跨平台错误码分类文件，任何未在真实目标系统执行过的平台不得在矩阵、CLI 或文档中标记为实机运行通过。

## 影响

- `cmd/tynel` 将扩展为完整开发者工具链入口，原有 `version`、`help`、`toolchain`、`check`、`build`、`run`、`dump`、`build-ir` 全部向后兼容；无 `tynel.json` 的既有单文件与 `--root` 工作流保持可用。
- `compiler/project.Resolver`、`compiler/backend` 与 `bridge/tsgo/consumer` 均沿既有抽象演进：`graph.Load`、`modules.Build`、`merge.Build`、`lower` 与 NIR schema 3 保持稳定，不引入后端或编辑器专用节点。
- `compiler/stdlib` 将新增计划中的 `@tynel/test` 断言模块（保持 `tynel-stdlib/1` 主版本不变、纯增补不改动现有 8 个模块的导出签名，并同步更新标准库与 Native ABI 黄金快照）。
- `internal/build` 的 `build.Identity` 将升级至 schema v4（新增可选的 `lockSha256`、`debug`、`profile` 与目标平台字段，保持单文件/无锁文件构建的确定性与清晰版本拒绝诊断）。
- `tools/toolchain/go.lock.json` 与 `compiler/natives` 的目标清单将支持两级验证状态标记；`runtime/fs/fs.go` 的 `syscall.Errno` 分派拆分为按平台构建标签组织的实现文件。
- 既有已完成标签（`mvp/01-native-ir` 至 `mvp/06-compiler-mvp`）、Stage 4 收口（`4cbc205`）与 Stage 5 收口（`1274c89`）保持不可变。

## 代价与风险

- **常驻前端进程状态管理复杂度**：`bridge/tsgo/consumer` 新增常驻会话模式后，需要妥善处理并发取消、文档版本乱序、内存上限与崩溃自动重启；通过严格的协议单测、无状态快照重建兜底与超时回收控制风险。
- **LSP UTF-16 与源码 UTF-8 坐标换算误差**：LSP 协议默认使用 UTF-16 code unit 列号，而 `compiler/source` 与 `tyneladapter` 使用 UTF-8 字节偏移；必须在 `internal/lsp` 统一封装双向位置换算，并用含中文、emoji（代理对）与多行编辑的专项用例覆盖。
- **自定义格式化器与新 TypeScript 语法的同步成本**：格式化器需忠实覆盖当前支持的全部语法与注释形态，避免破坏模板字符串或合法语法；通过「解析前检查 → 格式化 → 幂等复验 → 编译检查/NIR 等价校验」四道门禁防回归。
- **宿主调试器权限差异**：macOS 下真机 attach `lldb` 受系统开发者权限与沙箱策略影响；因此将「产物 DWARF / 符号 / 行号静态校验与栈地址还原」与「交互式调试器桥接」解耦，确保核心调试信息验收可在无特权环境稳定复现。
- **交叉编译目标的运行时差异风险**：Tier 2 目标虽经过交叉编译与二进制格式校验，但仍可能存在目标系统运行时细节差异（如 Windows 路径分隔符、退出码或时钟精度）；通过 Tier 1 / Tier 2 显式分层与文档声明杜绝虚假承诺，并为未来在 Linux / Windows 实机或 CI 上升级至 Tier 1 保留清晰验收清单。

## 复评条件

出现以下任一情况时重新评估本决定：

- 需要引入远程包注册表、在线拉取协议、签名密钥信任链或第三方包分发服务；
- LSP 需要深入语义重构（如跨多包类型推导重构或复杂 TypeScript 泛型实例化补全），使得纯 JSON 桥接协议的吞吐成为实测瓶颈；
- 获得原生 Linux 或 Windows 实机 / 受控运行环境，需要将 `linux/arm64`、`linux/amd64` 或 `windows/amd64` 从 Tier 2 升级为 Tier 1；
- 调试器或性能分析器出现无法通过 Go 标准 DWARF 与 `runtime/pprof` 满足的实证需求（例如未来引入协程/异步任务栈映射），需要修改 Go `src/runtime` 或 `cmd/link`；
- 进入 Stage 7（编译器自举），需要决定哪些开发者工具随编译器核心迁入 Tynel 实现、哪些继续留作基础设施。
