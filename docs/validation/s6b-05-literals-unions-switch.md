# S6B.5 验证报告：字面量类型、判别联合与 `switch` 语句

- **任务编号**：`S6B.5`
- **规格文档**：[docs/specs/s6b-05-literals-unions-switch/spec.md](../specs/s6b-05-literals-unions-switch/spec.md)
- **验证日期**：2026-11-30
- **验证环境**：macOS `darwin/arm64`，Go 1.27.3（隔离 Go Fork 工具链 `tynel-toolchain/1`，`overlay` 模式，零上游 `src/runtime` / `cmd/link` / `cmd/asm` 补丁）

## 1. 交付摘要

1. **字面量类型与多成员/判别联合前端提取（`bridge/tsgo/_adapter/facts.go`、`compiler/frontend/`）**：
   - 提取 `string` / `number` / `boolean` 字面量类型并保留 `Type.Literal`，在联合去重时将纯字面量联合（如 `"north" | "south"`、`1 | 2`、`true | false`）坍缩为底层标量类型。
   - 保留 `CaseBlock` / `CaseClause` / `DefaultClause` 语法骨架，并将 `maxFactTypeDepth` / `maxFactTypeNodes` 提升至 `128` / `8192` 以支撑 32+ 标签递归判别联合 AST。
   - `compiler/frontend/{type,validate}.go` 支持 `Type.Literal` 及多成员无序 `KindUnion` 协归纳等价校验。
2. **能力检查（`compiler/capability/{capability.go,switch_union.go}`）**：
   - 放开多成员联合、纯字面量联合别名、对象联合公共属性读取（如 `node.kind`）、联合-标量严格相等（`===` / `!==`）、联合成员三元式、`typeof x === "string" | "number" | "boolean" | "undefined"` 与受限独立 `typeof`（如 `switch (typeof x)`）。
   - 开放 `switch` 语句（`number` / `string` / `boolean` 判别值、空 `case` 合并、任意位置 `default`、无标签 `break`、外层循环 `continue` 与带标签 `break` / `continue`）。
   - 明确拒绝非空非末尾 `switch` 分支隐式贯穿（`cap.switch-fallthrough`）、`typeof x === "function"` / 独立对象 `typeof`（`cap.unsupported-syntax`）以及 `in` 运算符（`cap.bad-operator`）。
   - 优化递归类型图检查（`visitedGuarded` 剪枝 + 深度预算 256），避免 32+ 互递归变体组合爆炸。
3. **NIR 与降低器（`compiler/nir/`、`compiler/lower/`）**：
   - `compiler/nir/codec.go` 提升 `DefaultLimits()`（`MaxBytes: 4 MiB`、`MaxDepth: 128`、`MaxNodes: 50000`、`MaxFunctions: 256`）。
   - `compiler/nir/returns.go`（及 Go Fork 侧 `toolchain/go/overlay/cmd/compile/internal/tynel/nir.go`）修复 `while (true)` 返回路径分析，引入 `blockBreaksTo` 排除带可达 `break` 的 `switch` 包装循环误判。
   - `compiler/lower/{types.go,lower.go,switch_union.go}` 实现多成员联合去重与单成员坍缩、同形递归判别联合按字面量标签精确匹配（`objLiterals`）、子联合↔超联合重装箱（`rewrapUnion`）、对象联合公共字段读取（`unionObjectField`）、`typeof` 比较/表达式降低、联合-标量比较、块级 `case` 语句以及 `switch` 语句（含判别值单次求值、空 `case` 短路合并与穷尽 `return` 折叠）。
4. **Go Fork 多成员联合适配与验证（`toolchain/go/overlay/cmd/compile/internal/tynel/`）**：
   - 核查确认 `_tynel_union_<id>` 已原生支持任意 `N >= 2` 成员布局及 `tynelCheckUnionTag` 越界退出 `6`；同步 `nir.go` 的 `while (true)` 返回路径分析并重编 Go Fork 与 `./bin/tynel`。

## 2. 实际执行的验证命令与结果

| 验证项 | 命令 | 结果 |
| --- | --- | --- |
| Go Fork 编译与内部包单测 | `./tools/toolchain/build-fork && ./tools/toolchain/build-fork --test-fork` | **PASS**（patchset `4e329261464b`，内部包单测全部通过） |
| S6B.5 专项端到端与 GC 压力测试 | `go test -count=1 ./tests/source -run 'TestPrograms/(recursive-and-generic-types\|discriminated-ast-32\|literal-union-typeof\|switch-control\|union-general\|ternary-mixed\|switch)$\|TestGCVisibleUnion\|TestErrors\|TestManifest'` | **PASS**（含 32 标签递归判别联合 AST 求值输出 `199\n528\nlit:5\nk32`、字面量/多成员联合/`typeof`、完整 `switch` 控制流、`GOGC=1 GOMAXPROCS=1` 联合 GC 压测输出 `46740`、及 `cap-switch-fallthrough` / `cap-typeof-object` / `cap-typeof-standalone-obj` / `cap-in-operator` 负例） |
| 跨模块递归/泛型回归测试 | `go test -count=1 ./cmd/tynel -run TestCrossModuleRecursiveAndGenericTypesCLI` | **PASS** |
| 全量核心 Go 测试套件（无缓存） | `go test -count=1 ./compiler/... ./internal/... ./runtime/... ./cmd/... ./tests/...` | **PASS**（全仓 43 个测试包全绿） |
| TypeScript 前端桥接检查 | `./bridge/tsgo/check` | **PASS**（全部通过） |
| Go 后端桥接检查 | `./bridge/go/check` | **PASS**（全部 26 项通过） |
| 工作区格式与空白检查 | `git diff --check` | **PASS**（零空白与格式问题） |

## 3. 架构红线核查

- 零用户业务 `.go` 源码生成：已确认。
- 零 JS 引擎嵌入、零 `typescript-go` 句柄泄漏出 `bridge/tsgo`：已确认（`./bridge/tsgo/check` 与 `internal/archtest` 全绿）。
- 零上游 Go `src/runtime`、`cmd/link`、`cmd/asm` 补丁：已确认（仅同步 `toolchain/go/overlay/cmd/compile/internal/tynel/nir.go`）。
- GC 指针可见性：已确认（`TestGCVisibleUnion` 在 `GOGC=1 GOMAXPROCS=1` 激进 GC 模式下稳定输出 `46740`）。
- 四目标 `CGO_ENABLED=0` 兼容性：已确认（全量 `runtime/...`、`internal/release`、`internal/toolchain` 回归全绿）。
