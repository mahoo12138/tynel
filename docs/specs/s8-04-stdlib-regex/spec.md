# S8.4 规格说明：`@tynel/regex` 线性时间正则引擎

## 1. 目标与边界

本节点新增第 15 个内置标准库模块 `@tynel/regex`，提供基于 RE2 语义（Go `regexp`）的线性时间正则表达式能力，从架构上杜绝灾难性回溯（ReDoS），并保持与 `@tynel/text` 一致的 UTF-16 code unit 偏移语义。

- 新增 10 项 `tynel.regex.*` 原生绑定（`tynel-native-abi/1` 总数由 225 增至 235）；
- 新增 `compiler/stdlib/declarations/regex.d.ts`（导出 `Regex`、`RegexResult<T>`、`RegexMatch` 与 10 个函数，共 13 项导出）；
- `Regex` 为不可变值对象（`{ readonly _regexBrand: string; readonly _pattern: string }`），运行时内部维护有界并发安全编译缓存，零句柄泄漏、100% Go GC 可见；
- 语法错误或非法标志一律通过 `RegexResult<Regex>` 返回 `ok: false` 与非空 `error`，不抛未受控异常。

## 2. 导出 API 契约

| 函数 | Native ID | 说明 |
| --- | --- | --- |
| `regexCompile(pattern)` | `tynel.regex.compile` | 按 RE2 语法编译正则，返回 `RegexResult<Regex>` |
| `regexCompileWithFlags(pattern, flags)` | `tynel.regex.compile_with_flags` | 按标志（`i`/`m`/`s`）编译正则，拒绝未知或重复标志 |
| `regexPattern(re)` | `tynel.regex.pattern` | 返回编译后的规范模式字符串 |
| `regexTest(re, input)` | `tynel.regex.test` | 判断输入字符串是否存在匹配 |
| `regexFind(re, input)` | `tynel.regex.find` | 返回首个 `RegexMatch`（UTF-16 `start`/`end` 与 `groups`） |
| `regexFindAll(re, input, limit)` | `tynel.regex.find_all` | 返回最多 `limit` 个非重叠 `RegexMatch`（`< 0` 表示全部） |
| `regexReplace(re, input, replacement)` | `tynel.regex.replace` | 仅替换首个匹配（支持 `$1`/`$$` 捕获组展开） |
| `regexReplaceAll(re, input, replacement)` | `tynel.regex.replace_all` | 替换全部非重叠匹配（支持 `$1`/`$$` 捕获组展开） |
| `regexSplit(re, input, limit)` | `tynel.regex.split` | 按正则拆分字符串（`limit <= 0` 返回全部） |
| `regexEscape(literal)` | `tynel.regex.escape` | 转义所有正则元字符 |
