# S5.4 验收：Tynel Runtime 适配层与模块化原生支持

> 验证日期：2026-11-24（本地实际运行时间，不是 Git 提交时间）
> 目标：darwin/arm64
> 状态：已实现并验证
> 关联：[Stage 5 计划](../plans/stage-5.md)、[ADR 0004](../decisions/0004-go-toolchain-fork-boundary.md)、[S5.4 实施规格](../specs/s5-04-runtime-adapter/spec.md)、[S5.4 任务清单](../specs/s5-04-runtime-adapter/tasks.md)、[Runtime 适配契约](../reference/runtime-adapter.md)、[编译器发行目录](../reference/release.md)

## 1. 交付范围

- **核心适配包 `runtime/tynelrt`**：拆分为 [string.go](../../runtime/tynelrt/string.go)（154 行）、[format.go](../../runtime/tynelrt/format.go)（71 行）、[error.go](../../runtime/tynelrt/error.go)（118 行）与单元测试 [tynelrt_test.go](../../runtime/tynelrt/tynelrt_test.go)（121 行），保持 Runtime ABI v1 的 `String { data *uint16; length int32 }` 布局，固定 `ExitData = 6` 与无 panic 栈泄漏的 `DataError` 边界，提供仅用于单测的 `CatchDataError`（原样透传普通 Go panic）与 `WithStreamsForTest`。
- **8 个按能力域划分的原生支持包**：[runtime/math](../../runtime/math/math.go)（72 行 + 63 行单测）、[runtime/text](../../runtime/text/text.go)（283 行 + 86 行单测）、[runtime/io](../../runtime/io/io.go)（9 行 + 24 行单测）、[runtime/process](../../runtime/process/process.go)（42 行 + 49 行单测）、[runtime/collections](../../runtime/collections/collections.go)（70 行 + 48 行单测）、[runtime/path](../../runtime/path/path.go)（371 行 + 53 行单测）、[runtime/fs](../../runtime/fs/fs.go)（277 行 + 77 行单测）与 [runtime/time](../../runtime/time/time.go)（252 行 + 62 行单测），全部可直接执行 `go test ./runtime/...`。
- **极薄 `bridge/go/support/support.go`**：由原先 1,594 行收敛至 [support.go](../../bridge/go/support/support.go)（211 行），通过 `type tynelString = tynelrt.String` 与 103 条单行转发函数暴露全部 `tynel*` 符号，不修改 `cmd/compile/internal/tynel` 或上游 Go `src/runtime`。
- **构建身份、发行与架构守卫联动**：更新 [build.go](../../internal/build/build.go) 与 [identity.go](../../internal/build/identity.go) 使 `SupportSHA256` 同时哈希 `bridge/go/support` 与 `runtime/` 下全部非测试源码（跳过 `*_test.go`）；更新 [release.go](../../internal/release/release.go) 与 [tools/release/main.go](../../tools/release/main.go) 将 `runtime/` 下全部 11 个非测试文件随包分发并登记必需文件；在 [tools/test](../../tools/test) 纳入 `./runtime/...`；在 [arch_test.go](../../internal/archtest/arch_test.go) 新增 `TestRuntimePackagesStayIsolated` 与 `TestNoUpstreamRuntimePatches`；编写 [runtime-adapter.md](../reference/runtime-adapter.md)。

## 2. 二进制体积与动态库基线对比

```zsh
# 在 darwin/arm64（CGO_ENABLED=0）上测量拆分前后示例产物体积与动态库依赖。
./bin/tynel build examples/add.ts -o .work/validation/s5-04/add
./bin/tynel build --root examples/stdlib main.ts -o .work/validation/s5-04/stdlib
ls -l .work/validation/s5-04/add .work/validation/s5-04/stdlib
otool -L .work/validation/s5-04/add .work/validation/s5-04/stdlib
```

实测结果（2026-11-24）：

