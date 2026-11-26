# S6.1 实施规格：项目清单、包管理与锁文件供应链校验

> 状态：已实现并验证（2026-11-26）
> 关联：[Stage 6 计划](../../plans/stage-6.md)、[ADR 0005](../../decisions/0005-developer-tooling-and-package-boundary.md)、[任务清单](./tasks.md)、[S6.1 验收记录](../../validation/s6-01-manifest-pkg-lock.md)、[项目路径参考](../../reference/project-paths.md)、[构建身份参考](../../reference/build-identity.md)

## 1. 背景与目标

截至 Stage 5 收口（`1274c89`），`compiler/project` 仅支持项目根内显式相对 `.ts` 导入，所有非 `@tynel/*` 的裸模块名一律按 `project.bare-module` 拒绝；项目没有统一的清单文件、版本约束、依赖锁文件或内容寻址缓存。

S6.1 作为 Stage 6 第一刀，在不改变现有单文件与 `--root` 工作流、不破坏 NIR schema 3 语义、不引入 `package.json` / `node_modules` / npm 兼容的前提下，建立 Tynel 原生项目清单与离线可验包管理体系：

1. 建立独立无后端依赖的 `compiler/manifest` 包，定义并严格校验 `tynel.json`（schema v1）、`tynel.lock`（schema v1）、语义化版本（semver）约束、安全 `.tar.gz` 归档解包与 `.work/pkg/` 内容寻址缓存，以及包树确定性摘要；
2. 在 `compiler/manifest` 实现包感知 `Workspace`（满足 `compiler/project.Resolver`），支持显式相对 `.ts`、`@tynel/*` 以及 `tynel.json` 声明的 `path` / `archive` 依赖（含显式 `exports` 封装、禁止幽灵依赖、包级依赖环与版本冲突检测），并通过 `bridge/tsgo/_adapter` + `bridge/tsgo/consumer` 的路径映射参数（`-paths`）使前端类型检查与依赖图路径解析保持单一共识；
3. 将 `build.Identity` 升级至 schema v4，纳入可选 `lockSha256` 与外部包规范逻辑路径（`pkg/<name>@<version>/<rel>.ts`，真实磁盘路径不进入身份与 JSON），保证跨包项目离线及目录搬移后构建身份确定可复现；
4. 新增用户命令 `tynel init`（初始化可直接 `check`/`build`/`run` 的最小项目）与 `tynel pkg lock|verify|list|cache`，并在 `check`、`build`、`run`、`dump` 中支持 `tynel.json` 自动根发现与默认入口；
5. 扩展 `internal/archtest` 守卫 `compiler/manifest` 的分层单向依赖方向。

## 2. 清单与锁文件契约

### 2.1 `tynel.json`（`schemaVersion: 1`）

```json
{
  "schemaVersion": 1,
  "name": "demo-app",
  "version": "0.1.0",
  "entry": "src/main.ts",
  "exports": {
    ".": "src/lib.ts",
    "./extra": "src/extra.ts"
  },
  "dependencies": {
    "@acme/math": {
      "version": "^1.0.0",
      "path": "../acme-math"
    },
    "util": {
      "version": ">=0.1.0 <1.0.0",
      "archive": "vendor/util-0.2.0.tar.gz",
      "sha256": "<可选 64 位小写十六进制>"
    }
  }
}
```

校验不变量（严格 JSON `DisallowUnknownFields` + EOF 尾随检查）：

- `schemaVersion` 必须为 `1`（否则按 `manifest.unsupported-schema` 退出 `1`）；
- `name` 必须匹配 `^[a-z][a-z0-9-]*$` 或 `^@[a-z][a-z0-9-]*/[a-z][a-z0-9-]*$`，长度不超过 64；禁止使用保留作用域 `@tynel`（`manifest.reserved-scope`，退出 `1`）；
- `version` 必须为严格三段语义化版本 `MAJOR.MINOR.PATCH`（非负十进制整数、无前导零，否则 `manifest.bad-version`）；
- `entry`（可选）若非空必须为包根内规范相对正斜杠 `.ts` 路径（禁止绝对路径、`..` 与反斜杠）；
- `exports`（可选）的键只能为 `.` 或 `./<subpath>`（无 `..`、无反斜杠、无尾随 `/`），值必须为包根内规范相对 `.ts` 路径；若被作为依赖导入且未显式写 `exports`，则仅在存在 `entry` 时默认暴露 `.` → `entry`，否则无任何可导入导出；
- `dependencies` 每项键必须为合法包名（且不得为自身或 `@tynel/*`）：
  - `version` 必填，支持空格分隔的与条件比较器：`1.2.3`、`=1.2.3`、`^1.2.0`、`~1.2.0`、`>=1.0.0`、`>1.0.0`、`<=2.0.0`、`<2.0.0`、`*`；
  - `path` 与 `archive` 必须且只能二选一，且均须为相对声明目录的正斜杠路径（禁止绝对路径与反斜杠）；
  - 禁止路径包含 `node_modules` 段（按能力限制 `pkg.npm-unsupported` 退出 `3`）；
  - `sha256` 仅可用于 `archive`，若给出必须为 64 位小写十六进制；
