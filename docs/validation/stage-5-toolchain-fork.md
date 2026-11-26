# Stage 5 综合验收报告：Go 基础设施 Fork 与原生工具链自主化

> 验证日期：2026-11-26（本地实际运行时间，不是 Git 提交时间）
> 目标：`darwin/arm64`
> 关联：[Stage 5 实施计划](../plans/stage-5.md)、[ADR 0004](../decisions/0004-go-toolchain-fork-boundary.md)、[Go Fork 维护手册](../reference/toolchain-fork.md)、[Runtime 适配契约](../reference/runtime-adapter.md)、[ROADMAP.md](../../ROADMAP.md)

## 1. 阶段交付总览

Stage 5 将原有临时脚本与单体桥接收敛为仓库内版本化、可审计、可从锁定上游源码与补丁集完整自举的 `tynel-toolchain/1` 基础设施，全部 7 个工作包（S5.0–S5.6）均已完成实现与验证：

| 工作包 | 提交 / 状态 | 核心交付 | 规格与验收 |
| --- | --- | --- | --- |
| S5.0：Fork 边界与架构决策 | `451f9ea`（已确认） | `ADR 0004` 与 `docs/plans/stage-5.md`，确立仓库内 `toolchain/go/`、双模式构筑、零投机 `src/runtime` 补丁与后端抽象边界 | [ADR 0004](../decisions/0004-go-toolchain-fork-boundary.md) / [计划](../plans/stage-5.md) |
| S5.1：`toolchain/go/` 清单、锁文件 v2 与构筑器 | `6df5e3e`（已提交验证） | `toolchain/go/patches/manifest.json`、`go.lock.json` v2、`internal/toolchain/fork.go`、`./tools/toolchain/build-fork` 与 `stamp.json` v2 | [规格](../specs/s5-01-toolchain-fork-manifest/spec.md) / [验收](./s5-01-toolchain-fork-manifest.md) |
| S5.2：`cmd/compile/internal/tynel` 模块化与 API 隔离 | `0bf063a`（已提交验证） | 拆分 2,490 行单体桥接至 `toolchain/go/overlay/cmd/compile/internal/tynel/`、`goir_adapter.go` 单点隔离、`--test-fork` 与 `archtest` 守卫 | [规格](../specs/s5-02-compile-internal-tynel/spec.md) / [验收](./s5-02-compile-internal-tynel.md) |
| S5.3：NIR `Pos` → Go `src.XPos` 源码位置映射 | `6973848`（已提交验证） | `pos.go` 纯标准库位置规范化与 `src.PosBase`/`src.XPos`/`fn.Endlineno` 映射，单/多文件/泛型 `objdump` 输出真实 `.ts` 行号且跨目录/回放逐字节一致 | [规格](../specs/s5-03-nir-pos-xpos/spec.md) / [验收](./s5-03-nir-pos-xpos.md) |
| S5.4：Tynel Runtime 适配层与模块化原生支持 | `1784ef4`（已提交验证） | 拆分 1,594 行 `support.go` 为 `runtime/tynelrt` + 8 个域包，211 行极薄 `package main` 转发入口，零 `src/runtime` 补丁，GC/栈/退出 `6`/Mach-O 边界回归 | [规格](../specs/s5-04-runtime-adapter/spec.md) / [验收](./s5-04-runtime-adapter.md) |
| S5.5：`compiler/backend`、编译型包装器与 `tynel-toolchain/1` | `9e47840`（已提交验证） | `compiler/backend`、`internal/backend/gofork`、编译型 `cmd/tynel-toolexec`（替代 `/bin/sh`）、`tynel dump toolchain` 黄金快照、`build.Identity` v3、`release.json` v3 与扩展 `archtest` | [规格](../specs/s5-05-backend-toolexec-toolchain/spec.md) / [验收](./s5-05-backend-toolexec-toolchain.md) |
| S5.6：全源码自举（`source-bootstrap`）、同步演练与阶段验收 | 本次验收（2026-11-26） | `./tools/toolchain/bootstrap`（`src/make.bash` 全源码自举）、`./tools/toolchain/sync-check`、`tools/clean-build --bootstrap`、[维护手册](../reference/toolchain-fork.md) 与双模式对比实证 | [规格](../specs/s5-06-source-bootstrap-sync/spec.md) / 本报告 |

## 2. `tynel-toolchain/1` 身份基线（2026-11-26）

