# S4.5 验收：`@tynel/path` 与 `@tynel/fs`

> 验证日期：2026-11-19（本地实际运行时间，不是 Git 提交时间）
> 目标：darwin/arm64
> 关联：[Stage 4 计划](../plans/stage-4.md)、[S4.5 实施规格](../specs/s4-05-path-fs-modules/spec.md)、[S4.5 任务清单](../specs/s4-05-path-fs-modules/tasks.md)、[兼容性矩阵](../language/compatibility.md)、[操作支持表](../reference/support.md)

## 1. 范围

本轮实现并验证 `@tynel/path` 与 `@tynel/fs` 标准库切片，以及无异常显式错误返回模型：

- `compiler/natives`：扩展 `TypePattern` 支持有序嵌套 `PatternObject`（`object{field:pat,...}`），保留既有 `67` 项绑定不变，追加 `12` 条 `tynel.path.*`（`EffectPure`）与 `13` 条 `tynel.fs.*`（`EffectIO` / `EffectProcess`）绑定，总计 `92` 条（`native-abi-v1.json`）；
- `compiler/nir`、`compiler/frontend` 与 `compiler/merge`：`MatchNativePattern`、`InferNativeTypeParams`、`InstantiateNativePattern`、`patternToFrontendType` 与 `verify_test.go` 支持结构化对象原语校验；
- `compiler/stdlib` 与 `compiler/lower`：支持 `ExportConstant` 编译期字符串常量（`SEP = "/"`、`DELIMITER = ":"` -> `nir.String(...)`），新增 `declarations/path.d.ts`（`15` 项）与 `declarations/fs.d.ts`（`16` 项），更新 `stdlib_test.go` 双向校验泛型/非泛型接口展开与字符串常量；
- `bridge/go/support` 与 `bridge/go/gc`：在 `support.go` 实现 UTF-16 纯词法 `tynelPath*`（严格匹配 POSIX / Node 规则）与 UTF-8 `tynelFs*`（含空路径/`NUL` -> `EINVAL`、`64 MiB` 上限 -> `EFBIG` 与便携式 POSIX `Errno` 映射）；`tynel_bridge.go` 对标量/切片路径函数走 `nativeSupportMap`，对对象参数/返回原语惰性生成静态类型 `*ir.Func` 包装（`OAS2` 多值接续 + `ONEW`/`ODOT` 写入 `info.fields`，失败时 `FsResult<FsStat>` 仍分配非空零值 `FsStat`）。

## 2. Native ABI 与 NIR 形状

```zsh
# 查看 Native ABI 快照中的绑定总计数（期望 92 项）。
go run ./cmd/tynel dump natives | grep -c '"id": "tynel\.'

# 导出 path.ts 经过验证的 NIR。
go run ./cmd/tynel dump nir tests/source/testdata/path.ts
```

`path.ts` 中 `parse("/a/b/笔记.md/")` 降成的 NIR `OpNative` 节点：

```json
{
  "op": "native",
  "function": "tynel.path.parse",
  "args": [
    {
      "op": "string",
      "value": "/a/b/笔记.md/"
    }
  ]
}
```

## 3. 原生执行、Bridge 夹具、GC 压力与 Node 22 对照

```zsh
# 验证独立手工 NIR 原生夹具（第 22 项覆盖 native-path-fs.nir.json）。
./bridge/go/build && ./bridge/go/check

# 验证 path 正向回归、Node v22.14.0 ESM loader 对照、GOGC=1 压力测试与全部负向用例。
go test -p 1 -count=1 -v ./tests/source -run 'TestManifest$|TestPrograms/path$|TestNodeReference/path$|TestGCVisiblePathFs$|TestErrors/(path-|fs-)'
```

实际验证结果：

