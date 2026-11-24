# S5.4 实施规格：Tynel Runtime 适配层与模块化原生支持

> 状态：已实现并验证（2026-11-24）
> 关联：[Stage 5 计划](../../plans/stage-5.md)、[ADR 0004](../../decisions/0004-go-toolchain-fork-boundary.md)、[任务清单](./tasks.md)、[S5.4 验收记录](../../validation/s5-04-runtime-adapter.md)、[Runtime 适配契约](../../reference/runtime-adapter.md)、[Runtime ABI v1](../../reference/runtime-abi.md)、[bridge 说明](../../reference/bridge.md)

## 1. 背景与目标

截至 S5.3，`bridge/go/support/support.go` 已累计 1,594 行、133 个函数，全部放在带 `//go:build tynelapp` 标签的单一 `package main` 文件中：

- 核心值表示与运行时边界（`tynelString`、`tynelDataError`、边界检查、标签检查、数字格式化与受限打印）与 8 个 `@tynel/*` 标准库原生实现混杂在同一文件中；
- 由于文件属于 `package main` 且带有 `tynelapp` 标签，无法直接运行 `go test`，只能通过整条端到端编译链路间接测试；
- 缺少针对 Go Runtime 边界（`GOGC=1`、深递归栈增长、数据错误退出 `6` 与非预期 Go 运行时故障的隔离、`CGO_ENABLED=0` Mach-O 动态库白名单、二进制体积基线对比与零非必要 `src/runtime` 补丁）的系统化契约文档与回归测试。

S5.4 在不修改任何 Runtime ABI v1 物理布局、Native ABI v1 绑定签名（101 项）或上游 Go `src/runtime` 源码的前提下，完成 Runtime 分层与边界加固：

1. **核心运行时适配包 `runtime/tynelrt`**：提供可直接 `go test` 的 `String`（保持 `{ data *uint16; length int32 }` GC 可见布局）、UTF-16 编解码与切片助手、binary64 格式化与受限输出、`ExitData = 6`、`DataError`（默认写标准错误并调用 `os.Exit(6)`，绝不打印 Go panic 栈）、数组/集合/联合边界检查以及仅用于包内单测的 `CatchDataError` 与 `WithStreamsForTest` 钩子；
2. **8 个按能力域划分的原生支持包**：拆分出 `runtime/math`（`rtmath`）、`runtime/text`（`rttext`）、`runtime/io`（`rtio`）、`runtime/process`（`rtprocess`）、`runtime/collections`（`rtcollections`）、`runtime/path`（`rtpath`）、`runtime/fs`（`rtfs`）与 `runtime/time`（`rttime`），各自配备独立 Go 单元测试并接入 `./tools/test`；
3. **极薄 `bridge/go/support/support.go` 入口**：保留 `//go:build tynelapp` 的 `package main`，通过 `type tynelString = tynelrt.String` 类型别名与 1 行转发函数暴露全部 `tynel*` 符号，不改变 `cmd/compile/internal/tynel` 的符号查找契约；
4. **构建身份、发行打包与架构守卫联动**：
   - `internal/build` 将 `bridge/go/support` 与 `runtime`（排除 `*_test.go`）合并计入 `SupportSHA256` 并在发布前复核，确保修改任一 `runtime/` 生产源码均刷新产物输入身份与 build tag，而修改单测文件不扰动产物哈希；
   - `tools/release` 将 `runtime/` 下全部非测试源码复制到发行目录，`internal/release.RequiredFiles` 强制登记 `runtime/tynelrt` 核心文件；
   - `internal/archtest` 新增 `TestRuntimePackagesStayIsolated`（禁止 `runtime/...` 导入 `compiler/...`、`internal/...`、`cmd/...`、`typescript-go` 或 Go 编译器内部包）与 `TestNoUpstreamRuntimePatches`（守住 ADR 0004 的零非必要 `src/runtime` 补丁约束）；
5. **Runtime 适配契约文档与边界回归**：新增 `docs/reference/runtime-adapter.md` 固化三层错误边界、GC/栈/信号/动态库契约与二进制基线对比；在 `tests/native` 与 `bridge/go/check` 补齐 `GOGC=1`、深递归栈增长、数据错误退出 `6` 无 panic 栈泄漏、非预期栈溢出与退出 `6` 隔离、Mach-O 动态库白名单以及缺支持绑定编译期报错的负向测试。

## 2. 包布局与依赖方向

