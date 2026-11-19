# S4.6 实施规格：`@tynel/time` 与标准库发行验收

> 状态：Phase 1 已实现并验证（2026-11-19）；Phase 2（提交后干净 worktree 发行重建与 Stage 4 收口）待执行
> 关联：[Stage 4 计划](../../plans/stage-4.md)、[任务清单](./tasks.md)、[兼容性矩阵](../../language/compatibility.md)、[操作支持表](../../reference/support.md)、[Runtime ABI v1](../../reference/runtime-abi.md)

## 1. 背景与目标

S4.1–S4.5 已交付 `@tynel/math`、`@tynel/text`、`@tynel/process`、`@tynel/io`、`@tynel/collections`、`@tynel/path` 与 `@tynel/fs` 七个内置标准库模块及 `92` 项 Native ABI v1 绑定。本工作包完成 Stage 4 的最后一块标准库切片 `@tynel/time`，并补齐标准库版本、机器可读清单与发行完整性闭环：

1. 为 Native ABI v1 引入 `EffectClock = "clock"` 副作用分类与 `9` 项 `tynel.time.*` 原生绑定（累计 `101` 项）；
2. 新增内置 `@tynel/time` 模块（`5` 个毫秒时间单位常量、`2` 个 `TypeOnly` 接口与 `9` 个时钟/休眠/UTC 历法与 ISO-8601 函数，累计 `8` 个标准库模块）；
3. 为标准库确立独立版本 `tynel-stdlib/1` 与机器可读清单快照，暴露 `tynel dump stdlib` 并在 `tynel version` 汇报标准库与 ABI 摘要；
4. 将发行清单 `release.json` 升级至 `schemaVersion: 2`，把 `stdlib`（版本、总摘要、各模块摘要、`runtimeABI`、`nativeABI`、`nativeDigest`）纳入采集与运行期校验；
5. 新增覆盖全部 `8` 个 `@tynel/*` 模块的多文件示例 `examples/stdlib/`，并将其纳入 `./tools/package` 打包自测与 `./tools/clean-build` 干净构建流程。

## 2. `@tynel/time` 公共契约与语义边界

### 2.1 导出清单（共 `16` 项）

- **编译期数值常量（`5` 项，精确 binary64 毫秒单位）**：
  - `MILLISECOND = 1`
  - `SECOND = 1000`
  - `MINUTE = 60000`
  - `HOUR = 3600000`
  - `DAY = 86400000`
- **纯类型接口（`2` 项，`TypeOnly: true`，须通过 `import type` 导入）**：
  - `UtcDateTime`：`{ readonly year: number; readonly month: number; readonly day: number; readonly hour: number; readonly minute: number; readonly second: number; readonly millisecond: number; readonly weekday: number }`
    - `year`: `0..9999`（公历外推年份，与 ISO-8601 / ECMA-262 一致）；
    - `month`: `1..12`；`day`: `1..31`；`hour`: `0..23`；`minute`: `0..59`；`second`: `0..59`；`millisecond`: `0..999`；
    - `weekday`: `0..6`（`0` 为周日，`6` 为周六）。
  - `TimeResult<T>`：`{ readonly ok: boolean; readonly value: T; readonly error: string }`（延续 S4.5 无异常显式结果模型）。
- **时钟与休眠函数（`5` 项，`EffectClock`）**：
  - `nowUnixMs(): number` -> `tynel.time.now_unix_ms`：返回自 `1970-01-01T00:00:00.000Z` 起的整数毫秒时间戳；
  - `nowUnixSec(): number` -> `tynel.time.now_unix_sec`：返回自 Unix 纪元起的整秒时间戳（向下取整）；
  - `monotonicMs(): number` -> `tynel.time.monotonic_ms`：返回自进程启动以来的单调非递减毫秒浮点（带亚毫秒精度，不受系统墙上时钟跳变影响）；
  - `monotonicNs(): number` -> `tynel.time.monotonic_ns`：返回自进程启动以来的单调非递减纳秒数；
  - `sleepMs(ms: number): void` -> `tynel.time.sleep_ms`：同步休眠至少 `ms` 毫秒；`0` 与 `-0` 立即返回；`NaN`、`±Infinity`、负数或超过 `9223372036854`（`int64` 纳秒上限）按运行时数据错误退出 `6`。
