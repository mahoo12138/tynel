# S6B.3 验证报告：模块级 `const` 读取与模块 `Globals`

- **任务编号**：`S6B.3`
- **规格文档**：[docs/specs/s6b-03-module-globals/spec.md](../specs/s6b-03-module-globals/spec.md)
- **验证日期**：2026-11-30
- **验证环境**：macOS `darwin/arm64`，Go 1.27.3（隔离 Go Fork 工具链 `tynel-toolchain/1`，`overlay` 模式，零上游 `src/runtime` / `cmd/link` / `cmd/asm` 补丁）

## 1. 交付摘要

1. **NIR Schema 4 扩展（`compiler/nir`）**：
   - 在 `Module` 新增可选字段 `Globals []Global`（JSON `globals`），新增 `OpSetGlobal = "setGlobal"` 与 `OpGlobal = "global"`。
   - `codec.go` 与 `verify.go` 校验全局槽位唯一性、非 `void` 值类型约束、`setGlobal` 仅允许出现在 `Entry` 或 `__init` 初始化函数中且每个全局槽位最多写入一次、`global` 仅允许读取已声明槽位。
2. **前端能力与模块符号表（`compiler/capability`、`compiler/modules`）**：
   - 移除旧 `cap.module-const-in-function` 与 `module.captured-variable` 拦截，开放本模块函数、跨模块导入函数以及无捕获箭头/函数表达式读取模块级 `const` 绑定。
   - 新增静态模块初始化 TDZ 检测（`compiler/capability/tdz.go`，`cap.const-tdz`），拦截模块初始化期间对未初始化 `const` 的直接或经函数调用/回调参数传递读取。
   - 保持模块级 `let`（`cap.module-let`）与重赋值 `const`（TS2588 / `cap.assign-immutable`）继续被拒绝。
3. **降低与多模块合并（`compiler/lower`）**：
   - 在单文件（`Lower`）与多文件合并（`LowerMerged`）中按模块初始化顺序预登记所有顶层 `DeclConst` 为 `Module.Globals`（单文件保持源码名，多文件加 `m<idx>$<name>` 前缀）。
   - `initBody` 通过 `OpSetGlobal` 仅初始化一次，函数体与模块体通过 `OpGlobal` 读取，并保留可空联合缩窄拆箱与 `lower.const-tdz` 兜底检查。
4. **Go Fork 后端适配（`toolchain/go/overlay/cmd/compile/internal/tynel/`）**：
   - `goir_adapter.go` 新增 `irCreateGlobal`（通过 `ir.NewDeclNameAt`、`ir.PEXTERN` 与 `target.Externs` 声明包级全局变量，保持 Go GC 指针完全可见）。
   - `inject.go` 为 `m.Globals` 构造 `_tynel_g_<name>` 包级槽位并传入 `buildBody`；`lower.go` 实现 `setGlobal` 与 `global` 的 Go IR 生成。
   - 同步刷新 `internal/toolchain/testdata/toolchain.golden.json` 中自 `S6B.2` 新增 `bridge/go/support/numeric.go` 后的 `runtime.sha256` 摘要。

## 2. 实际执行的验证命令与结果

| 验证项 | 命令 | 结果 |
| --- | --- | --- |
| Go Fork 编译与内部包单测 | `./tools/toolchain/build-fork && ./tools/toolchain/build-fork --test-fork` | **PASS**（`cmd/compile/internal/tynel` 全部 9 项测试通过，含 Schema 4 `globals`/`setGlobal`/`global` 解码） |
| 核心编译器与运行时单测 | `go test -count=1 ./compiler/... ./internal/... ./runtime/...` | **PASS**（含 `TestVerifyGlobals`、`TestModuleConstReadInFunctionAndTDZ`、`TestBuildAllowsModuleConstReadInFunction`、`TestFunctionReadsModuleConstAndDetectsTDZ`） |
| 源码端到端回归（含单文件正负向） | `go test -count=1 ./tests/source ./tests/native` | **PASS**（新增 `module-const`、`module-const-tdz`、`module-const-tdz-forward`、`module-const-assign` 全部通过） |
| 多文件跨模块 CLI 与 GC 压力测试 | `go test -v -count=1 ./cmd/tynel -run "TestCrossModuleConst\|TestDumpToolchainMatchesGoldenVersionAndToolchainCommand"` | **PASS**（跨模块私有/导出 `const` 读取、对象引用身份共享、单次初始化、`GOGC=1` GC 可见性、重赋值/模块 `let`/依赖 TDZ 负向用例全绿） |
| Go 后端桥接检查 | `./bridge/go/check` | **PASS**（全部 26 项检查通过） |
| TypeScript 前端桥接检查 | `./bridge/tsgo/check` | **PASS**（全部检查通过，含 `bridge/tsgo/consumer` 全量单测） |
| 格式与空白检查 | `gofmt -w ... && git diff --check` | **PASS**（零格式与尾随空白问题） |

## 3. 架构红线核查

- 零用户业务 `.go` 源码生成：已确认（直接通过 Go Fork `ir.PEXTERN` 节点构造）。
- 零 JS 引擎嵌入、零 `typescript-go` 句柄泄漏：已确认。
- 零上游 Go `src/runtime`、`cmd/link`、`cmd/asm` 补丁：已确认（仅修改 `toolchain/go/overlay/cmd/compile/internal/tynel/`）。
- 全局指针槽位 Go GC 可见性：已确认（在 `GOGC=1 GOMAXPROCS=1` 下通过跨模块共享对象全局读写验证）。
