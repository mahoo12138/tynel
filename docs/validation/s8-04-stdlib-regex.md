# 节点 S8.4 验证报告：`@tynel/regex` 线性时间正则引擎

## 1. 交付摘要

本节点完成第 15 个标准库模块 `@tynel/regex` 的全链路实现与验证，新增 10 项原生绑定（Native ABI v1 总数由 225 增至 235），零生成业务 Go 源码，零 `any` / `reflect` / `unsafe.Pointer`，全部结果对象与切片对 Go GC 100% 可见：

- **运行时包 `runtime/regex`**：纯 Go 标准库实现（基于 RE2 语义的 `regexp` 引擎），提供有界并发安全编译缓存（上限 256 条）、UTF-8 到 UTF-16 code unit 精确偏移映射、标准标志（`i`/`m`/`s`）严格校验、单次与全量匹配/捕获组提取、捕获组展开替换（`$1`/`${1}`/`$$`）、正则拆分与元字符转义。
- **编译器契约与声明**：新增 `compiler/stdlib/declarations/regex.d.ts`（导出 `Regex`、`RegexResult<T>`、`RegexMatch` 与 10 个函数，共 13 项导出），在 `compiler/natives` 注册 10 项 `tynel.regex.*` 绑定，在 `compiler/stdlib` 注册第 15 个模块 `@tynel/regex`，同步更新 `compiler/docgen` 并刷新 `native-abi-v1.json` 与 `stdlib-v1.json` 快照。
- **后端支持与 Go Fork**：在 `bridge/go/support/support.go` 新增 10 项 `tynelRegex*` 转发函数；在 Go Fork（`toolchain/go/overlay/cmd/compile/internal/tynel/{natives.go,lower.go,tynel_test.go}`）中新增 1 项直连分派（`tynel.regex.escape`）与 9 项对象结果/参数包装器（含 `compile`/`compile_with_flags` 的 `RegexResult<Regex>` 构造、`find` 的 `RegexMatch` 构造以及 `find_all` 的 `RegexMatch[]` 与捕获组展平还原），分派表计数更新为 `direct=124`、`object=56`、`collection=37`、`jsonFactory=6`、`async=12`（合计 235）。

## 2. 验证命令与结果

| 验证项 | 命令 | 结果 |
| --- | --- | --- |
| 运行时单测 | `go test -v -count=1 ./runtime/regex` | PASS（3/3 用例，含 ReDoS 线性时间校验） |
| 编译器与运行时回归 | `go test -count=1 ./compiler/...` 与 `go test -count=1 ./runtime/...` | PASS（全量通过） |
| Go Fork 构建与单测 | `./bridge/go/build && ./tools/toolchain/build-fork --test-fork` | PASS（9/9 单测，235 项分派无重叠） |
| Go Bridge 回归 | `./bridge/go/check` | PASS（全部 25 项） |
| 端到端与 `GOGC=1` 压测 | `go test -v -count=1 ./tests/source -run TestS84` | PASS（`TestS84StdlibRegexFullAPI`、`TestS84GCVisibleRegexStdlib`） |
| 前端桥检查 | `./bridge/tsgo/check` | PASS |
| 四目标静态交叉编译 | `CGO_ENABLED=0 go build ./runtime/...`（`darwin/arm64`、`darwin/amd64`、`linux/amd64`、`linux/arm64`） | PASS（4/4 目标通过） |

## 3. 边界与红线确认

- 非法正则语法（如 `[unclosed`）、未知标志（如 `x`）或重复标志（如 `ii`）均通过 `RegexResult<Regex>` 返回 `ok: false` 与非空 `error`，不触发进程退出。
- `regexFind` 与 `regexFindAll` 的 `start` / `end` 按 UTF-16 code unit 精确计算（如代理对 `😀` 计 2 码元、BMP 汉字计 1 码元），与 `@tynel/text` 索引语义保持一致。
- 经典灾难性回溯模式 `^(a+)+$` 面对 5000 个 `'a'` 加 `'!'` 在 RE2 线性时间引擎下毫秒级返回 `false`，无 ReDoS 风险。
- `TestS84GCVisibleRegexStdlib` 在 `GOGC=1 GOMAXPROCS=2` 下 40 轮 `regexFindAll` / `regexReplaceAll` / `regexSplit` 压测输出稳定为 `160`。
