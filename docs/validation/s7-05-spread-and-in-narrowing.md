# S7.5 验证与验收报告：数组与对象展开（`spread`）与 `in` 缩窄

## 1. 交付范围与架构结论

S7.5 实现了静态形状下的数组/元组展开、对象浅拷贝与覆盖展开、调用点展开（尾部 `...rest` 与定长元组摊平）以及 `"prop" in obj` 属性存在性与控制流缩窄。

- **零 NIR Schema / Go Fork / 运行时改动**：数组展开直接复用既有 NIR Schema `5` 中的 `OpNative("tynel.collections.array_concat")` 与 `OpNative("tynel.collections.array_append")`，对象展开复用 `OpObject` 与 `OpSelect`，`in` 缩窄复用 `OpIs`、`OpUnwrap` 与短路 `OpShort`；`runtime/` 与 Go Fork overlay 零新增文件，工具链锁文件与黄金快照保持不变。
- **前端与事实层**：
  - `bridge/tsgo/_adapter/facts.go` 新增 `SpreadAssignment` 提取、`ast.KindInKeyword` → `"in"`、`refineBinaryType("in")` 及调用点 `hasSpread` 标记。
  - `compiler/frontend/{facts.go,validate.go}` 新增 `Call.HasSpread`，在含展开实参的调用上跳过原始按位实参计数校验，交由能力检查与降低器在语法骨架上核对。
- **能力检查与降低器**：
  - `compiler/capability/spread_in.go` 与 `compiler/capability/{capability.go,syntax_modules.go,classes.go,switch_union.go}` 开放数组/元组/对象/调用点展开与静态字符串键的 `"prop" in obj`，并继续拒绝动态键 `k in obj`、标量/数组上的 `in`、向 `console.log` 或标准库原生函数展开传参。
  - `compiler/lower/spread_in.go` 与 `compiler/lower/{lower.go,syntax_modules.go,switch_union.go}` 实现 `arraySpreadBuilder`（单段 `[...xs]` 同样走 `array_concat([], xs)` 保证引用隔离，异质元素向上转型走 `OpWhile` + `array_append`）、`lowerTupleSpread`、`objectLiteralSpreadAs`（严格从左到右求值、保留被覆写项副作用、可选源属性覆写已有字段走 `OpSelect` 守卫）、`lowerCallArgsWithSpread`（支持定长元组摊平与跨固定/rest 边界）及 `lowerInExpr`。

## 2. 自动化验证矩阵

| 验证项 | 命令 | 结果 |
| --- | --- | --- |
| S7.5 专项端到端（数组/元组展开、对象展开、调用点展开、`in` 缩窄、跨模块、`GOGC=1`、负向拒绝） | `go test -v -count=1 ./tests/source -run 'TestS75'` | 7/7 通过（含 8 项负向子用例） |
| 编译器、运行时与架构守卫全量单元测试 | `go test -count=1 ./compiler/... ./runtime/... ./internal/toolchain ./internal/archtest` | 全部通过（18 个编译器包 + 14 个运行时包 + 2 个内部包） |
| 源码到原生全量端到端回归（含更新后的 `cap-in-operator` / `array-spread` / `cap-call-spread` 与 `TestGCVisibleJson`） | `go test -count=1 ./tests/source` | 全部通过（说明：本机未安装 `node`，`TestNodeReference` 与专项内 Node 实时差分自动跳过，其余所有原生构建与运行断言均逐字节通过） |
| 4 平台纯 Go 运行时交叉编译 | `GOOS=... GOARCH=... CGO_ENABLED=0 go build ./runtime/...`（`darwin/arm64`、`linux/arm64`、`linux/amd64`、`windows/amd64`） | 4/4 通过 |
| Go Fork 桥接验证 | `./bridge/go/check` | 全部通过 |
| TypeScript 前端桥接验证 | `./bridge/tsgo/check` | 全部通过 |
| 原生与自举回归 | `go test -count=1 ./tests/native ./tests/bootstrap` | 全部通过 |
| 格式与尾随空白检查 | `git diff --check` | 零告警 |

## 3. 红线核对

- 零生成业务 `.go` 源码，零内置 JS 引擎，`typescript-go` 继续隔离于 `bridge/tsgo`。
- 零上游 Go `src/runtime` / `cmd/link` / `cmd/asm` 补丁，零 `reflect` / `unsafe.Pointer`。
- `GOGC=1 GOMAXPROCS=1` 压力测试通过，所有新分配切片、对象与联合盒值 100% 对 Go GC 可见。
- `tynel-stdlib/1`（12 模块、196 项原生绑定）100% 向后兼容。