- 当目录中存在 `package.json` 但不存在 `tynel.json` 时，`tynel pkg` 明确报 `pkg.npm-unsupported`（退出 `3`），不静默读取 `package.json`。

### 2.2 `tynel.lock`（`schemaVersion: 1`）

```json
{
  "schemaVersion": 1,
  "root": {
    "name": "demo-app",
    "version": "0.1.0",
    "manifestSha256": "<64-hex>"
  },
  "packages": [
    {
      "name": "@acme/math",
      "version": "1.2.0",
      "sourceType": "path",
      "source": "../acme-math",
      "treeSha256": "<64-hex>",
      "exports": {
        ".": "src/index.ts"
      },
      "dependencies": {
        "util": "0.2.0"
      }
    }
  ]
}
```

解析与校验规则：

- `packages` 严格按 `(name, version)` 字典序排序，输出带缩进规范 JSON 与尾部换行，重复执行 `tynel pkg lock` 产生逐字节相同结果；
- **单一版本原则与冲突拒绝**：同一工作区内同名包只能解析为单一版本与一致源内容；若不同依赖声明的约束不兼容或内容摘要冲突，分别报 `pkg.version-conflict` / `pkg.source-conflict`（退出 `1`）；
- **包级环检测**：对包依赖图执行 DFS，发现依赖环报 `pkg.cycle`（退出 `1`）；
- **确定性包树摘要 `treeSha256`**：遍历包内全部普通文件（跳过 `.git/`、`.work/`、`out/`、`bin/`），按排序后的相对正斜杠路径与文件 SHA-256 逐行拼接计算 SHA-256；
- **安全 `.tar.gz` 归档与内容寻址缓存 `.work/pkg/<archiveSha256>/`**：
  - 解包拒绝绝对路径、`..` 路径逃逸、符号链接/硬链接/设备节点、重复条目及大小/文件数超限；
  - 兼容根层直接含 `tynel.json` 与单顶层目录包含 `tynel.json` 两种打包布局；
  - 先解包至同级临时目录，核对 `treeSha256` 后原子改名发布至 `.work/pkg/<archiveSha256>/`；若缓存已存在且 `treeSha256` 与锁文件一致，允许离线直接复用；
- **严格供应链核验**：
  - 项目 `tynel.json` 含非空 `dependencies` 时，`check`/`build`/`run`/`dump` 必须存在合法且与当前 `tynel.json`、`manifestSha256`、每个依赖的 `archiveSha256` 和 `treeSha256` 完全匹配的 `tynel.lock`；缺失报 `lock.missing`（退出 `4`），不一致或篡改报 `lock.mismatch` / `lock.archive-mismatch`（退出 `4`）；
  - 项目 `tynel.json` 无依赖时，如 `tynel.lock` 存在仍须核验通过；如不存在则允许直接运行（保障 `tynel init` 后开箱即用）。

## 3. 模块解析、前端集成与构建身份 v4

### 3.1 `manifest.Workspace`（实现 `project.Resolver`）

- 根项目与每个已解析依赖包各自持有独立 `*project.Root`，继承大小写冲突检测、符号链接边界（`os.OpenRoot`）与普通文件校验；
- 逻辑路径规范：
  - 根项目文件：`src/main.ts`（相对项目根）；
  - 依赖包文件：`pkg/<name>@<version>/<rel>.ts`（相对逻辑路径，不含磁盘绝对路径与 `..`）；
- 导入规则：
  - `./` / `../`：在来源文件所属包自己的 `*project.Root` 内解析，禁止通过 `../` 越出当前包根目录；
  - `@tynel/*`：交由既有 `compiler/stdlib` 处理；
  - `node:*` 或含 `node_modules` 的导入说明符：报 `pkg.npm-unsupported`（退出 `3`）；
  - 其他包说明符拆分为 `(pkgName, subpath)`，仅允许导入**当前来源包直接声明的依赖**（禁止幽灵依赖），且 `subpath` 必须在目标包的 `exports` 表内（否则报 `pkg.unknown-export`，退出 `1`）；未声明裸模块报 `project.bare-module`（退出 `1`）。

### 3.2 `bridge/tsgo` 路径映射传递

