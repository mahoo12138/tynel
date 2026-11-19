# S4.5 `@tynel/path` 与 `@tynel/fs` 实施规格

> 状态：已实现并验证（2026-11-19）
> 依赖：S4.1 `@tynel/math` 与 Native ABI 基础（`51dc1eb`）、S4.2 `@tynel/text` 基础切片（`a82c1b7`）、S4.3 `@tynel/process` 与 `@tynel/io`（`6e89e4f`）、S4.4 `@tynel/collections` 基础切片（`57b0065`）
> 目标小节：[Stage 4 实施计划](../../plans/stage-4.md) S4.5「`@tynel/path` 与 `@tynel/fs`」

## 1. 目标

在已验证的 `@tynel/*` 虚拟模块与 `tynel-native-abi/1` 契约基础上，交付两个系统基础标准库模块：

- **`@tynel/path`**：对齐 POSIX / Node `node:path` 词法规则的纯路径处理库（含 UTF-16 code unit 语义与结构化 `parse` / `format`）；
- **`@tynel/fs`**：无异常、带显式扁平结果对象（`FsResult<T>` 与 `FsStatus`）的受控同步 UTF-8 文本、目录与元数据文件系统接口。

```ts
import { SEP, join, normalize, parse, format, type ParsedPath } from "@tynel/path";
import {
  type FsResult,
  type FsStatus,
  type FsStat,
  cwd,
  writeTextFile,
  readTextFile,
  stat,
  readDir,
  remove,
} from "@tynel/fs";

const dir = join("/tmp", "tynel-demo");
const p: ParsedPath = parse(normalize(dir + SEP + "sub/../note.txt"));
const full = format(p);
const st: FsStatus = writeTextFile(full, "hello");
if (st.ok) {
  const txt: FsResult<string> = readTextFile(full);
  if (txt.ok) {
    console.log(txt.value);
  }
}
```

必须满足以下契约：

1. **命名空间、导出边界与类型契约**：
   - `@tynel/path` 导出 `15` 个成员：`2` 个编译期字符串常量（`SEP = "/"`、`DELIMITER = ":"`）、`1` 个 `TypeOnly` 透明接口（`ParsedPath`）和 `12` 个纯函数（`join`、`joinAll`、`normalize`、`isAbsolute`、`dirname`、`basename`、`basenameWithoutExt`、`extname`、`relative`、`resolveFrom`、`parse`、`format`）；
   - `@tynel/fs` 导出 `16` 个成员：`3` 个 `TypeOnly` 透明接口（`FsStatus`、`FsStat`、`FsResult<T>`）和 `13` 个同步函数（`readTextFile`、`writeTextFile`、`appendTextFile`、`exists`、`stat`、`readDir`、`mkdir`、`mkdirAll`、`remove`、`removeAll`、`rename`、`copyFile`、`cwd`）；
   - 类型导出（`ParsedPath`、`FsStatus`、`FsStat`、`FsResult`）必须以 `import type` 或内联 `type` 导入，值导入漏写 `type` 由 `compiler/modules` 按 `module.type-import` 拒绝；它们是透明纯数据结构，不加私有品牌，可直接传参、返回、存入数组/`List` 并在用户泛型函数中搭配 `FsResult<T>` 使用。
2. **`@tynel/path` POSIX 词法契约（`EffectPure`）**：
   - 全部 `@tynel/path` 函数为纯词法计算，不读写进程当前工作目录或磁盘，操作作用于 UTF-16 code unit（保留非 ASCII 与孤立代理项码元）：
     - `join(a, b)` 与 `joinAll(parts)`：对齐 `path.posix.join`（空输入返回 `"."`，`a + "/" + b` 后按 POSIX `normalize` 折叠，尾斜杠规则一致）；
     - `normalize(p)`：对齐 `path.posix.normalize`（空输入返回 `"."`，保留相对前导 `..` 与末尾 `/`）；
     - `isAbsolute(p)`：`p` 以 `"/"` 开头返回 `true`；
     - `dirname(p)`、`basename(p)`、`basenameWithoutExt(p, ext)`：对齐 `path.posix.dirname` 与 `path.posix.basename`（含 `basename(".txt", ".txt") === ""`、`dirname("") === "."`）；
     - `extname(p)`：对齐 `path.posix.extname`（`.bashrc` 返回 `""`、`a.` 返回 `"."`、`..a` 返回 `".a"`、`.a.b` 返回 `".b"`）；
     - `relative(from, to)`：纯词法相对路径计算——当两者同为绝对路径，或同为不回溯越过当前根的相对路径时，与 `path.posix.relative` 结果完全一致；混合绝对/相对或 `from` 回溯超根时保持纯函数行为不读取 `cwd`（统一归化后若无法纯消去则回退为规范化目标路径）；
     - `resolveFrom(base, target)`：纯词法基于显式 `base` 解析 `target`（若 `target` 以 `"/"` 开头则忽略 `base` 并规整去除非根尾斜杠，否则拼接并规整，等价于带显式基目录的 `path.posix.resolve`）；
     - `parse(p)` 与 `format(parsed)`：严格对齐 `path.posix.parse` 与 `path.posix.format`。
