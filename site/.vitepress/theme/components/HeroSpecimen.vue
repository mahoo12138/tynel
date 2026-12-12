<script setup lang="ts">
import { ref } from 'vue'

interface TabItem {
  id: string
  label: string
  file: string
  cmd: string
  target: string
  output: string
}

const tabs: TabItem[] = [
  {
    id: 'basic',
    label: '原生构建',
    file: 'add.ts',
    cmd: 'tynel build add.ts -o out/add',
    target: 'darwin/arm64',
    output: '$ ./out/add\n42',
  },
  {
    id: 'io',
    label: '标准库 I/O',
    file: 'greet.ts',
    cmd: 'tynel run greet.ts',
    target: '@tynel/io',
    output: '请输入你的名字: Tynel\n你好, Tynel!',
  },
  {
    id: 'multi',
    label: '多文件模块',
    file: 'main.ts',
    cmd: 'tynel build --root . main.ts -o out/app',
    target: 'NIR Schema 7',
    output: '$ ./out/app\nsum(1..100) = 5050',
  },
]

const active = ref<string>('basic')
const current = () => tabs.find((t) => t.id === active.value) ?? tabs[0]
</script>

<template>
  <div class="specimen" role="region" aria-label="Tynel 编译示例">
    <div class="specimen-tabs">
      <div class="specimen-tab-group">
        <button
          v-for="tab in tabs"
          :key="tab.id"
          type="button"
          class="specimen-tab"
          :class="{ active: active === tab.id }"
          @click="active = tab.id"
        >
          {{ tab.label }}
        </button>
      </div>
      <span class="specimen-badge">{{ current().file }}</span>
    </div>

    <pre v-if="active === 'basic'" class="specimen-code"><code><span class="kw">function</span> <span class="fn">add</span>(a: <span class="ty">number</span>, b: <span class="ty">number</span>): <span class="ty">number</span> {
  <span class="kw">return</span> a + b;
}

console.<span class="fn">log</span>(<span class="fn">add</span>(<span class="nm">40</span>, <span class="nm">2</span>));</code></pre>

    <pre v-else-if="active === 'io'" class="specimen-code"><code><span class="kw">import</span> { readStdinLine, writeStdout, writeStdoutLine } <span class="kw">from</span> <span class="st">"@tynel/io"</span>;

<span class="kw">function</span> <span class="fn">run</span>(): <span class="ty">void</span> {
  <span class="fn">writeStdout</span>(<span class="st">"请输入你的名字: "</span>);
  <span class="kw">const</span> r = <span class="fn">readStdinLine</span>();
  <span class="kw">if</span> (r.ok &amp;&amp; !r.eof) <span class="fn">writeStdoutLine</span>(<span class="st">"你好, "</span> + r.value + <span class="st">"!"</span>);
}
<span class="fn">run</span>();</code></pre>

    <pre v-else class="specimen-code"><code><span class="kw">import</span> { formatSummary, sumRange } <span class="kw">from</span> <span class="st">"./math.ts"</span>;

<span class="kw">function</span> <span class="fn">run</span>(): <span class="ty">void</span> {
  <span class="kw">const</span> total = <span class="fn">sumRange</span>(<span class="nm">1</span>, <span class="nm">100</span>);
  console.<span class="fn">log</span>(<span class="fn">formatSummary</span>(<span class="nm">1</span>, <span class="nm">100</span>, total));
}
<span class="fn">run</span>();</code></pre>

    <div class="specimen-cmdbar">
      <code class="specimen-cmd"><span class="specimen-prompt">$</span>{{ current().cmd }}</code>
      <span class="specimen-target">{{ current().target }}</span>
    </div>

    <div class="specimen-output">{{ current().output }}</div>
  </div>
</template>