- **纯 UTC 历法与 ISO-8601 函数（`4` 项，`EffectPure`）**：
  - `toUtcDateTime(unixMs: number): TimeResult<UtcDateTime>` -> `tynel.time.to_utc_date_time`：
    - 支持范围 `[-62167219200000, 253402300799999]`（即 `0000-01-01T00:00:00.000Z` 至 `9999-12-31T23:59:59.999Z`）；
    - 对有限小数毫秒按向零截断（`trunc`）对齐 ECMA-262 `TimeClip`；
    - 越界或非有限值返回 `ok: false`、非空零值 `UtcDateTime` 与错误描述，不崩溃且不退出 `6`。
  - `fromUtcDateTime(dt: UtcDateTime): TimeResult<number>` -> `tynel.time.from_utc_date_time`：
    - 严格校验 `year`（`0..9999`）、`month`（`1..12`）、`day`（`1..daysInMonth(year, month)`，含格里高利闰年规则）、`hour`（`0..23`）、`minute`（`0..59`）、`second`（`0..59`）、`millisecond`（`0..999`）均为有限整数，拒绝 `2026-02-30` 等静默进位日期；
    - `weekday` 为派生字段，输入时忽略；校验失败返回 `ok: false`。
  - `formatUtcIso(unixMs: number): TimeResult<string>` -> `tynel.time.format_utc_iso`：
    - 与 `toUtcDateTime` 共享有效范围与向零截断规则，固定输出 24 字符 UTC RFC 3339 / ISO-8601 字符串 `YYYY-MM-DDTHH:MM:SS.sssZ`；越界或非有限值返回 `ok: false`。
  - `parseUtcIso(text: string): TimeResult<number>` -> `tynel.time.parse_utc_iso`：
    - 严格解析 RFC 3339 / ISO-8601 字符串 `YYYY-MM-DDTHH:MM:SS(.f{1..9})?(Z|[+-]HH:MM)`（拒绝空白填充、非法日期、`24:00`、孤立代理项与缺时区字符串）；
    - 小数秒按毫秒向下截断（与 JS `Date.parse` 一致），换算到 UTC 后仍校验落在 `[0000-01-01T00:00:00.000Z, 9999-12-31T23:59:59.999Z]` 范围内，不合法则返回 `ok: false`。

### 2.2 Bridge 包装泛化

`tynel.time.from_utc_date_time` 同时接受对象参数（`UtcDateTime`）并返回对象结果（`TimeResult<number>`）。`bridge/go/gc/tynel_bridge.go` 中的 `objectNativeHelper` 扩展为同时接收 `(paramObjTypeID, resultObjTypeID)`，静态生成 `*ir.Func` 包装；`tynel.time.to_utc_date_time` 在失败分支同样分配非空零值 `UtcDateTime`，杜绝空指针解引用。

## 3. 标准库版本、清单与发行验证（`release.json` v2）

1. **`compiler/stdlib` 快照与版本**：
   - 确立 `Name = "tynel-stdlib"`、`Version = 1`（`VersionString() == "tynel-stdlib/1"`）；
   - 新增 `Current() Snapshot` 与 `Encode() ([]byte, error)`，记录 `schemaVersion: 1`、`name`、`version`、`target`、`runtimeABI`、`nativeABI`、`nativeDigest`、`digest` 与升序排列的 `modules` 详情，并以 `compiler/stdlib/testdata/stdlib-v1.json` 黄金快照锁定。