3. **`@tynel/fs` 显式扁平结果模型（无异常）**：
   - **永不抛出未捕获异常，也不因 `ENOENT` / `EACCES` / `EEXIST` / `EISDIR` 等文件系统条件触发状态 `6` 进程终止**；
   - 成功时返回 `ok: true`、`code: ""`、`error: ""` 与具体 `value`；失败时返回 `ok: false`、`code`（便携式 POSIX 错误码 `"ENOENT"` / `"EACCES"` / `"EPERM"` / `"EEXIST"` / `"EISDIR"` / `"ENOTDIR"` / `"ENOTEMPTY"` / `"EINVAL"` / `"EFBIG"` / `"EIO"`）、非空 `error` 文本与安全非空零值 `value`（`string` 为 `""`、`boolean` 为 `false`、`string[]` 为空切片、`FsStat` 为新分配 `{ isFile: false, isDir: false, size: 0 }`，确保无 nil 解引用）；
   - 输入校验：任一路径为空 `""` 或包含 `NUL`（`\u0000`）时，返回 `ok: false, code: "EINVAL"`；`readTextFile` 对超过 `64 MiB` 的大文件返回 `ok: false, code: "EFBIG"`；
   - `readTextFile` / `writeTextFile` / `appendTextFile` 使用 UTF-8 编码读写文本文件（`0o644` 新建权限），`mkdir` / `mkdirAll` 使用 `0o755` 权限；
   - `exists(p)` 区分「不存在」（`ok: true, value: false`）与「底层权限或路径非法错误」（`ok: false, code: "EACCES" | "ENOTDIR" | "EINVAL"`）；
   - `readDir(p)` 返回目录条目名（不含 `.` / `..`）按字典序排序的独立 `string[]`，与 Go `os.ReadDir` 顺序一致；
   - `copyFile(src, dst)` 在打开 `src` 且确认非目录后再创建/覆写 `dst`，避免因误传目录或缺失源文件先破坏已有 `dst`；
   - `cwd()` 归类为 `EffectProcess`，读取进程当前工作目录 `os.Getwd()`。

## 2. 非目标

- 不引入阻塞式文件流句柄、异步 Promise / `async` 调度或文件监听。
- 不在本切片开放二进制字节缓冲（`Uint8Array` / `readBytes` / `writeBytes`），`readTextFile` 只负责文本（留待后续专有字节切片）。
- 不新增真两分支判别联合 `{ ok: true } | { ok: false }` 与语言级异常 `throw` / `try`。
- 路径规范继续限定在已验证目标 `darwin/arm64`（POSIX 语义）；环境变量、子进程派生与时钟属于其他切片。

## 3. 基础设施扩展

### 3.1 `compiler/natives`

- 新增结构化对象模式 `PatternObject`（`"object{field1:pat1,field2:pat2,...}"`，要求字段按字典序排列、非空、无重复，且字段类型非 `void`），扩展 `pattern.go` 的 `ParsePattern` 复用平衡逗号分割；
- `ParamSpecs` / `ResultSpec` 复用现有 `TypePattern` 管线（`compiler/nir`、`compiler/frontend`、`compiler/merge`、`compiler/stdlib` 统一消费 `PatternObject`）；
- 新增 `25` 条绑定（`12` 条 `tynel.path.*` 为 `EffectPure`，`12` 条 `tynel.fs.*` 为 `EffectIO`，`tynel.fs.cwd` 为 `EffectProcess`），使 `tynel-native-abi/1` 绑定总计达到 `92` 条。

### 3.2 `compiler/stdlib`

- 扩展 `Export.StringValue` 支持编译期字符串常量（`SEP = "/"`、`DELIMITER = ":"`），同步更新 `hashModule` 与 `lower.lowerStdlibConst`；
- 新增嵌入式声明文件 `declarations/path.d.ts`（`15` 项导出）与 `declarations/fs.d.ts`（`16` 项导出）；
- 扩展 `stdlib_test.go`：验证字符串常量、`export interface` 结构化类型定义以及嵌套接口在 `tsTypeToPattern` 中的展开校验。