- 扩展 `tyneladapter.Options` 新增 `Paths map[string]string`（模块说明符 → 规范绝对文件路径），在 `tyneladapter.Open` 中与 `@tynel/*` 一起写入 `options.Paths`（当说明符与标准库冲突时拒绝）；
- 扩展 `bridge/tsgo/consumer` 支持可选 `-paths <json文件>` 参数，加载并透传 `Paths` 至 `tyneladapter.Open`；
- 扩展 `internal/host.Host` 增加 `WithPaths` / `AnalyzeFilesWithPaths` / `FactsWithPaths`（或统一 `Options` 参数），把 `Workspace.PathMap()` 写入 `.work/` 临时映射文件并在调用后清理，原有无包项目的调用路径零变化。

### 3.3 `build.Identity` schema v4

- `IdentitySchemaVersion` 升级至 `4`；
- `Identity` 新增 `LockSHA256 string`（`json:"lockSha256,omitempty"`），进入完整身份 `Hash` 计算（当无 `tynel.lock` 时省略，不影响无锁文件语义，但因 `SchemaVersion` 升级为 `4`，新旧记录清晰区分）；
- `build.File` 新增 `DiskPath string`（`json:"-"`）：不参与 JSON 输出和哈希计算，仅供 `verifyFiles` 核验外部 `path` 依赖或 `.work/pkg/` 缓存文件在构建前未被修改。

## 4. CLI 命令契约

- `tynel init [目录] [--name <包名>]`：
  - 创建规范目录（若目标目录已含 `tynel.json` 则拒绝覆写，退出 `4`）、写入 `tynel.json`（`schemaVersion: 1`、`version: "0.1.0"`、`entry: "src/main.ts"`）与可运行入口 `src/main.ts`；
  - 省略 `[目录]` 时初始化当前目录；包名省略时由目录名自动规范化推导。
- `tynel pkg <subcommand> [--root <目录>] [--json]`：
  - `tynel pkg lock`：解析 `tynel.json` 依赖图、校验版本约束/环/归档摘要、填充 `.work/pkg/` 缓存并原子写出 `tynel.lock`；
  - `tynel pkg verify`：不改写磁盘，离线核验 `tynel.json`、`tynel.lock`、每个依赖的 `archiveSha256` 与 `treeSha256`；
  - `tynel pkg list`：按确定顺序列出已锁定包名、版本、来源类型、摘要与导出表（支持 `--json`）；
  - `tynel pkg cache [verify|prune]`：查看、校验或清理 `.work/pkg/` 中未被当前 `tynel.lock` 引用的归档缓存。
- `tynel check` / `build` / `run` / `dump`：
  - 若显式传入 `--root <目录>`，检查该目录是否存在 `tynel.json`；若省略 `--root`，在当前工作目录及祖先目录向上查找 `tynel.json`，找到即启用项目根（未找到时完全沿用既有仓库根默认行为）；
  - 当检测到 `tynel.json` 且省略 `<file.ts>` 参数时，自动使用 `tynel.json` 的 `entry`（若 `entry` 为空则报 `cli.missing-argument`）。

## 5. 验收清单

### 正向验收
1. `compiler/manifest` 单测全覆盖：semver 解析/比较/约束、包名/保留域校验、`tynel.json` / `tynel.lock` 编解码与确定性、路径与归档解包/缓存、传递依赖与导出解析；
2. 端到端 `tynel init` 项目不经手工改配置即可 `tynel check` / `tynel build` / `tynel run`；
3. 端到端多包项目（主包 → 本地 `path` 包 → 归档 `archive` 包 + 子路径导出）通过 `tynel pkg lock`、`tynel pkg verify`、`tynel pkg list`、`tynel check`、`tynel build` 与 `tynel run`，重复构建与搬移至含中文/空格目录后的 `build.Identity.Hash` 与产物行为一致；
4. 全量 36+ Go 测试包、bridge/tsgo 检查、`internal/archtest` 新增分层检查与既有示例零回归。

### 负向验收
1. 未声明裸模块导入仍按 `project.bare-module` 拒绝；幽灵依赖（主包直接导入间接依赖）与未导出子路径（`pkg.unknown-export`）被拒绝；
2. 试图使用 `@tynel/*` 作为用户包名、`node_modules` 路径、`node:` 导入或仅含 `package.json` 的目录均以明确诊断拒绝；
3. 缺少 `tynel.lock`（`lock.missing` 退出 `4`）、篡改 `tynel.lock` 或修改已锁定包文件（`lock.mismatch` 退出 `4`）、篡改归档（`lock.archive-mismatch` 退出 `4`）、版本约束冲突（`pkg.version-conflict`）、包依赖环（`pkg.cycle`）、恶意 tar 路径穿越/符号链接条目均被拒绝；
4. `tynel init` 拒绝覆写已有 `tynel.json` 的目录；跨包构建期间外部依赖被篡改时 `verifyFiles` 拒绝发布产物。
