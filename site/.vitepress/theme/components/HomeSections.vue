<script setup lang="ts">
const metrics = [
  { val: 'Stage 26', label: '语言可靠性与跨平台认证' },
  { val: 'NIR v7', label: '前后端解耦中间表示（兼容 v1..7）' },
  { val: 'ABI v4', label: 'Go Fork 与 C99 双后端对齐' },
  { val: '17 模块', label: '@tynel/* 内置标准库（333 项绑定）' },
  { val: '351 节点', label: 'TS 7.0.2 AST 机器审计（0 planned）' },
]

const stdlibModules = [
  { name: '@tynel/io', desc: 'UTF-8 标准流读写与原始字节输入' },
  { name: '@tynel/fs', desc: '无异常扁平结果模型文件系统操作' },
  { name: '@tynel/path', desc: 'POSIX / 跨平台路径解析与拼接' },
  { name: '@tynel/process', desc: '命令行参数、环境变量与子进程' },
  { name: '@tynel/async', desc: 'Task、TaskGroup 与异步调度原语' },
  { name: '@tynel/sync', desc: 'Channel、Select、Mutex 与原子操作' },
  { name: '@tynel/net', desc: 'TCP / HTTP 原生网络通信能力' },
  { name: '@tynel/time', desc: '单调时钟、UTC 历法与 Timer / Ticker' },
  { name: '@tynel/json', desc: '严格静态类型 JSON 解析与序列化' },
  { name: '@tynel/regex', desc: 'RE2 线性时间正则表达式引擎' },
  { name: '@tynel/text', desc: 'ECMA-262 UTF-16 纯文本处理' },
  { name: '@tynel/bytes', desc: '可变二进制缓冲区与字节切片' },
  { name: '@tynel/collections', desc: '泛型 List<T> 与数组值语义操作' },
  { name: '@tynel/encoding', desc: 'UTF-8 / Base64 / Hex 编解码' },
  { name: '@tynel/crypto', desc: '哈希摘要与安全随机数原语' },
  { name: '@tynel/math', desc: 'ECMA-262 binary64 数学函数与常量' },
  { name: '@tynel/test', desc: '原生测试套件断言原语' },
]
</script>

<template>
  <div class="tynel-container">
    <section class="home-block">
      <div class="home-block-head">
        <h2 class="home-block-title">当前工程基线</h2>
        <a class="home-block-link" href="/project/roadmap">查看完整路线图 →</a>
      </div>
      <div class="metrics-grid">
        <div v-for="m in metrics" :key="m.val" class="metric-card">
          <div class="metric-val">{{ m.val }}</div>
          <div class="metric-label">{{ m.label }}</div>
        </div>
      </div>
    </section>

    <section class="home-block">
      <div class="home-block-head">
        <h2 class="home-block-title">17 个内置 @tynel/* 标准库</h2>
        <a class="home-block-link" href="/stdlib/">浏览标准库总览 →</a>
      </div>
      <div class="stdlib-grid">
        <a v-for="mod in stdlibModules" :key="mod.name" class="stdlib-card" href="/stdlib/">
          <span class="stdlib-name">{{ mod.name }}</span>
          <span class="stdlib-desc">{{ mod.desc }}</span>
        </a>
      </div>
    </section>

    <section class="home-block">
      <div class="playground-banner">
        <div>
          <h3>在浏览器中直接编写并运行 Tynel</h3>
          <p>
            内置单文件自包含 Web Playground（<code>./bin/tynel-playground</code>），支持 TypeScript 语法高亮、多文件标签页、实时编译诊断以及支持 <code>stdin</code> / <code>EOF</code> 的交互式控制台。
          </p>
        </div>
        <a class="playground-cta" href="/guide/playground">了解 Playground →</a>
      </div>
    </section>
  </div>
</template>
