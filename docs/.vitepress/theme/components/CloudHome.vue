<script setup lang="ts">
import { computed } from 'vue'
import { withBase } from 'vitepress'
import E2eeFlowDiagram from './E2eeFlowDiagram.vue'
import QuickDeployTabs from './QuickDeployTabs.vue'
import ConsoleShowcase from './ConsoleShowcase.vue'

const props = withDefaults(defineProps<{ lang?: 'zh' | 'en' }>(), { lang: 'zh' })
const isEn = computed(() => props.lang === 'en')
const prefix = computed(() => (isEn.value ? '/en' : ''))

const copy = computed(() =>
  isEn.value
    ? {
        pill: 'Open Source · Zero-Knowledge E2EE · Go 1.23 + SQLite',
        titleStart: 'Self-Hostable Cloud Sync,',
        titleAccent: 'Zero Plaintext Ever.',
        desc: 'The official zero-knowledge end-to-end encrypted backup & multi-device sync server for FluentRead. Compiled into a single Go binary with embedded SQLite and a modern Vue 3 Admin Console.',
        ctaPrimary: '60s Quick Start',
        ctaSecondary: 'Read Docs',
        ctaGithub: 'GitHub',
        trust: [
          'True Client-Side E2EE (PBKDF2 600k + AES-256-GCM)',
          'Single Static Go Binary + Embedded SQLite WAL',
          'Built-in Status Portal & Analytics Admin Console',
          '100% Open Source (MIT) · Zero External CDN Calls',
        ],
        whyEyebrow: 'Why FluentRead Cloud',
        whyTitle: 'Production-grade security with 60-second simplicity',
        whySub:
          'Designed for individuals, labs, and teams who want reliable cross-device FluentRead sync without trusting any third-party cloud with their API keys or vocabulary.',
        features: [
          {
            icon: 'shield',
            title: 'True Zero-Knowledge E2EE',
            desc: 'Passphrases, KEK, VMK, and per-upload HKDF subkeys never leave the browser extension. Even a full database dump or Admin Console session exposes zero plaintext.',
          },
          {
            icon: 'box',
            title: 'Single Binary + Embedded SQLite',
            desc: 'Pure Go 1.23 net/http (CGO_ENABLED=0) with embedded SQLite (WAL, secure_delete=ON, 0600 perms). No PostgreSQL, Redis, or external object storage required.',
          },
          {
            icon: 'chart',
            title: 'Modern Admin Console & Analytics',
            desc: 'Opt-in /admin console packed inside the binary: 7/14/30-day sync trends, user quota management, single-device revoke, WAL checkpoint, VACUUM backup, and CSV/JSON audit export.',
          },
          {
            icon: 'gauge',
            title: 'Built-in Abuse & Quota Controls',
            desc: 'Passwordless email OTP, step-up verification for destructive actions, open/allowlist/closed registration, global caps, rotating refresh tokens, and smart snapshot auto-pruning.',
          },
          {
            icon: 'eyeoff',
            title: 'Privacy-First Observability',
            desc: 'Client IPs stay strictly in RAM for rate limiting (IPv6 /64 bucketed) and are never persisted. Access JWTs carry opaque IDs only, and audit logs mask email addresses.',
          },
          {
            icon: 'code',
            title: '100% Open Source & Hardened',
            desc: 'MIT-licensed, non-root read-only Docker container with dropped Linux capabilities, strict CSP headers, constant-time secret checks, and full Go race-detector test coverage.',
          },
        ],
        e2eeEyebrow: 'Zero-Knowledge Architecture',
        e2eeTitle: 'How your data stays unreadable to the server',
        e2eeSub:
          'Every byte of your settings, translation API keys, corrections, and wordbooks is encrypted inside the FluentRead browser extension before touching the network.',
        deployEyebrow: 'Deploy in 60 Seconds',
        deployTitle: 'From clone to encrypted multi-device sync in 3 steps',
        deploySub:
          'Start with hardened Docker Compose or a single static binary — then connect your FluentRead browser extension in seconds.',
        consoleEyebrow: 'Built-in Web Console',
        consoleTitle: 'Public Status Portal + Full-Featured Admin Console',
        consoleSub:
          'Both interfaces are embedded directly into the Go binary with Light/Dark themes, English/Chinese UI, and zero external CDN requests.',
        tracksEyebrow: 'Simple + Detailed Documentation',
        tracksTitle: 'Start fast, or dive straight into technical specs',
        tracksSub:
          'Whether you just want a private sync server running in one minute or need complete HTTP API, reverse proxy, and cryptographic references.',
        simpleBadge: 'Beginner-Friendly · 5 min',
        simpleTitle: 'Quick Start Track',
        simpleDesc: 'Step-by-step guides to deploy, connect your extension, and operate the Admin Console.',
        simpleLinks: [
          { text: 'Introduction & Core Features', href: '/guide/introduction' },
          { text: '60-Second Quick Start', href: '/guide/quick-start' },
          { text: 'Connect FluentRead Extension', href: '/guide/connect-extension' },
          { text: 'Admin Console User Guide', href: '/guide/admin-console' },
          { text: 'FAQ & Troubleshooting', href: '/guide/faq' },
        ],
        detailBadge: 'Engineering Reference',
        detailTitle: 'Detailed Technical Reference',
        detailDesc: 'Complete specs for production operations, environment variables, HTTP APIs, and E2EE security.',
        detailLinks: [
          { text: 'Production Deployment (Caddy / Nginx / systemd)', href: '/reference/deployment' },
          { text: 'Full Configuration Reference (30+ Vars)', href: '/reference/configuration' },
          { text: 'HTTP API Reference (/v1/* & /api/admin/*)', href: '/reference/api' },
          { text: 'Zero-Knowledge Security & Threat Model', href: '/reference/security' },
          { text: 'Local Development & Contributing', href: '/reference/development' },
        ],
        stats: [
          { num: '1 Binary', label: 'Go 1.23 API + SQLite + Vue 3 Console' },
          { num: '600,000', label: 'PBKDF2-SHA256 Key Derivation Iterations' },
          { num: '500 KiB', label: 'Default Per-User Quota (Overridable)' },
          { num: '0 Plaintext', label: 'Server & Admin Never See Keys or Settings' },
        ],
        ctaBannerTitle: 'Own your FluentRead sync cloud today',
        ctaBannerDesc:
          'Deploy in 60 seconds with Docker Compose, keep every API key and wordbook end-to-end encrypted, and manage everything from one crisp console.',
        ctaBannerPrimary: 'Deploy Now',
        ctaBannerSecondary: 'Explore API Reference',
      }
    : {
        pill: '开源自托管 · 零知识端到端加密 · Go 1.23 + SQLite',
        titleStart: '自托管云同步，',
        titleAccent: '服务端零明文。',
        desc: 'FluentRead（流畅阅读）官方零知识端到端加密云备份与多设备同步服务端。单个 Go 静态二进制集成嵌入式 SQLite 与现代化 Vue 3 管理后台，60 秒完成私有部署。',
        ctaPrimary: '60 秒快速部署',
        ctaSecondary: '查看文档',
        ctaGithub: 'GitHub',
        trust: [
          '真正的客户端零知识 E2EE（PBKDF2 60 万次 + AES-256-GCM）',
          '单文件静态 Go 二进制 + 内嵌 SQLite WAL',
          '内置公开状态页与现代化统计分析管理后台',
          '100% MIT 开源 · 零外部数据库与 CDN 依赖',
        ],
        whyEyebrow: '为什么选择 FluentRead Cloud',
        whyTitle: '生产级安全架构，60 秒极简上手',
        whySub:
          '为个人、实验室与团队打造的私有同步服务端：让配置、翻译 API Key 与生词本安全跨设备同步，无需将隐私托管给任何第三方。',
        features: [
          {
            icon: 'shield',
            title: '真正的零知识端到端加密',
            desc: '同步口令、KEK、主密钥 VMK 与每次上传的 HKDF 子密钥永不离开浏览器扩展。即便导出完整数据库或登录管理后台，也无法查看任何明文。',
          },
          {
            icon: 'box',
            title: '单文件二进制 + 内嵌 SQLite',
            desc: '基于纯 Go 1.23 标准库（CGO_ENABLED=0）与加固 SQLite（WAL、secure_delete=ON、0600 权限）。无需 PostgreSQL、Redis 或对象存储。',
          },
          {
            icon: 'chart',
            title: '内置现代化管理后台与统计',
            desc: '配置 ADMIN_TOKEN 即可开启 /admin 控制台：7/14/30 天活跃与同步趋势图、单用户配额覆盖、设备吊销、WAL 检查点、一键备份与 CSV/JSON 审计导出。',
          },
          {
            icon: 'gauge',
            title: '开箱即用的防滥用与配额体系',
            desc: '无密码邮箱 OTP 登录、高危操作二次验证、open/allowlist/closed 注册策略、全局容量上限、Refresh Token 轮转重放吊销与智能旧快照自动裁剪。',
          },
          {
            icon: 'eyeoff',
            title: '隐私优先的可观测设计',
            desc: '客户端 IP 仅驻留内存用于限流（IPv6 按 /64 归桶），绝不落盘或写入日志；Access JWT 不含邮箱明文，审计日志自动脱敏邮箱。',
          },
          {
            icon: 'code',
            title: '100% 开源与安全加固',
            desc: 'MIT 协议开源，非 root 只读 Docker 容器并剥离所有 Linux 权限、严格 CSP 安全响应头、常量时间令牌比对与完整 Go 竞态测试覆盖。',
          },
        ],
        e2eeEyebrow: '零知识加密架构',
        e2eeTitle: '服务端为什么绝对读不到你的数据',
        e2eeSub:
          '你的设置、翻译 API Key、个人纠错与生词本全部在 FluentRead 浏览器扩展内完成加密，离开浏览器之前就已变成不可逆向的密文信封。',
        deployEyebrow: '60 秒快速部署',
        deployTitle: '三步完成私有云同步上线',
        deploySub:
          '支持加固 Docker Compose 一键部署或单个 Go 静态二进制启动，随后在 FluentRead 扩展中填入地址即可同步。',
        consoleEyebrow: '内置 Web 控制台',
        consoleTitle: '公开状态页 + 全功能管理后台，开箱即用',
        consoleSub:
          '所有前端页面均内嵌在 Go 二进制中，零外部 CDN 请求，原生支持浅色/深色主题与简体中文/English 实时切换。',
        tracksEyebrow: '简单上手 + 详细文档',
        tracksTitle: '既能一分钟跑起来，也能查清每个技术细节',
        tracksSub:
          '左侧面向快速自托管与日常使用，右侧提供生产反代、全量环境变量、HTTP API 契约与密码学安全参考。',
        simpleBadge: '新手友好 · 5 分钟上手',
        simpleTitle: '快速上手指南',
        simpleDesc: '用最简步骤完成私有部署、浏览器扩展接入与管理后台日常维护。',
        simpleLinks: [
          { text: '简介与核心特性', href: '/guide/introduction' },
          { text: '60 秒快速部署（Docker / 二进制）', href: '/guide/quick-start' },
          { text: '连接 FluentRead 浏览器扩展', href: '/guide/connect-extension' },
          { text: '管理后台使用指南', href: '/guide/admin-console' },
          { text: '常见问题与排错', href: '/guide/faq' },
        ],
        detailBadge: '深度技术参考',
        detailTitle: '详细技术文档',
        detailDesc: '覆盖生产级反代运维、全量配置项、完整 HTTP API 与零知识密码学规范。',
        detailLinks: [
          { text: '生产部署与运维（Caddy / Nginx / systemd）', href: '/reference/deployment' },
          { text: '完整配置参考（30+ 环境变量与 CLI）', href: '/reference/configuration' },
          { text: 'HTTP API 参考（/v1/* 与 /api/admin/*）', href: '/reference/api' },
          { text: '零知识安全架构与威胁模型', href: '/reference/security' },
          { text: '本地开发与贡献指南', href: '/reference/development' },
        ],
        stats: [
          { num: '1 个二进制', label: '集成 Go 1.23 API + SQLite + Vue 3 控制台' },
          { num: '600,000', label: 'PBKDF2-SHA256 本地密钥派生迭代次数' },
          { num: '500 KiB', label: '默认单用户配额（支持按用户动态覆盖）' },
          { num: '0 明文', label: '服务端与管理后台永不接触密钥与设置明文' },
        ],
        ctaBannerTitle: '现在就拥有你的专属 FluentRead 加密同步云',
        ctaBannerDesc:
          '使用 Docker Compose 60 秒部署上线，让所有翻译配置、API Key 与词书以零知识端到端加密安全漫游每一台设备。',
        ctaBannerPrimary: '立即开始部署',
        ctaBannerSecondary: '浏览 HTTP API 参考',
      },
)
</script>

