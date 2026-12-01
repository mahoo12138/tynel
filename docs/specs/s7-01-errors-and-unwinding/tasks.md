# S7.1 任务清单

- [x] `S7.0` 固化新路线图（`ADR 0007`、`ROADMAP.md`、`docs/plans/stage-7.md`、更新兼容矩阵与语义索引）
- [x] 起草 `docs/language/semantics/errors.md` RFC 与 `S7.1` 规格文档
- [ ] 升级 `compiler/nir` 至 Schema `5`（`TypeError`、`OpNewError`、`OpThrow`、`OpTry`、`v4 → v5` 迁移与 `Verify` 校验）并补充单测
- [ ] 扩展 `bridge/tsgo/_adapter` 与 `compiler/frontend` 提取内置 `Error`、`new Error(...)`、`ThrowStatement` 与 `TryStatement` 事实
- [ ] 扩展 `compiler/capability` 与返回路径分析支持 `try`/`catch`/`finally`/`throw`，拒绝非 `Error` 抛出（`cap.throw-non-error`）
- [ ] 扩展 `compiler/lower` 降低 `OpNewError`、`OpThrow`、`OpTry` 与 `return`/`break`/`continue` 穿越 `finally` 的暂存语义
- [ ] 新增 `runtime/errors`（私有异常哨兵、`Error` 构造与未捕获退出码 `8`），纳入四目标 `CGO_ENABLED=0` 交叉编译
- [ ] 适配 Go Fork `toolchain/go/overlay/cmd/compile/internal/tynel` 并重编编译器与运行 Fork 单测
- [ ] 补充正向/负向/Node 差分/数据错误 `6` 隔离测试与 `GOGC=1` 压测，产出 `docs/validation/s7-01-errors-and-unwinding.md`
