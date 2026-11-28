# 构建身份与依赖变化

05.07 给每次构建写一份内容身份。它回答两个问题：这次到底用了哪些源码、配置和工具；其中一项变化后，新结果还能不能称为同一次构建。

构建身份只由内容决定，不看开始时间、耗时、输出路径或当前工作目录。同一组输入换个输出位置或换个工作目录，身份不变。

## 两个哈希

一次构建记录两个哈希，职责不同：

| 字段 | 覆盖范围 | 用途 |
| --- | --- | --- |
| `identity.hash` | 入口、全部类型和值依赖的路径与 sha256、NIR 字节、配置、工具链内容 | 复核这次构建的完整输入；任何源码或工具变化都会改变它 |
| `identity.artifactSha256` | NIR 字节、配置、工具链内容 | 作为 Go build tag，区分会改变生成代码的输入 |

`identity.hash` 包含源码文件列表，所以纯类型依赖变化（即使不改变生成的 NIR）也会更新记录。`artifactSha256` 刻意不含源码文件列表：同一份 NIR 回放时应当得到逐字节相同的产物，这一点在 01.07、02.09 和 05.06 已经验证。源码里的注释或类型依赖变化会重新检查、重新降低，并写一份新记录；如果 NIR 确实没变，复用同一份目标代码是正确结果，不是旧缓存误命中。

## 记录里的形状

一次三文件构建的身份部分：

```json
{
  "schemaVersion": 3,
  "hash": "b867d5c8fe95071296f37b164135843bca92b87b71d202e6b783e27ad6d2796d",
  "artifactSha256": "e8282b8c9261790045f3e8d3dcf7b703f2e6f8ffdf67825248f75f9b5e56bbe7",
  "entry": "main.ts",
  "files": [
    {"path": "main.ts", "sha256": "e2147837c982494f59b6f51c4e677db0db474d50e7b9bf5ad413cb868fef5b5d"},
    {"path": "math.ts", "sha256": "51c75d8a20bb7244065845cb3ded0e5d51c12c3cb50fd01bfa58a692efede206"},
    {"path": "types.ts", "sha256": "6fc71bee0b1533dab8c8c8c088386ba5d3f841a4e665ee626545cb1a304aa656"}
  ],
  "inputSha256": "5c11711bca81eba83fa82d13ebbc9a36aa6695fc52489761fb8f2b2358fcde30",
  "config": {
    "target": "darwin/arm64",
    "supportDir": "bridge/go/support",
    "cgoEnabled": "0"
  },
  "toolchain": {
    "toolchainVersion": "tynel-toolchain/1",
    "buildMode": "overlay",
    "goVersion": "go1.27.3",
    "patchSetSha256": "4e329261464b5dae68f85d3db0a9c04842d7a644b3751b6f09a139a710904ad7",
    "runtimeSha256": "0f5b8f70152d0cf63cfc47a95eb72432e1527646a9a15c30f4d4800e92bd6433",
    "goSha256": "aa355b078a81158d418079a3f8c776719eb99cc6f527e39ffa3250c66566aafb",
    "compilerSha256": "0380a9689cdf35bcf46d35d874ea6ede5fbf48f9f50923b9d89fb0e587e139ed",
    "toolexecSha256": "9bc379d869985a3f933f242db6c6731fdab9ae908f00dc4304a6826f8378f88c",
    "supportSha256": "0f5b8f70152d0cf63cfc47a95eb72432e1527646a9a15c30f4d4800e92bd6433",
    "stdlibSha256": "86422ab9b387e0865439d1cc68af74f0b5311e7c4ff8d730d43b0a214678dc47"
  }
}
```

文件列表先按路径排序；文件部分只由 `路径 + NUL + sha256 + 换行` 连接后的字节参与计算，再与 NIR、配置和工具链一起生成完整身份。路径相对项目根（`--root`），所以同一个项目从不同工作目录构建得到同一身份。

完整构建记录还写 `runtimeABI`，当前为 `tynel-runtime-abi/1`。它不进入构建哈希：ABI 版本描述的是布局契约，布局变化同时会改变 bridge 源码哈希；单独改版本号不会改变产物身份。

`config` 和 `toolchain` 里的路径只是说明，不进入哈希；真正参与的是目标平台、`cgoEnabled`、`go`、修改版编译器、工具包装和固定支持目录的内容哈希。支持目录按整棵目录树计算，以后增加文件也会被覆盖。

## 受控的构建环境

身份假设「相同 NIR、配置和工具链对应相同构建输入」。如果 `go build` 原样继承宿主环境，这个假设就不成立：`GOROOT` 可能指向另一套标准库，`GOOS`/`GOARCH` 可能交叉编译出别的平台，`GOFLAGS`/`GOEXPERIMENT`/`GCFLAGS` 可能注入额外参数，而这些都不进入身份。

