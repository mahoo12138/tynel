# S5.2 任务清单：`cmd/compile/internal/tynel` 模块化与 Go API 隔离层

> 关联规格：[spec.md](./spec.md)

- [x] 1. 在 `toolchain/go/overlay/cmd/compile/internal/tynel/` 创建模块化后端文件：`goir_adapter.go`、`inject.go`、`nir.go`、`types.go`、`natives.go`、`collections.go`、`lower.go` 与单元测试 `tynel_test.go`
- [x] 2. 收敛 `toolchain/go/patches/0001-gc-tynel-inject.patch` 为在 `cmd/compile/internal/gc/main.go` 仅引入 `"cmd/compile/internal/tynel"` 与调用 `tynel.Inject(typecheck.Target)`；删除旧 `bridge/go/gc/tynel_bridge.go`
- [x] 3. 更新 `toolchain/go/patches/manifest.json`（7 个 overlay 文件与新补丁摘要）与 `tools/toolchain/go.lock.json`（同步 `patchSetSha256` 与补丁 SHA256）
- [x] 4. 在 `internal/toolchain/fork.go` 与 `tools/toolchain/fork/main.go` 新增 `TestForkPackages` / `--test-fork` 支持，并在 `./tools/test` 中接入执行
- [x] 5. 更新 `internal/archtest/arch_test.go` 新增 `TestForkTynelIsolatesGoCompilerInternals` 守卫；更新 `internal/release/release.go`、`internal/build/build_test.go`、`tools/release/main.go` 适配新 overlay 路径
- [x] 6. 全量串行回归与验证：运行 `gofmt`、`git diff --check`、`./tools/toolchain/prep`、`./tools/toolchain/build-fork --verify-patches`、`./tools/toolchain/build-fork`、`./tools/toolchain/build-fork --test-fork`、`./bridge/go/check`、`./tools/build && ./bridge/tsgo/check`、`./tools/test`、本地 `./tools/package` 打包与搬移验证，并记录 `docs/validation/s5-02-compile-internal-tynel.md` 与文档同步
