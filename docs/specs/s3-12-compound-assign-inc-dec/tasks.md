# S3.12 复合赋值与自增自减任务清单

- [x] 1. 能力检查
  - [x] 1.1 `ExpressionStatement` 与 `ForStatement` 分派支持 `+=`、`-=`、`*=`、`/=` 与前/后缀 `++`、`--`。
  - [x] 1.2 实现 `compoundAssignment` 与 `incDecStatement`，复用可变 `let` 目标校验与类型检查。
  - [x] 1.3 保持表达式位置的复合赋值（`cap.assignment-value`）、未支持复合赋值（`cap.compound-assignment`）与表达式位置自增自减（`cap.inc-dec`）稳定拒绝。
- [x] 2. 降低
  - [x] 2.1 提取 `mutableTarget`，实现 `compoundAssignment`（`OpBinary` / `OpConcat` + `OpSet`）与 `incDecStatement`（`OpBinary` ±1 + `OpSet`）。
  - [x] 2.2 接通 `ExpressionStatement`、`forStatement` 与 `forUpdate`（含 `continue` 路径）。
- [x] 3. 测试
  - [x] 3.1 新增 `tests/source/testdata/compound-assign.ts` 并与 Node 22 对照。
  - [x] 3.2 更新 `errors/assign-compound.ts`、`errors/assign-inc.ts`，新增 `errors/assign-compound-type.ts`、`errors/assign-inc-target.ts`，移除 `errors/for-increment.ts`。
  - [x] 3.3 更新 `cases.json` 与 `reference.json`。
- [x] 4. 文档
  - [x] 4.1 更新 `docs/plans/stage-3.md`、`support.md`、`compatibility.md`、`capability.md`、`lowering.md`、`mutability.md`、`semantics/README.md`、`README.md`。
  - [x] 4.2 新增 `docs/validation/s3-12-compound-assign-inc-dec.md`。
- [x] 5. 验证
  - [x] 5.1 `gofmt -l compiler/capability compiler/lower` 与 `git diff --check`。
  - [x] 5.2 `go test -p 1 -count=1 ./compiler/... ./cmd/... ./internal/... ./tests/...`。
  - [x] 5.3 `./bridge/go/check` 与 `./bridge/tsgo/check`。
