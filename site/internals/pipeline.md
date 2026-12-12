# 编译流水线与双后端架构

Tynel 既不嵌入 JavaScript 引擎，也不把 TypeScript 转译成 `.go` 文本源码；它采用经典的多阶段静态编译器流水线，前后端以 **NIR Schema 7（`tynel-nir/7`）** 彻底解耦。

```text
TypeScript 7.0.2 (.ts / .d.ts)
      │
      ▼
Controlled Frontend Adapter (bridge/tsgo/_adapter → frontend.Facts)
      │
      ▼
Tynel Semantic Layer (compiler/sema) + Capability Gate (compiler/capability)
      │
      ▼
Module Graph & Merge (compiler/graph, compiler/modules, compiler/merge)
      │
      ▼
Lowering & Verification (compiler/lower → NIR Schema 7)
      │
      ├──► Go Fork Production Backend (gofork · Runtime ABI v4 · Go GC)
      └──► C99 Differential Backend   (c99    · Runtime ABI v4 · Zero Go Runtime)
      │
      ▼
Native Executable + Atomic Build Record (*.build.json)
```

## 关键阶段职责

1. **源码快照与前端适配（`compiler/source`、`bridge/tsgo`）**：
   - 将源码固定为不可变快照，负责 UTF-8 字节偏移与行列换算。
   - `typescript-go` 类型检查句柄严格封装在宿主适配会话内，向外只输出 Tynel 自有的 `frontend.Facts`，绝不向后续阶段泄露上游 AST 句柄。
2. **独立语义层与能力门禁（`compiler/sema`、`compiler/capability`）**：
   - `compiler/sema` 独立实现结构子类型、控制流缩窄、泛型与条件/映射/模板字面量类型演算、一等构造器类型及副作用效果跟踪（可通过 `TYNEL_CHECKER=sema` 切换纯 SEMA 模式）。
   - `compiler/capability` 按白名单检查全部函数体（包括未调用分支），将越界语法统一拦截为退出码 `3`。
3. **多文件依赖图与合并（`compiler/graph`、`modules`、`merge`）**：
   - 按显式相对导入构建确定性依赖图与初始化顺序计划，将全部模块合并降低为单一自包含 NIR，并把跨包路径归一化为逻辑相对路径以保证跨目录逐字节复现。
4. **NIR Schema 7（`tynel-nir/7`）**：
   - 冻结的强类型中间表示（无损兼容读取 Schema `1..7`），具备 Go 与自举 Tynel 双验证器。
   - 可经 `tynel dump nir` 导出并通过 `tynel build-ir` 脱离源码重放，得到逐字节一致的二进制产物。
5. **双后端一致性与事务发布（`compiler/backend`、`internal/build`）**：
   - 生产后端 `gofork` 与差分后端 `c99` 均对齐 `tynel-runtime-abi/4`（Types 13/13、Stmts 28/28、Exprs 32/32），并在 `default`/`sema` × `gofork`/`c99` 2×2 组合下持续做差分验证。
   - 构建发布采用 `flock` 并发锁、临时文件写入、哈希复核与失败自动回滚，保证编译失败绝不覆盖已有产物。
