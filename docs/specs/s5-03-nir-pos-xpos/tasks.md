# S5.3 任务清单：NIR `Pos` → Go `src.XPos` 源码位置映射

> 关联规格：[spec.md](./spec.md)

- [x] 1. 在 `toolchain/go/overlay/cmd/compile/internal/tynel/goir_adapter.go` 扩展 `src.PosBase` / `src.PosTable` / `src.XPos` 与 `fn.Endlineno` 隔离封装，并在 `nir.go` 补充 `nirPos` 与 `debugInfo` 解码字段
- [x] 2. 新增纯标准库 `toolchain/go/overlay/cmd/compile/internal/tynel/pos.go`，实现确定性路径规范化（公共目录剥离）、`*irPosBase` 去重缓存、合法性校验/回退、`funcPos` / `funcEndPos` 与带位置的 `posError`
- [x] 3. 更新 `inject.go`、`types.go`、`lower.go`，将真实 `src.XPos` 贯穿函数、参数、`Endlineno`、语句、表达式及编译期坏 NIR 报错，保持共享合成助手（`collections.go`、`natives.go`、`injectMain`）使用 `irDefaultPos()`
- [x] 4. 更新 `toolchain/go/patches/manifest.json`、`tools/toolchain/go.lock.json`、`internal/archtest/arch_test.go` 与 `internal/release/release.go` 注册并守卫 `pos.go`
- [x] 5. 补充单元测试与端到端回归：`tynel_test.go`（路径规范化、`PosTable` 往返、负/零/超大行列回退）、`bridge/go/check`（非法 `Pos` 容错与带 `Pos` 坏 NIR 定位）、`tests/native` 与 `tests/source`（单文件、多文件合并、泛型单态化 `objdump` 行号验证与跨目录/回放逐字节一致）
- [x] 6. 串行执行全量验证（`gofmt`、`prep`、`build-fork --verify-patches`、`build-fork`、`build-fork --test-fork`、`bridge/go/check`、`tools/build && bridge/tsgo/check`、`tools/test`、本地 `tools/package` 打包与搬移），记录 `docs/validation/s5-03-nir-pos-xpos.md` 并同步文档
