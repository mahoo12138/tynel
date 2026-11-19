# S4.5 `@tynel/path` 与 `@tynel/fs` 基础切片任务清单

- [x] 1. `compiler/natives`：扩展 `TypePattern` 支持 `PatternObject`（严格字典序字段与嵌套解析），注册 `12` 条 `tynel.path.*`（`EffectPure`）与 `13` 条 `tynel.fs.*`（`EffectIO` / `EffectProcess`）绑定（总计 `92` 条），更新 `native-abi-v1.json` 与 `natives_test.go`。
- [x] 2. `compiler/nir`、`compiler/frontend` 与 `compiler/merge`：完善 `MatchNativePattern`、`InferNativeTypeParams`、`InstantiateNativePattern`、`patternToFrontendType` 对 `PatternObject` 的递归支持，补充 `verify_test.go` 结构化 `OpNative` 校验。
- [x] 3. `compiler/stdlib` 与 `compiler/lower`：扩展 `ExportConstant` 字符串常量与 `lowerStdlibConst`，新增 `declarations/path.d.ts`（`15` 项）与 `declarations/fs.d.ts`（`16` 项）并注册 `@tynel/path` / `@tynel/fs`，升级 `stdlib_test.go` 校验字符串常量与接口展开。
- [x] 4. `bridge/go/support` 与 `bridge/go/gc`：实现 POSIX 对齐的 UTF-16 纯词法 `tynelPath*` 助手与显式错误返回 `tynelFs*` 助手（含 `EINVAL`/`ENOENT`/`EACCES`/`EISDIR`/`ENOTDIR`/`EFBIG` 映射）；在 `tynel_bridge.go` 注册路径纯原语并生成基于 NIR `info.fields` 的静态 Go IR 结果对象包装，重编 `./bridge/go/build`。
- [x] 5. 测试与验收：新增 `bridge/go/testdata/native-path-fs.nir.json` 接入 `bridge/go/check` 第 `22` 项；新增 `tests/source/testdata/path.ts`（含 Node 22 `node:path/posix` 对照）、负向错误用例、`GOGC=1` 压力测试与 `cmd/tynel/stdlib_test.go` 真实文件系统正/逆向回归。
- [x] 6. 文档与收口：同步 `stage-4.md`、矩阵/语义/参考文档及新建 `docs/validation/s4-05-path-fs-modules.md`，通过格式化、空白、站内相对链接与全量串行验证。