### 3.3 `bridge/go/support` 与 `bridge/go/gc`

- `support.go` 实现 UTF-16 纯词法路径函数 `tynelPath*`（严格匹配 POSIX / Node 规则）以及带 `os` / `syscall.Errno` 映射的文件系统函数 `tynelFs*`（返回多值由 bridge 装入对应的 NIR 结果结构体，避免 Go 结构体字段手写排序漂移）；
- `tynel_bridge.go`：
  - 将标量 / 字符串 / 切片返回的 `@tynel/path` 函数（除 `parse`/`format` 外 `10` 项）直接接入 `nativeSupportMap`；
  - 对返回或接受复合 NIR `object` 的绑定（`tynel.path.parse`、`tynel.path.format`、`FsStatus`、`FsResult<string>`、`FsResult<bool>`、`FsResult<string[]>`、`FsResult<FsStat>`）惰性生成静态类型 Go `*ir.Func` 包装，通过 `ir.NewAssignListStmt(pos, ir.OAS2, ...)` 接住支持函数多返回值并用 `ONEW` / `ODOT` 写入对应 `info.fields[...]`（含失败时为 `FsResult<FsStat>` 分配非空零值 `FsStat`），无任何 `any` 装箱。

## 4. 测试与验收计划

1. **包级单元测试**：`compiler/natives`（`92` 条绑定、`PatternObject` 正反向解析、快照契约）、`compiler/stdlib`（`path` 与 `fs` 声明双向校验）、`compiler/nir`（`OpNative` `PatternObject` 返回与参数核对）、`compiler/frontend`/`merge`/`lower`。
2. **Bridge 独立夹具**：新增 `bridge/go/testdata/native-path-fs.nir.json` 接入 `./bridge/go/check` 第 `22` 项（含 `@tynel/path` `parse`/`format` 与 `@tynel/fs` 写入/读取/缺失文件 `ENOENT`）。
3. **源码回归与 Node 22 对照（`tests/source`）**：
   - `tests/source/testdata/path.ts` 与 Node 22 `node:path/posix` loader 逐字节对照（覆盖 `SEP`/`DELIMITER`、`join`/`joinAll`、`normalize`、边界 `dirname`/`basename`/`basenameWithoutExt`/`extname`、`relative`、`resolveFrom`、`parse`/`format` 及 UTF-16 中文路径）；
   - `tests/source/testdata/errors/` 新增 `path-format-bad.ts`、`path-sep-fn.ts`、`fs-forge-status.ts`（如有）或类型/能力限制用例（`import { ParsedPath }` 缺 `type`、传非字符串给 `join`、将 `readTextFile` 当函数值、`fs.readFileSync` 未知调用）。
4. **CLI、真实文件系统边界与 GC 压力测试（`cmd/tynel/stdlib_test.go`）**：
   - 在隔离临时目录验证全部 `@tynel/fs` 操作（`cwd`、`mkdir`/`mkdirAll`、`writeTextFile`/`appendTextFile`/`readTextFile` 含中文与 emoji、`exists`、`stat`、`readDir` 排序、`copyFile` 隔离与错误保护、`rename`、`remove`、`removeAll`）；
   - 验证显式错误边界（缺失文件 `ENOENT`、非空目录 `remove` 失败 `ENOTEMPTY`/`EEXIST`、空路径/含 NUL 返回 `EINVAL`、只读文件/目录 `chmod 0o000`/`0o500` 触发 `EACCES`、向目录路径 `readTextFile` 触发 `EISDIR`、对普通文件 `readDir` 触发 `ENOTDIR`、不存在父目录写文件 `ENOENT`，全部 `ok === false` 且进程以 `0` 正常处理，不崩溃不退出 `6`）；
   - 多文件共享 `ParsedPath`、`FsStatus`、`FsStat`、`FsResult<T>` 及用户泛型包装函数，以及 `import { FsStatus }` 漏写 `type` 触发 `module.type-import`。
   - 运行 `TestGCVisiblePathFs`（`GOGC=1`、`GOMAXPROCS=1` 反复 `parse`/`format` 与 `FsResult` / `readDir` 分配）。

## 5. 收口与文档

完成实现及全量串行验证后，更新 [stage-4.md](../../plans/stage-4.md)、[compatibility.md](../../language/compatibility.md)、[support.md](../../reference/support.md)、[lowering.md](../../reference/lowering.md)、[nir.md](../../reference/nir.md)、[bridge.md](../../reference/bridge.md)、[semantics/README.md](../../language/semantics/README.md)、[README.md](../../../README.md) 及新建 `docs/validation/s4-05-path-fs-modules.md`。