| 示例程序 | S5.4 拆分前 | S5.4 拆分后 | 差异 | Mach-O 动态库（`otool -L`） |
| --- | ---: | ---: | ---: | --- |
| `examples/add.ts` | `2,430,146` 字节 | `2,430,658` 字节 | `+512` 字节（`+0.02%`） | `/usr/lib/libSystem.B.dylib`、`/usr/lib/libresolv.9.dylib` |
| `examples/stdlib/main.ts` | `2,655,490` 字节 | `2,658,082` 字节 | `+2,592` 字节（`+0.10%`） | `/usr/lib/libSystem.B.dylib`、`/usr/lib/libresolv.9.dylib` |

## 3. Runtime 边界回归与全量验证

```zsh
# 格式检查与空白检查。
gofmt -l runtime bridge/go/support internal/build internal/release internal/archtest tools/release tests/native cmd/tynel
git diff --check

# 26 项独立 NIR bridge 检查（含 #26 移除 tynelMathAbs 负向验证）、前端适配检查与 33 个 Go 测试包。
./bridge/go/check
./tools/build && ./tools/toolchain/prep --frontend-only && ./bridge/tsgo/check
./tools/test

# 本地发行包组装、空格/中文路径搬移校验与 runtime 篡改探针。
./tools/package --out .work/validation/s5-04/release-pkg
cp -R .work/validation/s5-04/release-pkg ".work/validation/s5-04/搬移 后的发行包"
./tools/package --verify ".work/validation/s5-04/搬移 后的发行包"
```

实际结果：

- `gofmt -l` 与 `git diff --check` 无输出；宿主 Go 维持 `/usr/local/go/bin/go`（`go version go1.27.0 darwin/arm64`）未改动；
- `./bridge/go/check` 全部 `26` 项通过，新增 #26 确认移除 `tynelMathAbs` 后编译期明确报 `缺少固定支持声明 tynelMathAbs` 拒绝；
- `./bridge/tsgo/check` 全部通过；
- `./tools/test` 自动串行通过 `cmd/compile/internal/tynel` 全部 `8` 项内部包单测与全部 `33` 个 Go 测试包（原 24 个包 + 新增 9 个 `runtime/...` 包）：
  - [native_test.go](../../tests/native/native_test.go) 新增的 `TestRuntimeBoundaries` 通过全部 5 项边界验证：`GOGC=1` 下 400 轮对象/数组/字符串/`List<string>`（`push`/`pop`/`clear`）/可空联合复合分配输出 `3600`；深递归 `sum(20000)` 正常栈扩容输出 `2.0001e+08`；数组越界与联合标签不符严格以退出状态 `6` 终止且标准错误包含 `tynel: 数据错误：`、不含 `panic:` 或 `goroutine `；无限递归栈溢出以非 `0` 且非 `6` 终止并含 `stack overflow`、不伪装成数据错误；`otool -L` 仅依赖白名单系统动态库；
  - [identity_test.go](../../internal/build/identity_test.go) 的 `TestIdentityCoversToolchainContents` 确认修改 `runtime/tynelrt/string.go` 会改变 `SupportSHA256` 与 `ArtifactSHA256`，而新增 `runtime/tynelrt/tynelrt_test.go` 不改变 `ArtifactSHA256`；
  - [arch_test.go](../../internal/archtest/arch_test.go) 的 `TestRuntimePackagesStayIsolated` 与 `TestNoUpstreamRuntimePatches` 均通过（零 `src/runtime` 补丁）；
- `./tools/package` 组装 `15,695` 个文件的发行目录（含全部 11 个 `runtime/` 生产源码文件，不含任何 `*_test.go`），搬移至 `.work/validation/s5-04/搬移 后的发行包` 后 `--verify` 通过，包内 `./bin/tynel build examples/add.ts`（`42`）与 `./bin/tynel run examples/stdlib/main.ts`（6 行全通过）运行成功；篡改搬移目录内 `runtime/tynelrt/error.go` 后 `./bin/tynel build` 立即以退出码 `4`（`release.mismatch`）拒绝。

## 4. 边界与后续

- 上游 Go `src/runtime`、`cmd/link` 与 `cmd/asm` 仍保持零补丁；
- `compiler/backend` 接口抽象、编译型 Go 工具包装器（替代 `/bin/sh` `bridge/go/toolexec`）、`tynel dump toolchain` 与 `release.json` v3 属于 S5.5；
- `make.bash` 全源码自举（`source-bootstrap`）与上游同步演练属于 S5.6。
