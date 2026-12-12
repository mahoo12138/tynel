# 模块与包管理

Tynel 采用确定性、显式路径的静态模块系统，不兼容 CommonJS `require`、`package.json` 或 `node_modules`。

## 显式相对导入与命名空间

模块导入必须使用带 `.ts` 后缀的显式相对路径或内置 `@tynel/*` 标识符：

```ts
import type { QuoteInput } from "./types.ts";
import { calcDiscount } from "./discount.ts";
import * as shipping from "./shipping.ts";
import { writeStdoutLine } from "@tynel/io";
```

- **纯类型导入**：`import type` 仅参与编译期类型检查，不进入运行时初始化图。
- **聚合再导出**：支持 `export * as ns from "./mod.ts"` 与 `namespace`、`declare` / `.d.ts` 声明文件。
- **确定性初始化顺序**：从入口文件按源码导入顺序深度优先初始化，共享模块仅初始化一次；循环依赖按 `graph.cycle` 明确拒绝。
- **依赖快照与构建身份**：可通过 `tynel dump graph`、`tynel dump modules`、`tynel dump init` 检查依赖图与初始化顺序。

## 项目清单 `tynel.json` 与锁文件 `tynel.lock`

使用 `tynel init` 创建标准工作区，项目根目录包含 `tynel.json`：

```json
{
  "schemaVersion": 1,
  "name": "my_app",
  "entry": "src/main.ts",
  "dependencies": {}
}
```

### 包管理命令

```bash
# 解析本地路径（path）或归档（archive）依赖并生成供应链锁文件 tynel.lock
tynel pkg lock

# 校验工作区依赖与 .work/pkg/ 内容寻址缓存的哈希完整性
tynel pkg verify

# 列出已解析依赖与管理缓存
tynel pkg list
tynel pkg cache list
```

所有跨包项目的路径均规范化为逻辑相对路径（如 `pkg/<name>@<version>/...`），确保项目跨目录搬移后生成的 NIR、构建身份与二进制产物保持逐字节一致。
