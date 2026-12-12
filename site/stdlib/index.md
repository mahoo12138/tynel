# 内置标准库（`@tynel/*`）

Tynel 标准库版本为 **`tynel-stdlib/1`**，共包含 **17 个内置 `@tynel/*` 模块**与 **333 项 `tynel-native-abi/1` 原生绑定**。所有模块契约与副作用分类（`EffectPure`、`EffectAlloc`、`EffectIO`、`EffectClock`、`EffectProcess` 等）均编译期固化，可直接通过 `tynel doc --stdlib` 或 `tynel dump stdlib` 查阅完整签名。

## 全部 17 个模块清单

### 系统、I/O 与网络

| 模块 | 核心能力 |
| --- | --- |
| `@tynel/io` | UTF-8 标准输出/错误流（`writeStdout` / `writeStdoutLine` / `writeStderr`）与标准输入（`readStdinLine` / `readStdinAll` / `readStdinBytes`） |
| `@tynel/fs` | 同步 UTF-8 文件读写、目录遍历、元数据 `stat` 与删改，采用无异常扁平结果模型 `FsResult<T>`（携带 `ENOENT` / `EACCES` 等标准错误码） |
| `@tynel/path` | POSIX / 跨平台路径拼接、归一化与拆解（`join`、`dirname`、`basename`、`extname`、`SEP`） |
| `@tynel/process` | 命令行参数（`argCount` / `argAt`）、环境变量、退出码控制与子进程执行 |
| `@tynel/net` | 原生 TCP 与 HTTP 网络通信原语 |

### 异步、并发与时间

| 模块 | 核心能力 |
| --- | --- |
| `@tynel/async` | 结构化异步任务 `Task`、`TaskGroup`（等待与取消传播）与调度辅助原语 |
| `@tynel/sync` | 强类型 `Channel<T>`、`Select` 多路选择、`Mutex` 等 6 类同步原语及原子操作 |
| `@tynel/time` | 单调时钟（`monotonicMs` / `monotonicNs`）、Wall Clock（`nowUnixMs`）、`sleepMs`、严格 UTC / RFC 3339 历法与 `Timer` / `Ticker` |

### 数据结构、文本与编码

| 模块 | 核心能力 |
| --- | --- |
| `@tynel/collections` | 泛型动态切片 `List<T>`（单态化无 `any` 装箱）与值语义数组工具函数 |
| `@tynel/text` | 遵循 ECMA-262 UTF-16 语义的纯文本切片、查找、裁剪与重复函数 |
| `@tynel/bytes` | 可变原始字节缓冲区 `Bytes` 与二进制切片操作 |
| `@tynel/json` | 静态类型友好的 JSON 解析与序列化 |
| `@tynel/regex` | RE2 线性时间正则表达式引擎（同时支撑语言层 `/pattern/flags` 字面量） |
| `@tynel/encoding` | UTF-8、Base64 与 Hex 编解码 |
| `@tynel/crypto` | 加密哈希摘要与安全随机数原语 |
| `@tynel/math` | ECMA-262 binary64 数学常量与函数（完整处理 `-0` / `NaN` 边界） |

### 测试框架

| 模块 | 核心能力 |
| --- | --- |
| `@tynel/test` | 与 `tynel test` 配套的原生断言原语，支持子进程隔离测试与结构化 JSON 报告 |

## 快速示例

```ts
import { readStdinLine, writeStdout, writeStdoutLine } from "@tynel/io";
import { monotonicMs, sleepMs } from "@tynel/time";

function run(): void {
  const t0 = monotonicMs();
  writeStdout("输入内容: ");
  const line = readStdinLine();
  sleepMs(5);
  const elapsed = monotonicMs() - t0;

  if (line.ok && !line.eof) {
    writeStdoutLine(`收到: ${line.value}（耗时 ${elapsed}ms）`);
  }
}

run();
```

## 命令行生成最新 API 文档

```bash
# 导出全部 17 个内置标准库的完整 Markdown 文档
tynel doc --stdlib -o stdlib-api.md

# 查看单个模块文档
tynel doc @tynel/sync

# 导出机器可读的标准库清单快照
tynel dump stdlib
```
