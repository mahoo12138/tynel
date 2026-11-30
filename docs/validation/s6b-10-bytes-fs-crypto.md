# S6B.10 验收报告：`@tynel/bytes`、`@tynel/fs` 扩展与 `@tynel/crypto`

> 日期：2026-11-30
> 关联规格：[spec.md](../specs/s6b-10-bytes-fs-crypto/spec.md)、[tasks.md](../specs/s6b-10-bytes-fs-crypto/tasks.md)
> 关联决策：[ADR 0006](../decisions/0006-bootstrap-readiness-language-and-stdlib.md)、[Stage 6B 实施计划](../plans/stage-6b.md)

## 1. 交付摘要

1. **标准库与 Native ABI 扩展（零破坏）**：
   - `tynel-stdlib/1` 从 `9` 个模块扩充至 **`11` 个模块**（新增 `@tynel/bytes` 18 项导出、`@tynel/crypto` 3 项导出，扩展 `@tynel/fs` 从 16 项至 21 项导出）。
   - `tynel-native-abi/1` 从 `155` 项扩充至 **`179` 项绑定**（`direct=112`、`object=30`、`collection=37`；新增 `@tynel/bytes` 16 项、`@tynel/fs` 5 项、`@tynel/crypto` 3 项）。
   - 已刷新黄金快照：`compiler/stdlib/testdata/stdlib-v1.json`、`compiler/natives/testdata/native-abi-v1.json`、`internal/toolchain/testdata/toolchain.golden.json`。
2. **`Bytes` 不变品牌类型全链路支持**：
   - 前端与编译器：`bridge/tsgo/_adapter/facts.go` 识别 `@tynel/bytes` 的 `Bytes` 类型；`compiler/{frontend,merge,nir,capability,lower,docgen}` 全链路支持 `KindBytes` / `TypeKindBytes` / `PatternBytes` 与 `===`/`!==` 指针身份比较，拒绝 `{}` 伪造（TS2741）、`console.log(b)`（`cap.bad-console-call`）与方法语法（TS2339）。
   - 运行时与 Go Fork：新增 `runtime/bytes/`（`*rtbytes.Buffer` 仅持有 `data []byte`，完全对 Go GC 可见，零 `any`、零反射、零 `unsafe`）、`runtime/crypto/`（纯 Go `crypto/sha256`，零 CGO），扩展 `runtime/fs/`（`ReadBytesFile`、`WriteBytesFile`、`Realpath`、`SymlinkTarget`、`MakeTempDir`）与 `bridge/go/support/support.go`；Go Fork `toolchain/go/overlay/cmd/compile/internal/tynel/{types.go,natives.go,tynel_test.go}` 注册 `*tynelBytes` 与 24 个原生绑定（零 `src/runtime` 补丁）。
3. **端到端回归与 GC 压力测试**：
   - 正向用例：`tests/source/testdata/bytes-crypto.ts`（覆盖 `@tynel/bytes` 全部 16 项函数、`Bytes` 引用身份、`U32` 大小端编解码与 `@tynel/crypto` 标准 SHA-256 向量）。
   - GC 压测：`tests/source/testdata/gc-visible-bytes-crypto.ts`（`TestGCVisibleBytesCrypto`，在 `GOGC=1 GOMAXPROCS=1` 下高频验证 `Bytes`、`BytesResult`、`sha256Bytes`、`makeTempDir`/`writeBytesFile`/`readBytesFile`/`realpath` 对 Go GC 指针可见性）。
   - 负向用例：`tests/source/testdata/errors/{bytes-forge.ts,bytes-print.ts,bytes-method.ts}`。

## 2. 实测验证结果

| 验证项 | 命令 | 结果 |
| --- | --- | --- |
| 运行时 13 包单元测试 | `go test -count=1 ./runtime/...` | 通过（13/13 包，含 `runtime/bytes`、`runtime/crypto`、`runtime/fs` 新增单测） |
| 四目标零 CGO 交叉编译 | `CGO_ENABLED=0 GOOS=<os> GOARCH=<arch> go build ./runtime/bytes ./runtime/crypto ./runtime/fs` | 通过（`darwin/arm64`、`linux/arm64`、`linux/amd64`、`windows/amd64` 全过） |
| 前端适配包同步与 Go Fork 构建单测 | `./tools/toolchain/prep --frontend-only && ./tools/toolchain/build-fork && ./tools/toolchain/build-fork --test-fork` | 通过（9/9 Fork 单测全绿，含 179 项 Native ABI 完整性校验） |
| 全仓库 Go 测试套件 | `go test -count=1 ./compiler/... ./internal/... ./runtime/... ./cmd/... ./tests/...` | 通过（45/45 可测包全绿：compiler 18、internal 11、runtime 13、cmd/tynel 1、tests 2） |
| 前端桥接门禁 | `./bridge/tsgo/check` | 全部通过 |
| 后端桥接门禁 | `./bridge/go/check` | 26/26 PASS |
| 空白与补丁卫生检查 | `git diff --check` | 退出码 0（无告警） |

注：本机环境未安装 `node`，`TestNodeReference` 按测试框架规则跳过，Node 22 `@tynel/bytes` 与 `@tynel/crypto` ESM loader 桩已同步写入 `tests/source/source_test.go` 与 `tests/source/reference.json`。