<template>
  <div class="frc-home">
    <!-- Hero -->
    <section class="frc-hero">
      <div class="frc-container">
        <div class="frc-hero-grid">
          <div>
            <div class="frc-pill">
              <span class="frc-pill-dot"></span>
              <span>{{ copy.pill }}</span>
            </div>
            <h1 class="frc-hero-title">
              {{ copy.titleStart }}<br />
              <span class="frc-hero-accent">{{ copy.titleAccent }}</span>
            </h1>
            <p class="frc-hero-desc">{{ copy.desc }}</p>
            <div class="frc-cta-row">
              <a class="frc-btn frc-btn-primary" :href="withBase(`${prefix}/guide/quick-start`)">
                {{ copy.ctaPrimary }} →
              </a>
              <a class="frc-btn frc-btn-secondary" :href="withBase(`${prefix}/guide/introduction`)">
                {{ copy.ctaSecondary }}
              </a>
              <a
                class="frc-btn frc-btn-ghost"
                href="https://github.com/FluentRead/fluentread-cloud"
                target="_blank"
                rel="noopener noreferrer"
              >
                {{ copy.ctaGithub }}
              </a>
            </div>
            <div class="frc-trust-strip">
              <div v-for="item in copy.trust" :key="item" class="frc-trust-item">
                <span class="frc-trust-check">✓</span>
                <span>{{ item }}</span>
              </div>
            </div>
          </div>

          <!-- Live-style Architecture / Envelope Card -->
          <div class="frc-hero-visual">
            <div class="frc-window-bar">
              <div class="frc-window-dots">
                <span></span><span></span><span></span>
              </div>
              <span class="frc-window-label">PUT /v1/vault/slots/settings</span>
              <span class="frc-window-badge">E2EE Verified</span>
            </div>
            <div class="frc-hero-card-body">
              <div class="frc-mini-metrics">
                <div class="frc-mini-metric">
                  <div class="frc-mini-metric-label">{{ isEn ? 'Cipher' : '加密算法' }}</div>
                  <div class="frc-mini-metric-val">AES-256-GCM</div>
                </div>
                <div class="frc-mini-metric">
                  <div class="frc-mini-metric-label">{{ isEn ? 'KDF' : '密钥派生' }}</div>
                  <div class="frc-mini-metric-val">600k PBKDF2</div>
                </div>
                <div class="frc-mini-metric">
                  <div class="frc-mini-metric-label">{{ isEn ? 'Storage' : '存储引擎' }}</div>
                  <div class="frc-mini-metric-val">SQLite WAL</div>
                </div>
              </div>

              <div class="frc-packet-box">
                <div class="frc-packet-head">
                  <span>{{ isEn ? 'What FluentRead Cloud Receives' : 'FluentRead Cloud 实际收到的数据' }}</span>
                  <span class="frc-packet-tag">200 OK · CAS ETag</span>
                </div>
                <pre style="margin: 0; white-space: pre-wrap;">{
  "schema": "frc-envelope-v1",
  "slot": "settings",
  "hkdf_salt": "b9f4e2a1...c870",
  "iv": "a18c44d0e72b9011f3c24190",
  "ciphertext": "8f2a91c0d4...&lt;opaque-aes-gcm-bytes&gt;"
}</pre>
              </div>

              <div class="frc-hero-foot-note">
                <span>{{
                  isEn
                    ? 'Zero plaintext settings, API keys, or passphrases ever reach the server.'
                    : '服务端绝不接触任何设置明文、API Key 或同步口令。'
                }}</span>
              </div>
            </div>
          </div>
        </div>
      </div>
    </section>

    <!-- Why FluentRead Cloud -->
    <section class="frc-section frc-section-alt">
      <div class="frc-container">
        <div class="frc-section-header">
          <span class="frc-eyebrow">{{ copy.whyEyebrow }}</span>
          <h2 class="frc-section-title">{{ copy.whyTitle }}</h2>
          <p class="frc-section-sub">{{ copy.whySub }}</p>
        </div>

        <div class="frc-feature-grid">
          <div v-for="feat in copy.features" :key="feat.title" class="frc-feature-card">
            <div class="frc-feature-icon" aria-hidden="true">
              <svg v-if="feat.icon === 'shield'" width="22" height="22" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">
                <path d="M12 22s8-4 8-10V5l-8-3-8 3v7c0 6 8 10 8 10z" />
                <path d="m9 12 2 2 4-4" />
              </svg>
              <svg v-else-if="feat.icon === 'box'" width="22" height="22" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">
                <path d="M21 8a2 2 0 0 0-1-1.73l-7-4a2 2 0 0 0-2 0l-7 4A2 2 0 0 0 3 8v8a2 2 0 0 0 1 1.73l7 4a2 2 0 0 0 2 0l7-4A2 2 0 0 0 21 16Z" />
                <path d="m3.3 7 8.7 5 8.7-5" />
                <path d="M12 22V12" />
              </svg>
              <svg v-else-if="feat.icon === 'chart'" width="22" height="22" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">
                <path d="M3 3v18h18" />
                <path d="m19 9-5 5-4-4-3 3" />
              </svg>
              <svg v-else-if="feat.icon === 'gauge'" width="22" height="22" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">
                <path d="m12 14 4-4" />
                <path d="M3.34 19a10 10 0 1 1 17.32 0" />
              </svg>
              <svg v-else-if="feat.icon === 'eyeoff'" width="22" height="22" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">
                <path d="M9.88 9.88a3 3 0 1 0 4.24 4.24" />
                <path d="M10.73 5.08A10.43 10.43 0 0 1 12 5c7 0 10 7 10 7a13.16 13.16 0 0 1-1.67 2.68" />
                <path d="M6.61 6.61A13.526 13.526 0 0 0 2 12s3 7 10 7a9.74 9.74 0 0 0 5.39-1.61" />
                <line x1="2" x2="22" y1="2" y2="22" />
              </svg>
              <svg v-else width="22" height="22" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">
                <polyline points="16 18 22 12 16 6" />
                <polyline points="8 6 2 12 8 18" />
              </svg>
            </div>
            <h3>{{ feat.title }}</h3>
            <p>{{ feat.desc }}</p>
          </div>
        </div>
      </div>
    </section>

    <!-- Interactive E2EE Flow -->
    <section class="frc-section">
      <div class="frc-container">
        <div class="frc-section-header">
          <span class="frc-eyebrow">{{ copy.e2eeEyebrow }}</span>
          <h2 class="frc-section-title">{{ copy.e2eeTitle }}</h2>
          <p class="frc-section-sub">{{ copy.e2eeSub }}</p>
        </div>
        <E2eeFlowDiagram :lang="lang" />
        <div class="frc-arch-grid">
          <div v-for="stat in copy.stats" :key="stat.num" class="frc-arch-stat">
            <div class="frc-arch-num">{{ stat.num }}</div>
            <div class="frc-arch-label">{{ stat.label }}</div>
          </div>
        </div>
      </div>
    </section>

    <!-- 3-Step Quick Deploy Strip -->
    <section class="frc-section frc-section-alt">
      <div class="frc-container">
        <div class="frc-section-header">
          <span class="frc-eyebrow">{{ copy.deployEyebrow }}</span>
          <h2 class="frc-section-title">{{ copy.deployTitle }}</h2>
          <p class="frc-section-sub">{{ copy.deploySub }}</p>
        </div>
        <QuickDeployTabs :lang="lang" />
      </div>
    </section>

    <!-- Console Showcase -->
    <section class="frc-section">
      <div class="frc-container">
        <div class="frc-section-header">
          <span class="frc-eyebrow">{{ copy.consoleEyebrow }}</span>
          <h2 class="frc-section-title">{{ copy.consoleTitle }}</h2>
          <p class="frc-section-sub">{{ copy.consoleSub }}</p>
        </div>
        <ConsoleShowcase :lang="lang" />
      </div>
    </section>

    <!-- Simple + Detailed Documentation Tracks -->
    <section class="frc-section frc-section-alt">
      <div class="frc-container">
        <div class="frc-section-header">
          <span class="frc-eyebrow">{{ copy.tracksEyebrow }}</span>
          <h2 class="frc-section-title">{{ copy.tracksTitle }}</h2>
          <p class="frc-section-sub">{{ copy.tracksSub }}</p>
        </div>
        <div class="frc-tracks-grid">
          <div class="frc-track-card">
            <span class="frc-track-badge simple">{{ copy.simpleBadge }}</span>
            <h3>{{ copy.simpleTitle }}</h3>
            <p>{{ copy.simpleDesc }}</p>
            <ul class="frc-track-links">
              <li v-for="link in copy.simpleLinks" :key="link.href">
                <a :href="withBase(`${prefix}${link.href}`)">
                  <span>{{ link.text }}</span>
                  <span class="frc-track-arrow">→</span>
                </a>
              </li>
            </ul>
          </div>

          <div class="frc-track-card">
            <span class="frc-track-badge detail">{{ copy.detailBadge }}</span>
            <h3>{{ copy.detailTitle }}</h3>
            <p>{{ copy.detailDesc }}</p>
            <ul class="frc-track-links">
              <li v-for="link in copy.detailLinks" :key="link.href">
                <a :href="withBase(`${prefix}${link.href}`)">
                  <span>{{ link.text }}</span>
                  <span class="frc-track-arrow">→</span>
                </a>
              </li>
            </ul>
          </div>
        </div>
      </div>
    </section>

    <!-- Bottom CTA -->
    <section class="frc-cta-section">
      <div class="frc-container">
        <div class="frc-cta-banner">
          <h2>{{ copy.ctaBannerTitle }}</h2>
          <p>{{ copy.ctaBannerDesc }}</p>
          <div class="frc-cta-row">
            <a class="frc-btn frc-btn-primary" :href="withBase(`${prefix}/guide/quick-start`)">
              {{ copy.ctaBannerPrimary }} →
            </a>
            <a class="frc-btn frc-btn-secondary" :href="withBase(`${prefix}/reference/api`)">
              {{ copy.ctaBannerSecondary }}
            </a>
          </div>
        </div>
      </div>
    </section>
  </div>
</template>
