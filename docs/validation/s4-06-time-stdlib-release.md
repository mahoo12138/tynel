# S4.6 验收：`@tynel/time` 与标准库发行验收

> 验证日期：2026-11-19（本地实际运行时间，不是 Git 提交时间）
> 目标：darwin/arm64
> 状态：Phase 1 与 Phase 2 均已完成并验证
> 关联：[Stage 4 计划](../plans/stage-4.md)、[Stage 4 综合验收报告](./stage-4-stdlib.md)、[S4.6 实施规格](../specs/s4-06-time-stdlib-release/spec.md)、[S4.6 任务清单](../specs/s4-06-time-stdlib-release/tasks.md)、[兼容性矩阵](../language/compatibility.md)、[编译器发行目录](../reference/release.md)

## 1. 范围

本轮（Phase 1）完成 `@tynel/time` 标准库切片、标准库独立版本清单与 `release.json` v2 发行校验闭环：

- `compiler/natives`：新增 `EffectClock = "clock"` 副作用分类与 `9` 条 `tynel.time.*` 绑定（`5` 条 `clock` + `4` 条 `pure` 对象原语），累计 `101` 条绑定，更新 [native-abi-v1.json](../../compiler/natives/testdata/native-abi-v1.json)；
- `compiler/stdlib` 与 `cmd/tynel`：新增 [time.d.ts](../../compiler/stdlib/declarations/time.d.ts)（`5` 个毫秒常量、`2` 个 `TypeOnly` 接口与 `9` 个函数，共 `16` 项导出）；确立标准库版本 `tynel-stdlib/1` 与黄金快照 [stdlib-v1.json](../../compiler/stdlib/testdata/stdlib-v1.json)（覆盖全部 `8` 个内置 `@tynel/*` 模块）；新增 `tynel dump stdlib` 并在 `tynel version` 输出标准库与 ABI 摘要；
- `bridge/go/support` 与 `bridge/go/gc`：在 [support.go](../../bridge/go/support/support.go) 实现 `9` 个 `tynelTime*` 宿主辅助函数（单调时钟基于进程起点 `time.Since`、`sleepMs` 非法值退出 `6`、严格 UTC 公历与 RFC 3339 解析格式化在 `[0000..9999]` 内显式返回 `ok: false`）；在 [tynel_bridge.go](../../bridge/go/gc/tynel_bridge.go) 泛化 `objectNativeHelper(nativeID, paramObjTypeID, resultObjTypeID, pos)` 同时支持对象参数与对象返回，并在 `to_utc_date_time` 失败时分配非空零值 `UtcDateTime`；
- `internal/release`、`examples/stdlib`、`tools/release` 与 `tools/clean-build`：将 `release.json` 升级至 `schemaVersion: 2`，强制采集与运行期复核 `stdlib` / `nativeABI` / `runtimeABI` 摘要（不符按 `release.stdlib-mismatch` 退出 `4`）；新增覆盖全部 `8` 个标准库模块的多文件示例 `examples/stdlib/` 并纳入 `./tools/package` 打包自测与 `./tools/clean-build`。

## 2. Native ABI、Stdlib 清单与 NIR 形状

```zsh
# 核对 Native ABI 绑定总数（期望 101 项）。
go run ./cmd/tynel dump natives | grep -c '"id": "tynel\.'

# 查看标准库版本与摘要清单（tynel-stdlib/1，共 8 个模块）。
go run ./cmd/tynel dump stdlib | head -n 12

# 导出 time.ts 经过验证的 NIR。
go run ./cmd/tynel dump nir tests/source/testdata/time.ts
```

实测摘要字段：

```json
{
  "schemaVersion": 1,
  "name": "tynel-stdlib",
  "version": 1,
  "target": "darwin/arm64",
  "runtimeABI": "tynel-runtime-abi/1",
  "nativeABI": "tynel-native-abi/1",
  "nativeDigest": "186024deebfed7dffe679f03c59fe69f23f69dcbcee8919e31a116b59f831ff9",
  "digest": "86422ab9b387e0865439d1cc68af74f0b5311e7c4ff8d730d43b0a214678dc47"
}
```