```text
bridge/go/support (package main, //go:build tynelapp)
  ├── type tynelString = tynelrt.String
  └── 1 行转发函数 tynel* -> runtime/*
        │
        ├── runtime/math        (package rtmath)        ── 仅依赖 Go stdlib
        ├── runtime/text        (package rttext)        ── 依赖 runtime/tynelrt + Go stdlib
        ├── runtime/io          (package rtio)          ── 依赖 runtime/tynelrt + Go stdlib
        ├── runtime/process     (package rtprocess)     ── 依赖 runtime/tynelrt + Go stdlib
        ├── runtime/collections (package rtcollections) ── 依赖 runtime/tynelrt + Go stdlib
        ├── runtime/path        (package rtpath)        ── 依赖 runtime/tynelrt + Go stdlib
        ├── runtime/fs          (package rtfs)          ── 依赖 runtime/tynelrt + Go stdlib
        ├── runtime/time        (package rttime)        ── 依赖 runtime/tynelrt + Go stdlib
        └── runtime/tynelrt     (package tynelrt)       ── 仅依赖 Go stdlib（零外部/编译器依赖）
```

依赖不变量（由 `internal/archtest` 强制检查）：

- `runtime/...` 任意包均不得导入 `compiler/...`、`internal/...`、`cmd/...`、`tools/...`、`github.com/microsoft/typescript-go` 或 `cmd/compile/internal/*`；
- `runtime/tynelrt` 不得反向依赖任何 `runtime/<domain>` 子包；
- `toolchain/go/patches/manifest.json` 不得包含 `subsystem == "runtime"` 的未立 ADR 补丁。

## 3. 三层运行时错误与隔离边界

| 类别 | 触发来源 | 进程退出状态 | 标准错误输出契约 |
| --- | --- | ---: | --- |
| **受控运行时数据错误** | 数组越界/非整数索引、联合标签不符、`text.repeat` 非法次数、`process.argAt`/`exit` 非法参数、`collections` 非法容量/索引/空弹出、`time.sleepMs` 非法值 | 严格 `6`（`tynelrt.ExitData`） | 单行 `tynel: 数据错误：<原因>\n`，不含 `panic:` 或 `goroutine ` 栈追踪 |
| **显式失败结果值** | `@tynel/fs`（`ENOENT`/`EISDIR`/`EINVAL`/`EFBIG` 等）、`@tynel/time` 历法/ISO 解析与越界 | 不终止进程（由程序继续执行） | 无强制输出；返回 `ok: false` 与非空安全零值结构体 |
| **非预期运行时故障** | 无限递归栈溢出、OOM 或编译器缺陷导致的底层运行时致命错误 | 非 `0` 且非 `6`（Go runtime 默认退出 `2`） | 保留 Go runtime 诊断信息，不吞没为 `0`，也不伪装成数据错误 `6` |

## 4. 明确不在本切片

- 不修改上游 Go `src/runtime`、`cmd/link` 或 `cmd/asm`；
- 不改变 Runtime ABI v1 值布局或 Native ABI v1 的 101 项绑定签名；
- 不升级 `release.json` 至 schema v3、不提取 `compiler/backend` 接口或替换 `/bin/sh` `toolexec`（留给 S5.5）；
- 不执行 `make.bash` 全源码自举（留给 S5.6）。

## 5. 验收标准

- **正向验收**：
  - `go test -p 1 -count=1 ./runtime/...`（全部 9 个包）单元测试全绿，并纳入 `./tools/test`（33 个 Go 测试包 + Fork 内部包单测）；
  - `./bridge/go/check`、`./bridge/tsgo/check`、全部 8 个 `@tynel/*` 模块与 101 项 Native ABI 绑定回归一致；
  - `tests/native` 新增的 Runtime 边界回归全部通过：`GOGC=1` 复合分配压力测试、深递归栈增长（`sum(20000)`）、数据错误退出 `6` 且无 Go panic 栈泄漏、无限递归栈溢出以非 `6` 退出且与数据错误清晰区分、Mach-O `otool -L` 仅依赖白名单动态库；
  - 记录重构前后 `examples/add.ts` 与 `examples/stdlib/main.ts` 二进制体积基线对比；
  - `./tools/package` 组装本地发行包并搬移至含空格和中文路径后，校验清单并编译运行 `examples/add.ts` 与 `examples/stdlib/main.ts` 全通过。
- **负向验收**：
  - 缺少任一必需支持函数（含标准库原生绑定如 `tynelMathAbs`）在编译期明确报 `缺少固定支持声明` 拒绝；
  - 修改 `runtime/` 下任一非测试源文件会改变 `build.Identity.Toolchain.SupportSHA256` 与 `ArtifactSHA256`，而修改 `*_test.go` 不会；在搬移后的密封发行包内篡改 `runtime/tynelrt/error.go` 立即按 `release.mismatch`（退出 `4`）拒绝；
  - `internal/archtest` 守住 `TestRuntimePackagesStayIsolated` 与 `TestNoUpstreamRuntimePatches`。
