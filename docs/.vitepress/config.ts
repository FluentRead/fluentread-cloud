import { defineConfig, type DefaultTheme } from 'vitepress'

const DOCS_BASE = process.env.DOCS_BASE || '/fluentread-cloud/'
const REPO_URL = 'https://github.com/FluentRead/fluentread-cloud'
const EXTENSION_URL = 'https://github.com/FluentRead/FluentRead'

function buildSidebar(en = false): DefaultTheme.SidebarItem[] {
  const p = en ? '/en' : ''
  const item = (zh: string, english: string, link: string) => ({
    text: en ? english : zh,
    link: p + link,
  })

  return [
    {
      text: en ? 'Quick Start' : '快速上手',
      collapsed: false,
      items: [
        item('简介与核心特性', 'Introduction', '/guide/introduction'),
        item('60 秒快速部署', '60s Quick Start', '/guide/quick-start'),
        item('连接 FluentRead 扩展', 'Connect Extension', '/guide/connect-extension'),
        item('管理后台使用指南', 'Admin Console Guide', '/guide/admin-console'),
        item('常见问题与排错', 'FAQ & Troubleshooting', '/guide/faq'),
      ],
    },
    {
      text: en ? 'Technical Reference' : '详细文档',
      collapsed: false,
      items: [
        item('生产部署与运维', 'Production Deployment', '/reference/deployment'),
        item('完整配置参考', 'Configuration Reference', '/reference/configuration'),
        item('HTTP API 参考', 'HTTP API Reference', '/reference/api'),
        item('零知识安全架构', 'Zero-Knowledge Security', '/reference/security'),
        item('本地开发与贡献', 'Development & Contributing', '/reference/development'),
      ],
    },
  ]
}

function buildThemeConfig(en = false): DefaultTheme.Config {
  const p = en ? '/en' : ''
  return {
    nav: [
      {
        text: en ? 'Quick Start' : '快速上手',
        link: `${p}/guide/quick-start`,
        activeMatch: `^${p}/guide/`,
      },
      {
        text: en ? 'Reference' : '详细文档',
        link: `${p}/reference/deployment`,
        activeMatch: `^${p}/reference/`,
      },
      {
        text: en ? 'API' : 'API 参考',
        link: `${p}/reference/api`,
      },
      {
        text: en ? 'Security' : '安全架构',
        link: `${p}/reference/security`,
      },
      {
        text: en ? 'Extension' : '浏览器扩展',
        link: EXTENSION_URL,
      },
    ],
    sidebar: en
      ? {
          '/en/guide/': buildSidebar(true),
          '/en/reference/': buildSidebar(true),
        }
      : {
          '/guide/': buildSidebar(false),
          '/reference/': buildSidebar(false),
        },
    outline: {
      level: [2, 3],
      label: en ? 'On this page' : '本页目录',
    },
    docFooter: {
      prev: en ? 'Previous page' : '上一篇',
      next: en ? 'Next page' : '下一篇',
    },
    sidebarMenuLabel: en ? 'Menu' : '目录',
    returnToTopLabel: en ? 'Back to top' : '回到顶部',
    darkModeSwitchLabel: en ? 'Appearance' : '外观',
    lightModeSwitchTitle: en ? 'Switch to light theme' : '切换浅色主题',
    darkModeSwitchTitle: en ? 'Switch to dark theme' : '切换深色主题',
    langMenuLabel: en ? 'Change language' : '切换语言',
    lastUpdated: {
      text: en ? 'Last updated' : '最后更新',
    },
    editLink: {
      pattern: `${REPO_URL}/edit/main/docs/:path`,
      text: en ? 'Edit this page on GitHub' : '在 GitHub 上编辑此页',
    },
    footer: {
      message: en
        ? 'Released under the MIT License · Zero-Knowledge Self-Hostable Cloud Sync for FluentRead'
        : '基于 MIT 协议开源 · FluentRead 零知识端到端加密自托管云同步服务端',
      copyright: '© FluentRead Cloud',
    },
  }
}

export default defineConfig({
  title: 'FluentRead Cloud',
  description: 'FluentRead 零知识端到端加密云备份与多设备同步服务端，单 Go 二进制 60 秒自托管部署。',
  base: DOCS_BASE,
  cleanUrls: true,
  lastUpdated: true,
  appearance: true,
  srcExclude: ['api.md', 'configuration.md', 'deployment.md', 'security.md'],
  head: [
    ['link', { rel: 'icon', type: 'image/png', href: `${DOCS_BASE}brand-icon.png` }],
    ['meta', { name: 'theme-color', content: '#ef4776', media: '(prefers-color-scheme: light)' }],
    ['meta', { name: 'theme-color', content: '#14171c', media: '(prefers-color-scheme: dark)' }],
    ['meta', { property: 'og:type', content: 'website' }],
    ['meta', { property: 'og:title', content: 'FluentRead Cloud' }],
    [
      'meta',
      {
        property: 'og:description',
        content: 'Zero-Knowledge E2EE Self-Hostable Cloud Sync & Admin Console for FluentRead.',
      },
    ],
  ],
  locales: {
    root: {
      label: '简体中文',
      lang: 'zh-CN',
      title: 'FluentRead Cloud',
      description: 'FluentRead 零知识端到端加密云备份与多设备同步服务端，单 Go 二进制 + 内嵌 SQLite + 现代化管理后台。',
      themeConfig: buildThemeConfig(false),
    },
    en: {
      label: 'English',
      lang: 'en-US',
      title: 'FluentRead Cloud',
      description: 'Zero-Knowledge E2EE Self-Hostable Cloud Sync Server & Modern Admin Console for FluentRead.',
      themeConfig: buildThemeConfig(true),
    },
  },
  themeConfig: {
    logo: '/brand-icon.png',
    siteTitle: 'FluentRead Cloud',
    socialLinks: [{ icon: 'github', link: REPO_URL }],
    search: {
      provider: 'local',
      options: {
        locales: {
          root: {
            translations: {
              button: {
                buttonText: '搜索文档',
                buttonAriaLabel: '搜索文档',
              },
              modal: {
                noResultsText: '没有找到相关结果',
                resetButtonTitle: '清空查询',
                footer: {
                  selectText: '选择',
                  navigateText: '切换',
                  closeText: '关闭',
                },
              },
            },
          },
        },
      },
    },
  },
})