`time.ts` 中 `parseUtcIso("2026-11-19T17:05:06.789+08:00")` 降成的 NIR `OpNative` 片段：

```json
{
  "op": "native",
  "function": "tynel.time.parse_utc_iso",
  "args": [
    {
      "op": "string",
      "value": "2026-11-19T17:05:06.789+08:00"
    }
  ]
}
```

## 3. 原生执行、Bridge 夹具、GC 压力与 Node 22 对照

```zsh
# 验证独立手工 NIR 原生夹具（第 23 项覆盖 native-time.nir.json）。
./bridge/go/build && ./bridge/go/check

# 验证 time 正向回归、Node v22.14.0 ESM loader 对照、GOGC=1 压力与负向用例。
go test -p 1 -count=1 -v ./tests/source -run 'TestManifest$|TestPrograms/time$|TestNodeReference/time$|TestGCVisibleTime$|TestErrors/time-'
```

实际验证结果：

- `./bridge/go/check` 第 `23` 项 `PASS native time 时钟与 UTC 历法/ISO-8601 显式结果语义` 通过（覆盖单调时钟、墙上时钟、休眠、`parse_utc_iso`、`format_utc_iso`、`to_utc_date_time`、`from_utc_date_time`、非闰日拒绝与越界返回非空零值 `UtcDateTime`）；
- `TestPrograms/time` 与 `TestNodeReference/time`（`Node v22.14.0` + `@tynel/time` ESM hook）逐字节一致，覆盖毫秒单位常量、`0` / `-1` 纪元边界、向零小数截断、`0000` / `9999` 年边界、越界/`NaN`/`Infinity` 显式失败、`±HH:MM` 与 1..9 位小数秒截断、闰年 `2024` / `2000` / `0000` 与非闰年 `2026` / `1900`、严格拒绝滚月日期及求值顺序；
- `TestGCVisibleTime`（`GOGC=1`、`GOMAXPROCS=1`）连续 `600` 轮分配 `TimeResult<UtcDateTime>`、`TimeResult<string>`、`TimeResult<number>` 并校验回环与越界零值，稳定输出 `20434`。

## 4. 负向诊断、休眠边界与 CLI 回归

```zsh
# 验证 dump stdlib、version、多文件时钟/休眠、sleepMs 非法值退出 6 与漏写 type 拒绝。
go test -p 1 -count=1 -v ./cmd/tynel -run 'TestDumpStdlibCommand$|TestStdlibTimeAndReleaseCLI$'
```

实际结果：

| 用例 | 退出状态 | 阶段 / 来源 | 诊断或行为 |
| --- | --- | --- | --- |
| `errors/time-bad-arg.ts` | 1 | `frontend` | `TS2345`：`formatUtcIso("...")` 拒绝非 number 实参 |
| `errors/time-bad-datetime.ts` | 1 | `frontend` | `TS2740`：`fromUtcDateTime({ year: 2026 })` 拒绝缺少 `UtcDateTime` 必填字段 |
| `errors/time-function-value.ts` | 3 | `capability` | `cap.unsupported-syntax`：原生函数 `nowUnixMs` 不能直接作一等函数值 |
| `errors/time-global-date.ts` | 3 | `capability` | `cap.unknown-callee`：全局 `Date.now()` 保持拒绝 |
| `errors/time-print-result.ts` | 3 | `capability` | `cap.bad-console-call`：拒绝直接打印 `TimeResult<string>` 对象 |
| `sleepMs(-1)` / `sleepMs(NaN)` / `sleepMs(Infinity)` / `sleepMs(9223372036855)` | 6 | `runtime` | 全部经 `tynelDataError` 退出 `6`；`sleepMs(0)` 与 `sleepMs(-0)` 正常返回 |
| `import { UtcDateTime }` 漏写 `type` | 1 | `modules` | 稳定报 `module.type-import` |
| `tynel dump stdlib` 与 `tynel version` | 0 / 2 | `cli` | `dump stdlib` 输出 `8` 模块清单快照（带多余参数退出 `2`）；`version` 含 `tynel-stdlib/1` |

## 5. 本地发行打包、搬移与标准库摘要篡改验证

