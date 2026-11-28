# 任务清单：S6.7 分层跨平台交叉构建与 Stage 6 综合验收

- [x] S6.7.1 编写 `spec.md` 与 `tasks.md` 规格及验收清单
- [x] S6.7.2 将 `runtime/fs` 错误分类拆分为跨平台实现（`errno_unix.go`、`errno_windows_map.go`、`errno_windows.go`、`errno_other.go`）并补全单测
- [x] S6.7.3 在 `compiler/natives`、`compiler/stdlib`、`tools/toolchain/go.lock.json`、`tools/toolchain/prep.go` 与 `internal/toolchain` 落地 Tier 1 / Tier 2 目标矩阵契约
- [x] S6.7.4 透传 `Target` 至 `compiler/backend`、`internal/build`、`internal/backend/gofork`，实现 `tynel dump targets` 与 `build`/`run`/`build-ir` 分级目标校验及 `target.not-host-runnable` 拒绝
- [x] S6.7.5 刷新三份黄金快照并更新/新增跨平台交叉编译、二进制格式与零 cgo 验证及 Stage 6 新用户端到端集成测试
- [x] S6.7.6 编写 `docs/reference/tooling.md`、`docs/reference/targets.md`，更新 `docs/reference/cli.md` 与 `docs/reference/build-identity.md`
- [x] S6.7.7 运行全量本地验证（`--test-fork`、`./tools/test`、`./bridge/go/check`、`./bridge/tsgo/check`、`./tools/build`）并提交 S6.7 实现代码
- [x] S6.7.8 执行 `./tools/clean-build`、`./tools/independent-run` 与真实 CLI 四目标烟测，撰写 `docs/validation/stage-6-tooling.md` 并完成 Stage 6 收口提交
