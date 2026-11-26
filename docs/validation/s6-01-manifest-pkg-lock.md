# S6.1 验收记录：项目清单、包管理与锁文件供应链校验

> 实际验证时间：2026-11-26（Asia/Shanghai）
> 关联规格：[S6.1 实施规格](../specs/s6-01-manifest-pkg-lock/spec.md) · [任务清单](../specs/s6-01-manifest-pkg-lock/tasks.md) · [Stage 6 实施计划](../plans/stage-6.md) · [ADR 0005](../decisions/0005-developer-tooling-and-package-boundary.md)

## 1. 验证环境与代码身份

- 宿主机：`darwin/arm64`（macOS，Apple Silicon）
- 工具链：隔离 Go SDK `go version go1.27.3 darwin/arm64`，`tynel-toolchain/1`（`overlay` 模式），前端 `microsoft/typescript-go` `typescript/v7.0.2`（提交 `2bd066d8…`）
- 基线提交：`a2c7ef9`（S6.0 基线，含本次 S6.1 工作区全部改动）

## 2. 关键实现摘要

1. 新增独立零后端依赖包 `compiler/manifest`（`semver.go`、`manifest.go`、`lock.go`、`archive.go`、`resolve.go`、`workspace.go`、`manifest_test.go`）：
   - 实现 `tynel.json`（schema v1）与 `tynel.lock`（schema v1）严格解码、包名与保留域 `@tynel` 校验、语义化版本约束（`*`、`=`、`^`、`~`、`>=`、`>`、`<=`、`<`）、包级依赖环与版本/内容冲突拒绝；
   - 实现安全 `.tar.gz` 归档解包（拒绝绝对路径、`..` 穿越、符号链接/硬链接、重复条目与大小超限，支持单顶层目录自动剥离）与 `.work/pkg/<archiveSha256>/` 内容寻址缓存；
   - 实现包感知 `Workspace`（满足 `compiler/project.Resolver`），保留每包独立 `*project.Root` 安全边界、强制显式 `exports` 封装并拒绝幽灵依赖及 `node:*` / `node_modules` / `package.json` 误用。
2. 扩展 `bridge/tsgo/_adapter/adapter.go`（`Options.Paths`）、`bridge/tsgo/consumer/main.go`（`-paths`）与 `internal/host/host.go`（`*WithPaths`），使前端 `typescript-go` 与 `compiler/graph.Load` 共享同一份包导出映射，并由 `internal/archtest` 继续守卫 `typescript-go` 零外泄与 `compiler/manifest` 单向分层依赖。
3. 将 `internal/build` 的 `build.Identity` 升级至 schema v4：新增可选 `LockSHA256` 字段与不落盘的 `File.DiskPath` 字段，在构建前复核外部本地包与归档缓存内容；跨包工作区降低采用规范逻辑路径（`src/main.ts`、`pkg/<name>@<version>/<rel>.ts`），确保整体搬移至含中文与空格的目录后构建身份哈希与原生 Mach-O 产物逐字节一致。
4. 新增 `cmd/tynel/pkg.go` 实现 `tynel init` 与 `tynel pkg lock|verify|list|cache`，并在 `cmd/tynel/source.go`、`main.go`、`help.go` 中接入 `tynel.json` 自动根发现与默认入口。

## 3. 执行命令与实测结果

```zsh
# 同步更新后的 tsgo 适配包至 .work/frontend/typescript-go
./tools/toolchain/prep --frontend-only

# 运行 Fork 内部包单测与全量 Go 测试（含新增 compiler/manifest 与 cmd/tynel/pkg_test.go）
./tools/test

# 运行 26 项独立 Go 桥接与后端回归
./bridge/go/check

# 运行 TypeScript 前端适配与全链路回归
./bridge/tsgo/check

# 构建最新 tynel 命令行二进制
./tools/build
```

实测结果：

