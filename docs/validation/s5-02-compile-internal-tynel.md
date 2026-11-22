# S5.2 验收：`cmd/compile/internal/tynel` 模块化与 Go API 隔离层

> 验证日期：2026-11-22（本地实际运行时间，不是 Git 提交时间）
> 目标：darwin/arm64
> 状态：已实现并验证
> 关联：[Stage 5 计划](../plans/stage-5.md)、[ADR 0004](../decisions/0004-go-toolchain-fork-boundary.md)、[S5.2 实施规格](../specs/s5-02-compile-internal-tynel/spec.md)、[S5.2 任务清单](../specs/s5-02-compile-internal-tynel/tasks.md)、[bridge 说明](../reference/bridge.md)、[编译器发行目录](../reference/release.md)

## 1. 交付范围

- **独立内部包 `cmd/compile/internal/tynel`**：移除原 2,490 行单体 `bridge/go/gc/tynel_bridge.go`，在 `toolchain/go/overlay/cmd/compile/internal/tynel/` 拆分为 7 个生产文件与 1 个单元测试文件（全部保留 `//go:build tynelgc`）：
  - [goir_adapter.go](../../toolchain/go/overlay/cmd/compile/internal/tynel/goir_adapter.go)（259 行）：唯一集中封装 Go 编译器内部包（`cmd/compile/internal/{base,ir,typecheck,types}`、`cmd/internal/src`、`go/constant`）的类型别名、IR 构造器、符号表查询、函数注册与错误出口；
  - [inject.go](../../toolchain/go/overlay/cmd/compile/internal/tynel/inject.go)（108 行）：公开 `Inject(target *ir.Package)` 入口、环境变量守卫、包名/入口校验与 `main` 包装生成；
  - [nir.go](../../toolchain/go/overlay/cmd/compile/internal/tynel/nir.go)（253 行）：纯 Go 标准库实现 NIR schema 1/2/3 解码、legacy 类型名兼容、`parseBits`/`needsBits`、`bridgeIndex`、返回路径与循环跳转目标收集；
  - [types.go](../../toolchain/go/overlay/cmd/compile/internal/tynel/types.go)（515 行）：`supportSymbols` 装载与 `object` / `list` / `tuple` / `union` / `function` / 签名物理类型构造；
  - [natives.go](../../toolchain/go/overlay/cmd/compile/internal/tynel/natives.go)（418 行）：66 项标量/切片 `nativeSupportMap`、19 项对象 `objectNativeSupportMap` 与 `objectNativeHelper` 惰性生成；
  - [collections.go](../../toolchain/go/overlay/cmd/compile/internal/tynel/collections.go)（275 行）：16 项 `@tynel/collections` 多态静态 IR 辅助函数生成与 `clear` 槽位清零；
  - [lower.go](../../toolchain/go/overlay/cmd/compile/internal/tynel/lower.go)（938 行）：`localScope`、`bodyBuilder`、语句/表达式降低、`arrayIndex` 与 `exprType`；
  - [tynel_test.go](../../toolchain/go/overlay/cmd/compile/internal/tynel/tynel_test.go)（193 行）：直接覆盖 NIR schema 1/3 解码、字面量提取、位模式与索引辅助、控制流分析、66+19+16=101 项 Native ABI 无重叠覆盖以及 Go IR 操作符映射表。
- **上游极简补丁与清单同步**：[0001-gc-tynel-inject.patch](../../toolchain/go/patches/0001-gc-tynel-inject.patch)（22 行，SHA256 `b9f82b54b7bbb2b585daa67299c1dc641cde6dca00120f8591105667b1229c3a`）仅在 `src/cmd/compile/internal/gc/main.go` 增加 1 行 `"cmd/compile/internal/tynel"` 导入与 1 行 `tynel.Inject(typecheck.Target)` 调用；同步更新 [manifest.json](../../toolchain/go/patches/manifest.json)（7 条 `overlays` 映射，SHA256 `365a59b9040664dbe95b666f16763f106d24f72096aaa15f89c7944e4871c001`）与 [go.lock.json](../../tools/toolchain/go.lock.json)（规范补丁集摘要 `07cbc12ccf83e47fd516781e007bc7f775e39b3c3fd3a6cacf0f353459854fce`）。
- **Fork 内部包单测入口 `--test-fork`**：在 [fork.go](../../internal/toolchain/fork.go) 新增 `TestForkPackages`（通过 `go test -c -vet=off -tags tynelgc -overlay=...` 编译并执行独立测试二进制，规避 `go test` 对新建虚拟目录的 `chdir` 限制），在 [tools/toolchain/fork/main.go](../../tools/toolchain/fork/main.go) 暴露 `--test-fork`，并在 [tools/test](../../tools/test) 与 [tools/clean-build](../../tools/clean-build) 中串联执行；在 [fork_test.go](../../internal/toolchain/fork_test.go) 新增 `TestTestForkPackages`。
- **架构守卫与发行适配**：在 [arch_test.go](../../internal/archtest/arch_test.go) 新增 `TestForkTynelIsolatesGoCompilerInternals`（`go/parser` 静态强制除 `goir_adapter.go` 及 `inject.go` 的 `ir` 签名外不得直接导入 Go 内部包或 `go/constant`）；更新 [release.go](../../internal/release/release.go)、[tools/release/main.go](../../tools/release/main.go) 与 [build_test.go](../../internal/build/build_test.go) 适配新 overlay 路径。

## 2. 构筑确定性、内部包单测与上游只读核对

