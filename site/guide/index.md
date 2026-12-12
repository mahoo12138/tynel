# 什么是 Tynel

Tynel 是一门以 **TypeScript 语法为长期入口（TypeScript Syntax Superset）**、拥有独立语义层（`compiler/sema`）与解耦中间表示（**NIR Schema 7**）、面向原生编译并支持编译器核心自举的编程语言与工具链。

## 核心设计原则

1. **TypeScript 语法是长期承诺**：持续沿用 TypeScript 7.0.2 语法表达，不另造不兼容表层语法；尚未覆盖的语法在能力门禁层给出稳定诊断并在 Grammar Inventory 中登记。
2. **严格静态安全红线**：永久拒绝 `any`、`as`、`<T>x`、`x!`、宽松 `==`/`!=`、`var`、`with`、`delete`、`eval` 与动态原型篡改。
3. **前后端彻底解耦**：前端适配器提取 `frontend.Facts` 后即脱离 `typescript-go`；`compiler/sema` 独立裁决类型、控制流与健全性，最终降低为中立的 `tynel-nir/7`。
4. **Go 是基础设施底座，而非公共语言边界**：生产后端复用 Go 编译器、链接器、GC 与调度器（零 `src/runtime` 补丁），但绝不向用户源码暴露 `go`/`chan`/`defer` 或 Go 内部类型；公共能力统一由 `@tynel/*` 契约定义。
5. **机器可审计与双后端一致性**：全量 351 个上游 `ast.Kind` 由 `tools/grammar-inventory` 自动盘点，核心语言特性在 `default`/`sema` 与 `gofork`/`c99` 的 2×2 组合下执行一致性验证。

## 为什么选择 Tynel

| 维度 | 传统 Node / TS 运行时 | Tynel 原生编译器 |
| --- | --- | --- |
| 分发形态 | 需要 Node 运行时与 `node_modules` | 单个独立原生二进制，无源码与运行时依赖 |
| 类型健全性 | 编译期擦除，`any` / `as` 允许逃逸 | 独立 SEMA + 能力白名单，静态拒绝不安全逃逸 |
| 并发与系统能力 | 单线程事件循环 + 宿主胶水 | Go Runtime 调度底座 + `@tynel/sync` / `@tynel/async` |
| 工具链 | 多工具拼接（tsc / eslint / jest / bundler） | 单一 `tynel` CLI（`pkg`/`fmt`/`test`/`doc`/`lsp`/`debug`/`profile`） |

## 明确边界

- **不兼容 npm / CommonJS / `node_modules`**：项目依赖由原生 `tynel.json` 与供应链锁文件 `tynel.lock` 管理。
- **不嵌入 JS 引擎，也不转译 `.go` 源码**：用户代码直接经 NIR 注入修改版 Go 编译器 IR 或 C99 差分后端。

下一步可以前往[安装与快速开始](/guide/getting-started)准备本地工具链，或直接体验[本地 Web Playground](/guide/playground)。
