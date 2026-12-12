# 安装与快速开始

本页介绍如何从源码准备 Tynel 隔离工具链、构建 `bin/tynel` 编译器，并运行第一个原生程序。

## 1. 准备隔离工具链

Tynel 使用锁定版本的 Go 工具链（`go1.27.3`）与 `typescript-go`（`typescript/v7.0.2`），不会修改宿主机已有的 Go 安装：

```bash
# 克隆仓库后在项目根目录执行
./tools/toolchain/prep

# 构建 Go Fork 编译器后端与 tynel CLI
./bridge/go/build
./tools/build
```

验证安装结果：

```bash
./bin/tynel version
```

你会看到当前的编译器版本、目标平台矩阵、工具链版本（`tynel-toolchain/1`）、前端提交与 17 个内置标准库摘要。

## 2. 编译并运行第一个程序

使用仓库内置示例快速验证端到端编译链路：

```bash
# 仅做类型检查、能力检查与 NIR 验证（不生成机器码）
./bin/tynel check examples/add.ts

# 编译为独立原生可执行文件并运行
./bin/tynel build examples/add.ts -o out/add
./out/add
```

或者直接一步编译并运行：

```bash
./bin/tynel run examples/add.ts
```

## 3. 初始化一个项目

使用 `tynel init` 创建标准的多文件项目结构（包含 `tynel.json` 与 `src/main.ts`）：

```bash
./bin/tynel init my-app
cd my-app
/path/to/tynel/bin/tynel run
```

在包含 `tynel.json` 的目录内，`check`、`build`、`run`、`fmt`、`test` 和 `doc` 均会自动识别工作区入口与依赖配置。

## 4. 启动本地 Web Playground

如果想在浏览器里直接编写代码、切换多文件标签页并用控制台测试标准输入输出，可以构建并启动内置 Playground：

```bash
./.work/toolchain/go1.27.3-sdk-darwin-arm64/bin/go build -trimpath -o ./bin/tynel-playground ./cmd/tynel-playground
./bin/tynel-playground
```

更多用法详见 [Web Playground 指南](/guide/playground)。

## 5. 验证仓库健康度

```bash
# 校验 Release Manifest 与 Grammar Inventory 零漂移
go run ./tools/release-manifest --check
go run ./tools/grammar-inventory --check
```