| 维度 | 实测值 |
| --- | --- |
| Toolchain Version | `tynel-toolchain/1`（唯一已验证目标 `darwin/arm64`） |
| 上游 Go 基线 | `go1.27.3`（标签 `go1.27.3`，提交 `2aae1000ea1d4b28923b96db28acf4e3b99d6aff`，BSD-3-Clause） |
| 最低引导版本 | `go1.24`（`source-bootstrap` 默认使用锁定隔离 SDK `go1.27.3`，不依赖未声明宿主 Go） |
| 上游补丁清单 | `1` 条（`0001-gc-tynel-inject`，子系统 `compile`，目标 `src/cmd/compile/internal/gc/main.go`；`src/runtime`、`cmd/link`、`cmd/asm` 补丁数均为 `0`） |
| Fork 补丁集摘要（`patchSetSha256`） | `4e329261464b5dae68f85d3db0a9c04842d7a644b3751b6f09a139a710904ad7` |
| 分层 Runtime 摘要（`runtimeSha256`） | `0f5b8f70152d0cf63cfc47a95eb72432e1527646a9a15c30f4d4800e92bd6433` |
| 标准库与 ABI 基线（未破坏） | `tynel-stdlib/1`（8 模块，`86422ab9b387…`）、`tynel-runtime-abi/1`、`tynel-native-abi/1`（101 项绑定，`186024deebfe…`） |
| 宿主 Go（全程未修改） | `/usr/local/go/bin/go`：`go version go1.27.0 darwin/arm64` |
| 上游 `gc/main.go`（源码树与原隔离 SDK 全程未改） | `630003459bf6c39ee0c795be1de24d184ae27ddc432a923a4ae7ec86256ad05c` |

## 3. `overlay` 与 `source-bootstrap` 双模式对比实证

### 3.1 全源码自举实测（`./tools/toolchain/bootstrap`）

```zsh
# 从锁定 .work/toolchain/go1.27.3-src 与补丁集执行受控 src/make.bash 全源码自举。
./tools/toolchain/bootstrap
```

实测结果：

- 自举输出目录：`.work/toolchain/go1.27.3-bootstrap-darwin-arm64`（引导工具链 `go1.27.3` 锁定隔离 SDK，总耗时 **66,061 ms**）；
- 自举产出二进制摘要：`.work/bridge/compile` `05d4576ffaae…`，`.work/bridge/toolexec` `fa2914fdeb28…`（与 `overlay` 模式 `-trimpath` 构筑出的 `toolexec` 逐字节一致）；
- 戳记 `.work/bridge/stamp.json` 记录 `buildMode: "source-bootstrap"` 及 `upstream/`、`patched/` 双源摘要；`.work/toolchain/toolchain.json` 切换 `sdk` 指向自举树并将原官方隔离 SDK 保留为 `seed-sdk`；
- `./bin/tynel version`、`./bin/tynel toolchain` 与 `./bin/tynel dump toolchain` 均同步显示 `buildMode: "source-bootstrap"` 与自举树下的 `go` / `compile` / `link` / `asm` 路径。

### 3.2 双模式全量回归与产物对照表

| 验收项 | `overlay` 模式 | `source-bootstrap` 模式 | 对比结论 |
| --- | --- | --- | --- |
| Fork 内部包单测（`--test-fork`） | `cmd/compile/internal/tynel` 8/8 PASS | `cmd/compile/internal/tynel` 8/8 PASS | 完全一致 |
| 独立 NIR 后端回归（`./bridge/go/check`） | 26/26 PASS | 26/26 PASS | 完全一致 |
| 前端宿主检查（`./bridge/tsgo/check`） | 全部通过 | 全部通过 | 完全一致 |
| 全量 Go 测试（`./tools/test`） | 35/35 包 PASS | 35/35 包 PASS（使用自举 `go` 全量重跑） | 完全一致 |
| `examples/add.ts` | 输出 `42`（2,430,658 字节） | 输出 `42`（2,430,658 字节） | 输出逐字节一致，体积完全相同 |
| `examples/choices.ts` | 7 行输出（2,430,770 字节） | 7 行输出（2,430,770 字节） | 输出逐字节一致，体积完全相同 |
| `examples/collatz.ts` | 5 行输出（2,430,690 字节） | 5 行输出（2,430,690 字节） | 输出逐字节一致，体积完全相同 |
| `examples/quote/main.ts` | `90 / 10 / 100`（2,430,690 字节），`objdump` 显示 `discount.ts` / `shipping.ts` / `main.ts` | `90 / 10 / 100`（2,430,690 字节），`objdump` 显示 `main.ts:6` / `main.ts:7` 等真实行号 | 输出逐字节一致，体积完全相同，源码位置表一致 |
| `examples/stdlib/main.ts` | 6/6 行全部通过（2,658,082 字节） | 6/6 行全部通过（2,674,594 字节） | 6 行标准库输出逐字节一致 |
| 密封发行 `release.json` v3 与空格/中文搬移 | 15,695 文件（`buildMode: "overlay"`），搬移验证、`dump toolchain` 与双示例通过 | 15,704 文件（`buildMode: "source-bootstrap"`），搬移验证、`dump toolchain` 与双示例通过 | 双模式发行包搬移与校验全通 |
| macOS Seatbelt 独立运行（`./tools/independent-run`） | `status=passed`，3/3 探针（`preflight`/`source-read`/`node-read`）与 4/4 程序（`add`/`choices`/`collatz`/`quote`）全绿，动态库仅 `libSystem.B.dylib` 与 `libresolv.9.dylib` | `status=passed`，3/3 探针（`preflight`/`source-read`/`node-read`）与 4/4 程序全绿，动态库仅 `libSystem.B.dylib` 与 `libresolv.9.dylib` | 双模式独立运行与动态库白名单完全一致 |

