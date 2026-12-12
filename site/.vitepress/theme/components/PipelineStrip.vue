<script setup lang="ts">
const stages = [
  { title: 'TS 7.0.2 前端', sub: 'typescript-go Adapter' },
  { title: 'SEMA + 能力门禁', sub: 'compiler/sema · capability' },
  { title: '解耦中间表示', sub: 'NIR Schema 7 (tynel-nir/7)' },
  { title: '双后端代码生成', sub: 'Go Fork · C99 Differential' },
  { title: '独立原生二进制', sub: 'Runtime ABI v4' },
]
</script>

<template>
  <div class="tynel-container">
    <section class="pipeline-strip" aria-label="编译流水线">
      <div class="pipeline-flow">
        <template v-for="(stage, idx) in stages" :key="stage.title">
          <div class="pipe-node">
            <span class="pipe-node-title">{{ stage.title }}</span>
            <span class="pipe-node-sub">{{ stage.sub }}</span>
          </div>
          <span v-if="idx < stages.length - 1" class="pipe-arrow" aria-hidden="true">→</span>
        </template>
      </div>
      <div class="pipeline-meta">
        <span>CI 四平台矩阵验证</span>
        <div class="platform-pills">
          <span class="pill tier1">darwin/arm64 (Tier 1)</span>
          <span class="pill">linux/amd64</span>
          <span class="pill">linux/arm64</span>
          <span class="pill">windows/amd64</span>
        </div>
      </div>
    </section>
  </div>
</template>
