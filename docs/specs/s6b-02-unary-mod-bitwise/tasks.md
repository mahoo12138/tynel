# S6B.2 任务清单

- [x] 提交 `S6B.1` 并落盘 `S6B.2` 规格与任务清单
- [x] 在 `compiler/nir` 扩展 `OpUnary`（`-` / `~`）与 `%` / 32 位位运算二元操作并补齐单测
- [x] 在 `compiler/capability` 与 `compiler/lower` 支持变量 `-x`/`+x`/`~x`、`%`、位运算与 `%=`/`&=`/`|=`/`^=`/`<<=`/`>>=`/`>>>=` 复合赋值
- [x] 在 `runtime/tynelrt/mathops.go` 与 `bridge/go/support/support.go` 实现 ECMA-262 语义辅助并补齐单测
- [x] 适配 Go Fork 后端 `toolchain/go/overlay/cmd/compile/internal/tynel` 并重编与运行 `--test-fork`
- [x] 补充正向/负向端到端测试、更新受影响的旧负向测试并运行全量验证与产出验证报告