## 4. 上游同步冲突演练与回滚实证

```zsh
# 1. 对锁定 go1.27.3-src 执行同步干跑。
./tools/toolchain/sync-check
./tools/toolchain/sync-check --json

# 2. 对模拟漂移的候选上游源码树执行同步检查（不改动仓库与锁定目录）。
./tools/toolchain/sync-check --upstream-src /tmp/tynel-s5-06/probes/drifted-go

# 3. 从 source-bootstrap 回滚回日常 overlay 模式。
./tools/toolchain/build-fork
./tools/build
./bin/tynel dump toolchain
```

实测结果：

| 演练场景 | 实测结果 | 退出状态 |
| --- | --- | --- |
| 默认 `./tools/toolchain/sync-check`（含 `--json`） | `status: "ok"`，锁定 `go1.27.3` 与候选 `go1.27.3` 一致，`0001-gc-tynel-inject` 通过 | `0` |
| 模拟漂移上游 `gc/main.go`（`--upstream-src`） | 明确失败并报 `fork.sync-conflict`，输出 `2 out of 2 hunks failed` 及包含 `tynel.Inject(typecheck.Target)` 的 `.rej` 冲突 hunk 明细 | `4` |
| 缺失目标文件的候选上游目录 | 明确失败并报 `fork.upstream-missing`，指出缺失 `src/cmd/compile/internal/gc/main.go` | `4` |
| 低于最低版本的引导工具链（`--bootstrap-goroot` 传入 `go1.23.9`） | 明确失败并报 `fork.bootstrap-invalid`（低于 `go1.24`） | `4` |
| 从 `source-bootstrap` 回滚至 `overlay`（`./tools/toolchain/build-fork`） | `toolchain.json` 自动从 `seed-sdk` 恢复 `.work/toolchain/go1.27.3-sdk-darwin-arm64` 并移除 `seed-sdk`；`.work/bridge/compile` 摘要回到 `0380a9689cdf…`（与自举前逐字节一致）；`./bin/tynel dump toolchain` 重新与 `internal/toolchain/testdata/toolchain.golden.json` 逐字节一致；`--test-fork` 8/8 通过 | `0` |

## 5. Stage 5 达成判定与明确限制

对照 [ROADMAP.md](../../ROADMAP.md) 阶段 5 完成标准，四项门禁均已达成实证：

1. **从锁定上游源码与补丁集自主构建工具链**：`./tools/toolchain/bootstrap` 经 `src/make.bash` 从锁定 `go1.27.3-src` 与 `toolchain/go/` 完整自举出 `go`/`compile`/`link`/`asm`/`runtime`，并在全部 35 个 Go 测试包、26 项 bridge 夹具、5 个示例、搬移发行包与 Seatbelt 独立运行中验证通过；
2. **零未声明宿主 Go 依赖**：`overlay` 与 `source-bootstrap` 均默认使用锁定隔离 SDK，受控环境剥离宿主 `GO*`/`CGO*`/`CC`/`CXX`/`GCFLAGS`，宿主 Go（`go1.27.0`）全程未被改动；
3. **Tynel 类型、NIR 与 Runtime 契约不暴露 Go 内部类型**：`compiler/backend` 保持纯标准库中立接口，`internal/build` 不直接构造 Go `-toolexec` 细节，`runtime/...` 独立可单测，所有 Go 内部 API 收敛于 `goir_adapter.go`，全部由 `internal/archtest` 自动化守卫；
4. **上游升级具备自动化回归与回滚路径**：`./tools/toolchain/sync-check`（含 `--upstream-src` 与 `--json`）、`./tools/clean-build --bootstrap` 与 [Go Fork 维护手册](../reference/toolchain-fork.md) 构成完整闭环并完成冲突与回滚演练。

明确不在 Stage 5 范围内的限制：

- 唯一已验证目标平台保持 `darwin/arm64`（`windows/amd64`、`linux/arm64`、`linux/amd64` 仍属后续阶段）；
- 保持零上游 `src/runtime`、`cmd/link`、`cmd/asm` 补丁，未引入第二个真实代码生成后端；
- S5.3 打通了机器码行号表与源码位置映射基础，交互式调试器、LSP、Formatter、Test Runner 与包管理器属于 Stage 6 规划；
- 发行清单 `release.json` v3 提供强一致性哈希清单以拦截篡改与不匹配，不包含密码学数字签名。