| 检查项 | 实际结果 | 备注 |
| --- | --- | --- |
| `./tools/toolchain/prep --frontend-only` | PASS（退出 `0`） | 复用锁定前端并同步 `tyneladapter` 副本 |
| Fork 内部包单测（`cmd/compile/internal/tynel`） | PASS（8/8） | 无回归 |
| 全量 Go 测试（`./tools/test`） | PASS（36/36 个包） | 含 `compiler/manifest`、`internal/archtest`、`internal/build`、`cmd/tynel`、`tests/native`、`tests/source` |
| `./bridge/go/check` | PASS（26/26） | 含 `Pos` 映射与原生绑定回归 |
| `./bridge/tsgo/check` | PASS（全部通过） | 前端源身份、适配包单测、消费者单测与全链路检查全绿 |
| `./tools/build` | PASS（退出 `0`） | 生成 `bin/tynel` |

### 实机 CLI 端到端烟测

```zsh
# 在 .work/validation/s6-01-smoke 初始化最小项目，并在子目录直接运行 check、run 与 pkg 命令
SMOKE=.work/validation/s6-01-smoke
rm -rf "$SMOKE" && mkdir -p "$SMOKE"
./bin/tynel init "$SMOKE/hello-pkg"
(
  cd "$SMOKE/hello-pkg"
  /Users/mahoo/Projects/tynel/bin/tynel check
  /Users/mahoo/Projects/tynel/bin/tynel run
  /Users/mahoo/Projects/tynel/bin/tynel pkg lock
  /Users/mahoo/Projects/tynel/bin/tynel pkg verify
  /Users/mahoo/Projects/tynel/bin/tynel pkg list
)
rm -rf "$SMOKE"
```

实测输出：

```text
已初始化 Tynel 项目 hello-pkg（/Users/mahoo/Projects/tynel/.work/validation/s6-01-smoke/hello-pkg）
  清单  tynel.json
  入口  src/main.ts
ok: /Users/mahoo/Projects/tynel/.work/validation/s6-01-smoke/hello-pkg/src/main.ts（1 个函数，NIR 已验证）
Hello from hello-pkg!
已写入 tynel.lock（0 个依赖包，SHA256 ce2c7a9ec13c）
ok: tynel.lock 校验通过（0 个依赖包，SHA256 ce2c7a9ec13c）
hello-pkg@0.1.0（0 个已锁定依赖）
```

## 4. 覆盖的正向与负向矩阵

- **正向覆盖**：`tynel init` 开箱即用；主包 → 本地 `path` 包（含主导出 `.` 与子路径导出 `./extra`）→ 归档 `archive` 包（含单顶层目录打包与 `.work/pkg/` 内容缓存）；整体搬移至 `中文 搬移 目录` 后离线 `pkg verify`、`build` 的 `build.Identity` v4 哈希与原生 Mach-O 产物 SHA-256 逐字节一致；项目子目录省略 `--root` 与入口自动向上定位 `tynel.json`；`pkg cache list|verify|prune`。
- **负向覆盖**：未锁定依赖项目报 `lock.missing`（退出 `4`）；篡改本地依赖或归档分别报 `lock.mismatch` / `lock.archive-mismatch`（退出 `4`）；幽灵依赖（直接导入间接依赖）报 `project.bare-module`（退出 `1`）；未导出子路径报 `pkg.unknown-export`（退出 `1`）；`node:fs` 导入、`node_modules` 依赖路径与仅含 `package.json` 目录报 `pkg.npm-unsupported`（退出 `3`）；保留域 `@tynel/*` 包名报 `manifest.reserved-scope`；包依赖环报 `pkg.cycle`；版本不匹配报 `pkg.version-mismatch`；恶意 tar 路径穿越与符号链接报 `pkg.archive-unsafe`；重复 `tynel init` 拒绝覆写（退出 `4`）；构建前外部依赖磁盘篡改被 `build.file-changed` 拦截。

## 5. 未覆盖项与后续衔接

- 本切片只支持本地 `path` 与归档 `archive` 依赖，不涉及在线远程注册表与签名信任链；
- 下一工作包 **S6.2（`tynel fmt`）** 将基于本项目清单与源码规范实现确定性 TypeScript 子集代码格式化器。
