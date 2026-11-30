# S6B.1 验证报告：NIR Schema 4 基础与对象/数组写入

> 验证日期：2026-11-30
> 对应规格：[docs/specs/s6b-01-nir-v4-field-index-write/spec.md](../specs/s6b-01-nir-v4-field-index-write/spec.md)
> 关联计划：[docs/plans/stage-6b.md](../plans/stage-6b.md) `S6B.1`、[ADR 0006](../decisions/0006-bootstrap-readiness-language-and-stdlib.md)

## 1. 交付摘要

1. **NIR Schema `4` 与向后兼容迁移**：
   - `compiler/nir/nir.go`：`SchemaVersion` 升至 `4`；新增语句操作 `OpSetField = "setField"`、`OpSetIndex = "setIndex"` 以及 `Stmt.Object *Expr`。
   - `compiler/nir/version.go` & `codec.go` & `verify.go`：`CanRead` 接受 `1..4`；`Migrate` 支持 `v1 → v2 → v3 → v4` 并保留 `OriginalSchemaVersion`；新增 `OpSetField` / `OpSetIndex` 的格式与语义校验；新增 `compiler/nir/testdata/replay-v3.json` 回放夹具。
2. **能力检查与降低**：
   - `compiler/capability/capability.go`：扩展 `assignment`、`compoundAssignment`、`incDecStatement` 支持静态对象字段与同质数组元素写入目标；同步扩展对象可选/可空属性在赋值或判空后的控制流缩窄支持（`storageType`、`objectField`）。
   - `compiler/lower/lower.go`：将对象字段与数组元素写入降低为 `OpSetField` / `OpSetIndex`，保持「基址 → 下标（如有）→ 旧值读取（复合赋值）→ 右值 → 写入」的严格从左到右单次求值顺序；同步支持对象可选/可空属性缩窄后的显式 `OpUnwrap` 与存储读取。
3. **Go Fork 后端适配**：
   - `toolchain/go/overlay/cmd/compile/internal/tynel/{nir.go,lower.go,tynel_test.go}`：支持 NIR schema `1..4` 与 `Object` 字段；实现 `setField`（指针字段选择赋值）与 `setIndex`（复用 `indexToInt` 与 `bounds` 运行时边界检查，非法或越界下标以数据错误退出 `6` 且不发生部分写入），继续保持 `0` 条 `src/runtime`、`cmd/link`、`cmd/asm` 补丁。

## 2. 实际执行的验证命令与结果

| 检查项 | 命令 | 结果 |
| --- | --- | --- |
| Go Fork 重编与 Fork 单测 | `./tools/toolchain/build-fork && ./tools/toolchain/build-fork --test-fork` | 通过（`cmd/compile/internal/tynel` 9/9 单测通过，补丁集 `4e329261464b`） |
| 编译器核心与端到端测试 | `go test -count=1 ./tests/source ./tests/native ./compiler/nir ./compiler/capability ./compiler/lower ./cmd/tynel` | 全绿（6/6 包通过，含 `field-index-write`、`TestVerifySetFieldAndSetIndex`、`TestReplayV3Fixture`、`TestSetIndexBoundsExitsWithDataError`） |
| 其余 38 个 Go 包回归 | `./tools/test`（前期全量运行） | 全部通过（`compiler/*`、`internal/*`、`runtime/*`、`tools/*` 均绿） |
| Go 桥接回归 | `./bridge/go/check` | 26/26 全部通过 |
| 前端桥接与 CLI 回归 | `./bridge/tsgo/check`（重编 `./bin/tynel` 后） | 全部通过 |
| 格式与补丁整洁度 | `gofmt -l ... && git diff --check` | 零格式差异、零空白问题 |

## 3. 覆盖的正向与负向边界

- **正向覆盖**：
  - `compiler/nir/testdata/replay-v1.json`、`replay-v2-debug.json`、`replay-v3.json` 均无损迁移至 schema `4` 并通过验证与编解码往返。
  - `tests/source/testdata/field-index-write.ts`：覆盖对象字段写入、共享引用观测、函数参数对象原地修改、嵌套对象字段写入、可选属性赋实体值与 `undefined` 及后续 `??` 缩窄读取、对象字段复合赋值（`+=` / `-=` / `*=` / `/=`、字符串 `+=`）、自增自减与 `for` 更新、数组元素写入与原地冒泡排序、二维数组写入、以及带副作用基址/下标/右值的严格从左到右单次求值（含 ECMA-262 复合赋值先读旧值语义）。
- **负向与运行时边界**：
  - 编译期拒绝：定长元组元素写入（`tuple-element-write.ts` → `cap.assign-target`）、数组 `length` 写入（`array-length-write.ts` → `cap.assign-target`）、元组自增（`assign-inc-target.ts` → `cap.assign-target`）、字符串索引写入（`string-index-write.ts` → TS2542）、表达式值位置赋值（`assign-value.ts` → `cap.assignment-value`）。
  - 运行时数据错误：`tests/native/native_test.go` 的 `TestSetIndexBoundsExitsWithDataError` 验证 `setIndex` 遇到上越界（`2`）、负下标（`-1`）、小数（`1.5`）和 `NaN` 时严格退出 `6`，输出 `tynel: 数据错误：`，无 Go panic 栈且不继续执行后续语句。
- **说明**：当前测试环境未在默认 `PATH` 中安装 `node`，`tests/source/reference.json` 已登记 `field-index-write` 为 `"comparison": "shared"`，可在安装 Node 22 的环境下直接跑差分校验。
