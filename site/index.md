---
layout: home

hero:
  name: Tynel
  text: |-
    TypeScript 语法，
    原生二进制执行
  tagline: 以 TypeScript 7.0.2 语法为长期入口，拥有独立 SEMA 语义层与 NIR Schema 7，依托 Go Fork / C99 双后端与 17 个内置标准库直接生成独立原生可执行文件。
  actions:
    - theme: brand
      text: 快速开始
      link: /guide/getting-started
    - theme: alt
      text: Web Playground
      link: /guide/playground
    - theme: alt
      text: 标准库总览
      link: /stdlib/
    - theme: alt
      text: GitHub
      link: https://github.com/Mahoo12138/tynel

features:
  - title: TypeScript 语法 + 独立 SEMA
    details: 沿用 TypeScript 7.0.2 语法表达，由自有 compiler/sema 与能力门禁联合裁决类型、控制流与副作用；永久拒绝 any、as、eval 与隐式类型转换。
  - title: 解耦 NIR 与双后端验证
    details: 前端与后端通过 NIR Schema 7（tynel-nir/7）完全解耦。生产路径使用 Go Fork 后端，差分路径使用零 Go 运行时的 C99 后端，共用 Runtime ABI v4。
  - title: 独立原生二进制
    details: 编译输出单个原生可执行文件，不依赖 Node.js、源码目录或解释器；支持 darwin/arm64 实机运行及 linux/amd64、linux/arm64、windows/amd64 交叉构建。
  - title: 17 个内置 @tynel/* 标准库
    details: 通过 333 项 Native ABI 绑定提供 I/O、文件系统、网络、RE2 正则、JSON、加密、集合、异步 TaskGroup 与 Channel/Select/Mutex 并发原语。
  - title: 一体化现代工具链
    details: 单一 tynel CLI 集成 init、pkg、fmt、check、test、doc、lsp、build、run、debug、profile 与 dump，并配套内置多文件 Web Playground。
  - title: 机器可审计质量体系
    details: 覆盖上游 TS 7.0.2 全部 351 个 AST 节点的 Grammar Inventory 门禁与 Release Manifest 防漂移校验，结合差分 Fuzz 与 2×2 一致性测试持续守卫。
---