2. **CLI 暴露**：
   - 新增 `tynel dump stdlib`（不接受源文件，输出标准库 JSON 清单）；
   - `tynel version` 在保留第一行版本格式与既有字段的前提下增加标准库摘要行（`tynel-stdlib/1`、模块数、摘要前缀、`RuntimeABI / NativeABI`）。
3. **发行清单 `release.json`（`schemaVersion: 2`）**：
   - `internal/release.Manifest` 升级为 `schemaVersion: 2`，新增必填 `stdlib` 字段（`version`、`digest`、`runtimeABI`、`nativeABI`、`nativeDigest`、`modules[]`）；
   - `release.Collect` 默认采集 `CurrentStdlib()`；`validateManifest` 强制校验 `schemaVersion == 2` 与 `stdlib` 全部字段及哈希格式；
   - `release.Verify` 在核对文件哈希之外，进一步比对清单 `stdlib` 与当前进程内置 `CurrentStdlib()`，任何偏差均以 `release.stdlib-mismatch`（类别 `Environment`，退出 `4`）拒绝构建。
4. **综合示例与打包/干净构建自测**：
   - 新增 `examples/stdlib/format.ts` 与 `examples/stdlib/main.ts`，贯通全部 `8` 个 `@tynel/*` 模块（无参数时纯内存 + 时钟 + 非破坏性 `fs.exists`；传入临时目录参数时额外覆盖真实 `fs` 写入、读取、`stat` 与清理）；
   - `tools/release` 随发行包分发 `examples/stdlib/`，打包 `smoke` 阶段同时编译运行 `examples/add.ts` 与 `examples/stdlib/main.ts`，复核构建记录中的 `runtimeABI`、`nativeABI`、`identity.toolchain.stdlibSha256` 与 `bin/tynel dump stdlib` 摘要；
   - `tools/clean-build` 同步覆盖 `examples/stdlib`（clean tree 与空格/中文搬移目录）并在 `report.json` 中记录 `release.stdlib` 元数据。

## 4. 明确不在本切片

- 本地时区（Local TimeZone）与 IANA 时区数据库（如 `Asia/Shanghai`）；
- 异步定时器（`setTimeout` / `setInterval`）与事件循环；
- 高精度 `BigInt` 纳秒时间戳类型；
- 多平台发行目标（仍以 `darwin/arm64` 为唯一已验证目标）。

## 5. 验收标准

- **Native ABI 与 Stdlib 契约**：`tynel dump natives` 含 `101` 项绑定（含 `EffectClock`）；`tynel dump stdlib` 与 `stdlib-v1.json` 逐字节一致，`8` 个模块全量覆盖；
- **Bridge 与语言语义**：`./bridge/go/check` 第 `23` 项（`native-time.nir.json`）通过；`tests/source` 中 `time.ts` 通过原生运行并与 `Node v22.14.0` `@tynel/time` ESM hook 逐字节一致；`TestGCVisibleTime` 在 `GOGC=1` 下稳定通过；
- **负向与边界用例**：`time-bad-arg.ts`、`time-bad-datetime.ts`、`time-function-value.ts`、`time-global-date.ts`、`time-print-result.ts`、`import { UtcDateTime }`（`module.type-import`）以及 `sleepMs(-1)` / `sleepMs(NaN)` / `sleepMs(Infinity)`（退出 `6`）全部命中预期诊断与退出码；
- **发行清单与密封包验收**：`internal/release` 单测覆盖 v1 拒绝、`stdlib` 字段非法与 `release.stdlib-mismatch`；本地 `./tools/package` 组装与搬移后可编译运行 `examples/add.ts` 与 `examples/stdlib/main.ts`，篡改 `release.json` 的 `stdlib.digest` 后 `bin/tynel build` 按退出 `4` 拒绝；
- **Phase 2（提交实现后）**：执行 `./tools/clean-build --out out/clean/s4-06 --tests`，并完成 Stage 4 总结与验收记录收口。