```zsh
# 校验补丁清单与锁文件、对锁定 go1.27.3-src 干跑补丁并连续构筑两次核对确定性。
./tools/toolchain/prep
./tools/toolchain/build-fork --verify-patches
./tools/toolchain/build-fork && shasum -a 256 .work/bridge/compile
./tools/toolchain/build-fork && shasum -a 256 .work/bridge/compile

# 编译并直接运行 cmd/compile/internal/tynel 内部 Go 单元测试。
./tools/toolchain/build-fork --test-fork
```

实测结果：

- `./tools/toolchain/prep` 输出 `Go Fork 补丁：1 个，清单与摘要与锁文件一致（07cbc12ccf83）`，宿主 Go 保持 `/usr/local/go/bin/go`（`go version go1.27.0 darwin/arm64`）未改动；
- `./tools/toolchain/build-fork --verify-patches` 输出 `补丁干跑校验通过：tynel-toolchain/1（go1.27.3，1 条补丁，摘要 07cbc12ccf83）`；
- 连续两次 `./tools/toolchain/build-fork` 均产出逐字节一致的 `.work/bridge/compile`（`compilerSHA256`: `e86b07ad69f084d1d9685601f47a48fc9d5c595589b70117cfcfb784d94746d1`），戳记 `.work/bridge/stamp.json`（`schemaVersion: 2`）完整记录全部 `10` 项 `sources`（`manifest.json`、补丁、7 个 `cmd/compile/internal/tynel/*.go` 文件与 `upstream/src/cmd/compile/internal/gc/main.go`）；
- `./tools/toolchain/build-fork --test-fork` 通过 `cmd/compile/internal/tynel` 全部 `6` 项单元测试：`TestDecodeModuleVersionsAndLegacyTypeIDs`、`TestExprLiteralExtractors`、`TestBitsAndBridgeIndex`、`TestControlFlowHelpers`、`TestNativeABIDispatchCompletenessAndDisjointness`、`TestGoIRAdapterOperatorMaps`；
- 上游 `.work/toolchain/go1.27.3-src/src/cmd/compile/internal/gc/main.go` 与隔离 SDK 对应文件哈希维持 `630003459bf6c39ee0c795be1de24d184ae27ddc432a923a4ae7ec86256ad05c` 未改动。

## 3. 全量回归与密封发行验证

```zsh
# 格式检查。
gofmt -l toolchain/go/overlay internal/archtest internal/toolchain internal/build internal/release tools/toolchain tools/release

# 串行运行 23 项独立 NIR bridge 夹具、重建 CLI、前端适配检查与全量 Go 测试。
./bridge/go/build && ./bridge/go/check
./tools/build && ./tools/toolchain/prep --frontend-only && ./bridge/tsgo/check
./tools/test

# 组装本地发行包并搬移至含空格和中文的路径验证构建、运行与篡改拒绝。
./tools/package --out .work/validation/s5-02/release-pkg
cp -R .work/validation/s5-02/release-pkg ".work/validation/s5-02/搬移 后的发行包"
./tools/package --verify ".work/validation/s5-02/搬移 后的发行包"
```

实际结果：

- `gofmt -l` 无输出；
- `./bridge/go/check` 全部 `23` 项独立 NIR 后端回归通过（含坏 NIR、缺支持函数、缺失入口与 `main` 冲突等全部负向用例）；
- `./bridge/tsgo/check` 全部通过；
- `./tools/test` 自动串行执行 `./tools/toolchain/build-fork --test-fork`（`cmd/compile/internal/tynel` 1 个包 6 项单测通过）与全部 `24` 个 Go 测试包（含 `internal/archtest` 新增的 `TestForkTynelIsolatesGoCompilerInternals` 与 `internal/toolchain` 新增的 `TestTestForkPackages`），报告 `测试通过：24 个包`；
- `./tools/package` 组装本地发行包（`15,683` 个文件，`darwin/arm64`，`tynel-stdlib/1` / `8` 个模块，`toolchain/go/overlay/cmd/compile/internal/tynel/` 包含全部 7 个生产文件且不含测试文件），搬移至 `.work/validation/s5-02/搬移 后的发行包` 后 `--verify` 通过，包内 `./bin/tynel build examples/add.ts -o out/add && ./out/add` 输出 `42`（`2,446,658` 字节，编译器 `e86b07ad69f0`），`./bin/tynel run examples/stdlib/main.ts` 输出全部 `6` 行标准库自测结果（`math=ok`、`text=ok`、`path=report.md:/tynel/report.md`、`time=2026-11-20T01:00:02.000Z`、`clock=ok`、`fs=ok`）；
- **负向篡改与架构边界验收**：向搬移发行包内的 `toolchain/go/overlay/cmd/compile/internal/tynel/lower.go` 追加一行注释后，运行 `./bin/tynel build examples/add.ts -o out/tamper` 立即以退出码 `4`（`release.mismatch`）拒绝；开发树下 `TestRunRejectsStaleCompiler` 确认改动 `toolchain/go/overlay/cmd/compile/internal/tynel/inject.go` 后 `stamp.json` v2 报 `build.stale-compiler`（退出 `4`）；`TestNoGoCompilerInternalsOutsideBridge` 与 `TestForkTynelIsolatesGoCompilerInternals` 同时守住仓库内外边界。

## 4. 边界与后续

- 所有生成的 Go IR 节点位置仍统一经 `irDefaultPos()` 返回 `base.AutogeneratedPos`；将 NIR `Pos` 映射到真实 Go `src.PosBase` / `src.XPos` 属于 S5.3；
- `bridge/go/support/support.go` 拆分与 Runtime 适配层回归属于 S5.4；
- `compiler/backend` 抽象、编译型 Go 工具包装器与 `release.json` v3 属于 S5.5；
- `make.bash` 全源码自举与上游同步演练属于 S5.6。