```zsh
# 组装发行包（内置 examples/add.ts、dump stdlib 与 examples/stdlib/main.ts 自测），复制到含空格和中文的路径并复核。
./tools/package --out .work/validation/s4-06/release-pkg
cp -R .work/validation/s4-06/release-pkg ".work/validation/s4-06/搬移 后的发行包"
./tools/package --verify ".work/validation/s4-06/搬移 后的发行包"
```

实测结果：

- 打包输出 `15,676` 个文件（`darwin/arm64`，`release.json` `schemaVersion: 2`，`tynel-stdlib/1` / `8` 模块，摘要 `86422ab9b387`），`smoke` 通过 `examples/add.ts`、`dump stdlib` 与 `examples/stdlib/main.ts`（含临时目录 `@tynel/fs` 写入/读取/`stat`/清理）；
- 搬移到含空格与中文的路径 `.work/validation/s4-06/搬移 后的发行包` 后：
  - `./tools/package --verify` 通过；
  - 包内 `./bin/tynel build --root examples/stdlib main.ts -o ...` 成功生成产物（`2,672,002` 字节）并输出全部 `6` 行预期结果（`math=ok`、`text=ok`、`path=report.md:/tynel/report.md`、`time=2026-11-20T01:00:02.000Z`、`clock=ok`、`fs=ok`）；
  - `.build.json` 中 `tools.go`、`tools.compiler`、`tools.toolexec` 全部落在搬移目录内，且 `identity.toolchain.stdlibSha256` 与 `release.json` 的 `stdlib.digest`（`86422ab9b387...`）一致；
- 负向篡改：将搬移目录中 `release.json` 的 `stdlib.digest` 改写为全零后：
  - `./bin/tynel --diagnostics=json build examples/add.ts -o ...` 立即以退出码 `4` 拒绝，输出 `release.stdlib-mismatch`（阶段 `toolchain`），且未生成目标产物；
  - `./tools/package --verify` 同样报 `release.stdlib-mismatch` 并以非零退出。

## 6. 全量验收命令与结果（Phase 1）

```zsh
# 检查 Go 代码格式、空白字符与文档站内相对链接。
gofmt -l compiler internal cmd bridge/go/support bridge/go/gc bridge/tsgo/_adapter bridge/tsgo/consumer tests tools/release
git diff --check

# 严格串行重编并验证 bridge、前端适配消费者与全量 23 个 Go 包。
./bridge/go/build && ./bridge/go/check && ./tools/toolchain/prep --frontend-only && ./bridge/tsgo/check && go test -p 1 -count=1 ./compiler/... ./cmd/... ./internal/... ./tests/...
```

实际结果：

- `gofmt -l` 与 `git diff --check` 无输出，受影响 Markdown 文档站内相对链接检查通过；
- `./bridge/go/check` 全部 `23` 项检查通过；
- `./tools/toolchain/prep --frontend-only && ./bridge/tsgo/check` 全部通过；
- 全量 `23` 个 Go 测试包全部通过。

## 7. 干净 worktree 发行构建与搬移验证（Phase 2）

在提交 Phase 1（本地提交 `b54bf537c7a04ad2dd97bee7c93929f4ab9eea5b`，简写 `b54bf53`）后，从干净 detached worktree 重建工具链、运行全量测试并组装可搬移发行目录（`headOnly: true`）：

```zsh
# 从已提交的 HEAD 建立独立 worktree，联网核验锁文件归档、重建编译器与 CLI，运行全量测试并组装发行包与搬移测试。
./tools/clean-build --out out/clean/s4-06 --tests
```

### 环境与锁定归档复核

| 项目 | 实际值 |
| --- | --- |
| 被测提交 | `b54bf537c7a04ad2dd97bee7c93929f4ab9eea5b`（`b54bf53`） |
| 干净工作树 | `out/clean/s4-06/source`（建立前不含 `.work` / `.tynel` / `.upstream` / `dist` / `bin` / `out`） |
| 系统与芯片 | `macOS 26.6.2`（Darwin `25.6.0` `arm64`），`Apple M4` |
| 宿主与隔离 Go | 宿主 `go1.27.0 darwin/arm64`（`GOROOT /usr/local/go` 未改动）；隔离 `go1.27.3 darwin/arm64`（全新下载校验） |
| 锁文件 SHA256 | `6df1cf01c9b6640ec9d59e5d51e313982a0fee8a830cc8c803e4547b4da708b4` |
| 报告产物 | `out/clean/s4-06/report.json`、`out/clean/s4-06/environment.txt`、`out/clean/s4-06/steps.log` |