- `./bridge/go/check` 第 `22` 项 `PASS native path 词法与 fs 显式结果语义` 通过（覆盖 `join_all`、`normalize`、`parse`/`format`、`extname`、`relative`、`mkdir_all`、`write_text_file`、`append_text_file`、`read_text_file` UTF-8 中文、`stat`、`read_dir` 排序、缺失文件 `ENOENT`、`exists` 与 `remove_all`）；
- `TestPrograms/path` 与 `TestNodeReference/path`（`Node v22.14.0` + `@tynel/path` ESM hook）逐字节一致，覆盖 `SEP` / `DELIMITER`、空路径与 `.`/`..`/尾斜杠规整、`.bashrc` 与 `..a` 扩展名规则、UTF-16 中文路径、对象字面量传入 `format` 以及实参从左到右求值顺序；
- `TestGCVisiblePathFs`（`GOGC=1`、`GOMAXPROCS=1`）连续 `400` 轮执行 `parse`/`format`、`writeTextFile`/`readTextFile`/`stat`/`readDir` 并回收临时目录后稳定输出 `17200`。

## 4. 负向诊断、真实文件系统边界与多文件回归

```zsh
# 验证跨模块 ParsedPath / FsResult<T> / FsStatus / FsStat、权限边界与漏写 type 拒绝。
go test -p 1 -count=1 -v ./cmd/tynel -run 'TestStdlibPathAndFsMultiFileCLI$'
```

实际结果：

| 用例 | 退出状态 | 阶段 / 来源 | 诊断或行为 |
| --- | --- | --- | --- |
| `errors/path-bad-arg.ts` | 1 | `frontend` | `TS2345`：`join(1, "b")` 拒绝非 string 实参 |
| `errors/path-bad-format.ts` | 1 | `frontend` | `TS2739`：`format({ root: "/" })` 拒绝缺少 `ParsedPath` 必填字段 |
| `errors/path-function-value.ts` | 3 | `capability` | `cap.unsupported-syntax`：原生函数 `parse` 不能直接作一等函数值 |
| `errors/fs-function-value.ts` | 3 | `capability` | `cap.unsupported-syntax`：原生函数 `readTextFile` 不能直接作一等函数值 |
| `errors/fs-global.ts` | 1 | `frontend` | `TS2304`：未导入 `@tynel/fs` 时拒绝全局 `fs` |
| `errors/fs-print-result.ts` | 3 | `capability` | `cap.bad-console-call`：拒绝直接打印 `FsResult<string>` 对象 |
| 多文件 + 用户泛型 `unwrapOr<T>` + `import { FsStatus }` | 0 / 1 | `cli` / `modules` | 多文件读写、中文/emoji 追加、`stat`、`readDir` 排序、副本拷贝均通过；漏写 `type` 按 `module.type-import` 退出 `1` |
| `ENOENT` / `EEXIST` / `ENOTEMPTY` / `EISDIR` / `ENOTDIR` / `EINVAL` / `EACCES` | 0 | `runtime` | 缺失文件、非空目录 `remove`、目录当文件读、文件当目录列、空路径/含 NUL、`copyFile` 误传目录/缺失源不破坏目标、`chmod` 只读/无权访问全部返回 `ok: false` 与对应 `code`，进程不崩溃且不退出 `6` |

## 5. 全量验收命令与结果

```zsh
# 检查代码格式、空白字符与文档站内相对链接。
gofmt -l compiler internal cmd bridge/go/support bridge/go/gc bridge/tsgo/_adapter bridge/tsgo/consumer tests
git diff --check

# 严格串行重编并验证 bridge、前端适配消费者与全量 23 个 Go 包。
./bridge/go/build && ./bridge/go/check && ./tools/toolchain/prep --frontend-only && ./bridge/tsgo/check && go test -p 1 -count=1 ./compiler/... ./cmd/... ./internal/... ./tests/...
```

实际结果：

- `gofmt -l` 与 `git diff --check` 无输出，文档站内相对链接检查通过；
- `./bridge/go/check` 全部 `22` 项检查通过；
- `./tools/toolchain/prep --frontend-only && ./bridge/tsgo/check` 全部通过；
- 全量 `23` 个 Go 测试包全部通过。
