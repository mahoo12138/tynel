import { defineConfig } from 'vitepress'

export default defineConfig({
  lang: 'zh-CN',
  title: 'Tynel',
  description:
    '以 TypeScript 语法为入口、拥有独立语义层与 NIR 中间表示、基于 Go Runtime 底座编译为原生二进制的编程语言与工具链。',
  outDir: '../out/site',
  cleanUrls: true,
  head: [
    ['link', { rel: 'icon', type: 'image/svg+xml', href: '/logo.svg' }],
    ['meta', { name: 'theme-color', content: '#3178c6' }],
    ['meta', { property: 'og:title', content: 'Tynel — TypeScript 语法，原生二进制执行' }],
    [
      'meta',
      {
        property: 'og:description',
        content:
          '独立 SEMA 语义层、NIR Schema 7、Runtime ABI v4、17 个内置标准库、Go Fork / C99 双后端与本地 Web Playground。',
      },
    ],
  ],
  markdown: {
    theme: { light: 'github-light', dark: 'github-dark' },
    lineNumbers: false,
  },
  themeConfig: {
    logo: '/logo.svg',
    siteTitle: 'Tynel',
    nav: [
      { text: '指南', link: '/guide/', activeMatch: '/guide/' },
      { text: '语言', link: '/language/features', activeMatch: '/language/' },
      { text: '标准库', link: '/stdlib/', activeMatch: '/stdlib/' },
      { text: '参考', link: '/reference/cli', activeMatch: '/reference/' },
      { text: '架构', link: '/internals/pipeline', activeMatch: '/internals/' },
      { text: 'Playground', link: '/guide/playground' },
      { text: '路线图', link: '/project/roadmap', activeMatch: '/project/' },
    ],
    sidebar: [
      {
        text: '快速上手',
        items: [
          { text: '项目简介', link: '/guide/' },
          { text: '安装与快速开始', link: '/guide/getting-started' },
          { text: 'CLI 与工具链', link: '/guide/cli' },
          { text: 'Web Playground', link: '/guide/playground' },
        ],
      },
      {
        text: '语言指南',
        items: [
          { text: '语言特性总览', link: '/language/features' },
          { text: '类型系统与值模型', link: '/language/values' },
          { text: '控制流、异常与并发', link: '/language/statements' },
          { text: '模块与包管理', link: '/language/modules' },
        ],
      },
      {
        text: '内置标准库',
        items: [{ text: '@tynel/* 模块总览', link: '/stdlib/' }],
      },
      {
        text: '工具与规范参考',
        items: [
          { text: '命令行 API', link: '/reference/cli' },
          { text: '诊断协议与退出码', link: '/reference/diagnostics' },
        ],
      },
      {
        text: '编译器架构',
        items: [
          { text: '编译流水线与双后端', link: '/internals/pipeline' },
          { text: 'Go Fork 与 Runtime ABI v4', link: '/internals/go-bridge' },
        ],
      },
      {
        text: '项目进展',
        items: [{ text: '路线图与质量体系', link: '/project/roadmap' }],
      },
    ],
    outline: { level: [2, 3], label: '本页目录' },
    docFooter: { prev: '上一篇', next: '下一篇' },
    returnToTopLabel: '回到顶部',
    sidebarMenuLabel: '菜单',
    darkModeSwitchLabel: '外观',
    lightModeSwitchTitle: '切换到亮色主题',
    darkModeSwitchTitle: '切换到暗色主题',
    search: {
      provider: 'local',
      options: {
        translations: {
          button: { buttonText: '搜索文档', buttonAriaLabel: '搜索文档' },
          modal: {
            noResultsText: '无法找到相关结果',
            resetButtonTitle: '清除查询',
            displayDetails: '显示详细结果',
            footer: { selectText: '选择', navigateText: '切换', closeText: '关闭' },
          },
        },
      },
    },
    socialLinks: [{ icon: 'github', link: 'https://github.com/Mahoo12138/tynel' }],
    footer: {
      message: 'Tynel · Stage 26 · tynel-lang/1.0 · NIR Schema 7 · Runtime ABI v4',
      copyright: 'TypeScript Syntax Superset compiled to Native Binaries',
    },
  },
})