三份上游归档均从锁文件重新下载并通过 SHA256 核验（`reused: false`、`verified: true`）：

- `go1.27.3.darwin-arm64.tar.gz`：`68,196,737` 字节，`sha256` `dd3908cf20959d798c1e06ebe5b72213f0505ce01373b40ce3110975a6cd99c2`；
- `go1.27.3.src.tar.gz`：`35,134,035` 字节，`sha256` `6e7749035cf360f06b2575d162ea79df9fda8ef671889e5c375f8e50777f26bb`；
- `typescript-go-2bd066d8.tar.gz`（`typescript/v7.0.2`）：`20,375,158` 字节，`sha256` `5ccb47dbb3f68cd0da58b71e6f445eee36a50bd3e9f9f330cc23a97b88500119`。

### 干净树全量测试、示例构建与搬移结果

干净树 `./tools/test`（`go test -p 1 -count=1 ./cmd/... ./compiler/... ./internal/... ./tests/... ./tools/...`）报告 `测试通过：24 个包`（`tools/release` 与 `tools/toolchain` 无测试文件且编译通过）。`5` 个干净树示例与 `2` 个空格/中文搬移目录构建产物全部通过验证（构建记录 `tools.go`、`tools.compiler`、`tools.toolexec` 均位于各自根目录内，`runtimeABI: tynel-runtime-abi/1`、`nativeABI: tynel-native-abi/1`、`stdlibSha256: 86422ab9b387e0865439d1cc68af74f0b5311e7c4ff8d730d43b0a214678dc47`）：

| 产物 | 输出摘要 | 字节 | SHA256 前缀 |
| --- | --- | ---: | --- |
| `outputs/add` | `42` | 2,446,658 | `496d7c1d82a1` |
| `outputs/choices` | `-1, 0, 1, 1, false, 3, true` | 2,446,690 | `7c88b908983a` |
| `outputs/collatz` | `111, 111, 8, 8, 0` | 2,446,690 | `cfd332ff5f98` |
| `outputs/quote` | `90, 10, 100` | 2,446,690 | `ced5b8d9715b` |
| `outputs/stdlib` | `math=ok` / `text=ok` / `path=report.md:/tynel/report.md` / `time=2026-11-20T01:00:02.000Z` / `clock=ok` / `fs=ok` | 2,655,490 | `e7963e2f6a78` |
| `outputs/space-add`（于 `搬移 后的编译器` 构建） | `42` | 2,446,658 | `0a8fa62f3bea` |
| `outputs/space-stdlib`（于 `搬移 后的编译器` 构建） | 全部 `6` 行通过（带临时目录参数覆盖 `@tynel/fs` 写入与清理） | 2,672,002 | `50a1746f606f` |

### 发行清单 `release.json` v2 实证

- **发行目录**：`source/out/release/tynel-b54bf53-darwin-arm64`（`15,676` 个文件，`darwin/arm64`），`schemaVersion: 2`，清单 `manifestSha256` 为 `d1e85a0f78599c90d6a9bb263094d1edeae7f50bc003dabb7c9039267ddd79f7`；
- **标准库节（`release.stdlib`）**：版本 `tynel-stdlib/1`，共登记 `8` 个内置模块，`stdlib.digest` 为 `86422ab9b387e0865439d1cc68af74f0b5311e7c4ff8d730d43b0a214678dc47`，`nativeDigest` 为 `186024deebfed7dffe679f03c59fe69f23f69dcbcee8919e31a116b59f831ff9`，`runtimeABI` 为 `tynel-runtime-abi/1`，`nativeABI` 为 `tynel-native-abi/1`；
- **搬移验证**：完整复制至 `out/clean/s4-06/搬移 后的编译器` 后 `./tools/package --verify` 通过，清单与原发行目录逐字节一致。