因此构建不继承这些变量：`internal/backend/gofork` 中的 `goBuildEnv` 先从环境里移除所有 `GO*`、`CGO*` 以及 `CC`/`CXX`/`GCFLAGS`，再按当前请求目标（默认或 `--target` 指定）与隔离 SDK 显式设置 `GOROOT`、`GOOS`/`GOARCH`、`CGO_ENABLED=0`、`GOFLAGS` 清空、`GOTOOLCHAIN=local`，并注入 `TYNEL_TOOL_ROOT` 与 `TYNEL_TOOL_SDK` 约束编译型 `.work/bridge/toolexec` 的根内路由边界；`--debug` 与 `--profile` 同样进入 `config` 与 `artifactSha256`（即 `tools.buildTag`），将调试、采样、默认构建与交叉构建缓存彻底隔离。固定支持入口与分层运行时均为纯 Go，关闭 cgo 让产物不依赖宿主的 C 编译器；`cgoEnabled` 作为配置进入身份。`internal/build` 只通过 `compiler/backend.Backend` 接口调用后端，不直接构造 Go `-toolexec` 或环境变量参数。

（Stage 6 已将 `identity.schemaVersion` 升级为 `4`，在保留全部输入与配置身份的同时新增可选的 `lockSha256`、跨包逻辑路径 `pkg/<name>@<version>/<rel>.ts`、`config.debug`、`config.profile` 与显式 `config.target`。）

## 一次构建的检查顺序

1. 载入依赖图，固定入口和每个依赖的字节快照，得到图哈希。
2. 读取工具链与编译器戳记，计算 `go`、编译器、工具包装、支持目录的内容哈希。
3. 用逐文件身份重组图哈希，与 `dump graph` 的 `hash` 比较。不一致报 `build.identity-mismatch`，不启动后端。
4. 在启动后端前重新读每个源码文件，与第 1 步固定的 sha256 比较。图建立后文件被换掉报 `build.file-changed`，不启动后端。
5. 组装完整身份，并用 `artifactSha256` 作为 `-tags` 的一部分。任何 NIR、配置或工具链变化都会换标签。
6. 构建成功后、发布之前，再次哈希 NIR 快照、`go`、修改版编译器、工具包装和支持目录。任何一项在构建期间被替换，报 `build.input-changed`，删除临时产物，不覆盖旧产物。
7. 产物和记录先写成临时文件，再经待定标记、旧文件备份和最终哈希复核发布；失败会恢复旧的一对，强杀留下的未完成发布由下一次构建恢复。

发布前的失败不改动旧产物和旧记录。发布期间失败会回滚；记录与产物对不上时，`VerifyPair` 拒绝把这次构建当成成功。详细顺序和临时文件见[构建事务、并发与清理](build-transactions.md)。

## 缓存边界

本项目没有业务级产物缓存：`build` 和 `run` 每次都重新载入图、重新检查、重新降低。没有一个需要关闭的「业务缓存命中」路径，也没有 `--no-cache` 参数。缓存只存在于底层 Go 构建，Go 的缓存键不含 NIR、被 `-toolexec` 替换的编译器和固定支持内容，所以构建标签补上这些身份。

标签使用完整的 64 个十六进制字符，不用短前缀。源码路径相同而内容变化时，NIR 变化会换标签；只改类型依赖时，NIR 可能不变，标签不变，但完整身份和构建记录会更新。判断正确性看记录里的身份和实际产物，不看缓存命中率。

## 边界

- 身份覆盖入口、显式相对及 `tynel.json` / `tynel.lock` 包依赖、目标平台、`debug` / `profile` 模式、cgo 设置、固定支持目录和工具链；构建环境由这些受控输入决定，会改变构建的宿主 `GO*`/`CGO*` 变量被移除或强制为受控值，不覆盖其余任意环境变量或网络状态。
- 支持 Tier 1（`darwin/arm64`）与 Tier 2（`linux/arm64`、`linux/amd64`、`windows/amd64`）目标切换且跨目标哈希与 build tag 严格隔离；跨机器复用 Go 编译缓存不在验收范围。
- 不读取 `tsconfig.json`，也不把输出路径、时间或工作目录放进身份。
- `build-ir` 只编一份 NIR 时没有源码文件列表，身份仍覆盖 NIR、配置和工具链；它不能证明这份 NIR 来自哪份源码。
- 最终复核之后到后端真正读取之间仍存在极小的替换窗口；这项检查降低风险，不把构建描述成密封沙箱。
- 产物与记录不是跨两个文件的绝对原子事务；进程被强杀时可能留下 `.pending`，下一次构建会恢复，但在此之前不能把目标位置当作本次成功结果。

验收记录见[05.07 验收记录](../validation/05-07-identity.md)。
