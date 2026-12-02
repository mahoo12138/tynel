# Stage 10 综合验收报告：多平台 Tier-1 验证与运行时/后端解耦

> 验收日期：2026-12-02
> 验收基线：宿主机 `darwin/arm64`（Go `go1.27.3`、Apple clang `21.0.0` `/usr/bin/cc`）
> 关联计划：[Stage 10 实施计划](../plans/stage-10.md)
> 关联规范：[Runtime ABI v2 规范](../reference/runtime-abi-v2.md)、[NIR Schema 6 契约规范](../reference/nir-spec-v6.md)

## 1. 验收结论

Stage 10（`S10.0`–`S10.5`）全部工作包均已完成并通过全仓回归验证：

1. **Runtime ABI v2 独立化（`S10.1`，`ffcd44c`）**：在完整保留 `tynel-runtime-abi/1` 向后兼容的基础上，落地 `compiler/abi/v2.go`（契约 `tynel-runtime-abi/2`），以语言与后端中立方式规范对象头（`TynelObjectHeader`）、UTF-16 字符串（`TynelString`）、动态切片（`TynelSlice`）、闭包（`TynelClosure`）、错误对象（`TynelError`）、Promise 句柄（`TynelPromise`）、退出码（`0..8`）与显式分配器/GC 边界，支持确定性导出标准 C99 头文件（`abi.EmitCHeader()`），且经 `compiler/abi/v2_test.go` 校验无任何 Go 内部类型名泄漏。
2. **多后端注册与窄接口路由（`S10.2`，`389c776` / `ef10bc7`）**：在 `compiler/backend/registry.go` 建立后端注册表与中立能力描述符（`Capabilities`），在 `internal/build/build.go` 接入 `Options.BackendName` 与 `TYNEL_BACKEND` 路由，并按后端能力动态写入构建记录的 `RuntimeABI` 版本。
3. **零 Go 原生 C99 后端原型与双后端差分（`S10.3`，`dbf3481`）**：实现 `internal/backend/c99`，直接消费冻结的 NIR Schema 6 快照生成标准 C99 源码并经系统原生 `cc -std=c99 -O2 -lm` 链接为独立原生可执行文件。经 `nm` 符号检查确认产物**不含 `runtime.main`、`runtime.gcBgMarkWorker` 等任何 Go Runtime 符号**；经 `TestS103DifferentialGoForkVsC99Backend` 验证，真实 TypeScript 程序（算术/IEEE 754 `-0`/递归与对象/数组/UTF-16 字符串/联合）在 `gofork` 与 `c99` 双后端下的运行输出逐字节一致。
4. **五目标二进制构建与 Tier-1 多端验证流水线（`S10.4`，`3da8fd0`）**：新增 `tests/native/cross_target_test.go`、`tools/verify-targets` 与 `.github/workflows/tier1-matrix.yml`，完成五目标 `CGO_ENABLED=0` 运行时交叉构建与真实 Tynel 程序二进制头校验（Mach-O / ELF / PE），并为 Linux 与 Windows 实机 Runner 提供了开箱即用的 Tier-1 自动化矩阵流水线。

## 2. 平台验证矩阵（如实记录）

本机为 `darwin/arm64`（未安装 Docker/Podman/QEMU），因此严格区分“本机实机执行通过”与“本机交叉构建 + 二进制格式头校验通过、待 CI Runner 实机执行”：

| 目标平台 | `CGO_ENABLED=0` Runtime 编译 | 真实 Tynel 程序交叉构建 | 二进制格式头与架构校验 | 本机实机执行 | Tier 状态 |
| --- | --- | --- | --- | --- | --- |
| `darwin/arm64` | PASS | PASS | PASS（Mach-O `CpuArm64`） | PASS（`gofork` + `c99` 零 Go 原生二进制） | **Tier 1（已实机验证）** |
| `darwin/amd64` | PASS | PASS | PASS（Mach-O `CpuAmd64`） | 未在本机执行（需 x86_64 macOS Runner） | 交叉构建已验证（CI 矩阵已就绪） |
| `linux/amd64` | PASS | PASS | PASS（ELF `EM_X86_64`） | 未在本机执行（需 `ubuntu-latest` Runner） | 交叉构建已验证（CI 矩阵已就绪） |
| `linux/arm64` | PASS | PASS | PASS（ELF `EM_AARCH64`） | 未在本机执行（需 `ubuntu-24.04-arm` Runner） | 交叉构建已验证（CI 矩阵已就绪） |
| `windows/amd64` | PASS | PASS | PASS（PE `IMAGE_FILE_MACHINE_AMD64`） | 未在本机执行（需 `windows-latest` Runner） | 交叉构建已验证（CI 矩阵已就绪） |

## 3. 全仓回归与红线审计

验收执行命令与结果（均在提交 `3da8fd0` 之上运行）：

- `./tools/verify-targets`：PASS（5 目标 `./runtime/...` 交叉编译、`TestS104FiveTargetCrossBuildAndBinaryHeaders` 5/5、`TestC99BackendBuildsZeroGoNativeBinary`、`TestS103DifferentialGoForkVsC99Backend` 2/2）。
- `./tools/build`：PASS（生成 `/Users/mahoo/Projects/tynel/bin/tynel`）。
- `go test -count=1 ./compiler/... ./internal/... ./tests/native ./tests/bootstrap`：PASS（`./compiler/...` 20/20、`./internal/...` 12/12 含 `archtest` 与 `backend/c99`、`./tests/native`、`./tests/bootstrap` 全绿）。
- `./bridge/tsgo/check`：PASS（`全部通过`，确认 `typescript-go` 前端隔离边界、`SyntaxOnly` 脱钩路径、能力拒绝与原生输出全量通过）。

架构红线复核：

- 零业务 `.go` 源码生成、零内置 JS 引擎、`typescript-go` 仅隔离于 `bridge/tsgo`；
- 零上游 Go `src/runtime`、`cmd/link`、`cmd/asm` 补丁；
- 100% 向后兼容 `tynel-runtime-abi/1`、`tynel-stdlib/1`、`tynel-native-abi/1` 与 `tynel-nir/6-frozen`。
