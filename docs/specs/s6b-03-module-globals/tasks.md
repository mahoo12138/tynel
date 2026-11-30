# S6B.3 任务清单

- [x] 调研 `compiler/modules`、`compiler/capability`、`compiler/merge`、`compiler/lower`、`compiler/nir` 与 Go Fork 后端现状并落盘规格
- [x] 在 `compiler/nir` 新增 `Globals` 表与 `OpGlobal` / `OpSetGlobal` 及其编解码、验证和单测
- [x] 在 `compiler/capability`、`compiler/modules`、`compiler/lower` 开放函数体读取本模块与跨模块 `const`，并实现初始化 TDZ 检测
- [x] 在 Go Fork 后端（`toolchain/go/overlay/cmd/compile/internal/tynel/`）实现包级全局变量声明及 `global` / `setGlobal` 降低并重编 Fork
- [x] 补齐单文件与多模块正负向端到端测试、回归全量检查并产出 `docs/validation/s6b-03-module-globals.md`
