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
        pill: 'Official FluentRead Sync Server · Zero-Knowledge E2EE · Go 1.23 + SQLite',
        titleStart: 'Self-Hostable Cloud Sync,',
        titleAccent: 'Zero Plaintext Ever.',
        desc: 'The official open-source zero-knowledge end-to-end encrypted backup & multi-device sync server for FluentRead. Compiled into a single Go binary with embedded SQLite and a FluentRead-native Admin Console.',
        ctaPrimary: '60s Quick Start',
        ctaSecondary: 'Read Docs',
        ctaGithub: 'GitHub',
        trust: [
          'Client-Side E2EE (PBKDF2 600k + AES-256-GCM)',
          'Single Static Go Binary + Embedded SQLite WAL',
          'Zero Raw Ciphertext or Keys in Admin APIs',
          '100% Open Source (MIT) · Zero External CDNs',
        ],
        whyEyebrow: 'Why FluentRead Cloud',
        whyTitle: 'Honest zero-knowledge security with 60-second simplicity',
        whySub:
          'Built for individuals, labs, and teams who want cross-device FluentRead sync without trusting any server or administrator with their API keys or vocabulary.',
        features: [
          {
            icon: 'shield',
            title: 'True Zero-Knowledge E2EE',
            desc: 'Passphrases, KEK, VMK, and per-upload HKDF subkeys never leave the FluentRead extension. Server and Admin Console never touch plaintext settings, API keys, or wordbooks.',
          },
          {
            icon: 'lock',
            title: 'Anti-Brute-Force Admin Governance',
            desc: 'Raw ciphertext, kdf_salt, and wrapped_vmk are strictly withheld from every /api/admin/* endpoint—eliminating offline GPU brute-force risk even if an admin session is compromised.',
          },
          {
            icon: 'box',
            title: 'Single Binary + Embedded SQLite',
            desc: 'Pure Go 1.23 net/http (CGO_ENABLED=0) with embedded SQLite (WAL, secure_delete=ON, 0600 perms). Zero external database, Redis, or object storage dependencies.',
          },
          {
            icon: 'chart',
            title: 'FluentRead-Native Admin Console',
            desc: 'Opt-in /admin console with Privacy Mask (default ON), 7/14/30d trends, unit-aware quota controls, active admin session management, GC dry-run, and audited VACUUM backups.',
          },
          {
            icon: 'gauge',
            title: 'Production Abuse & Access Controls',
            desc: 'Passwordless email OTP, step-up verification for destructive actions, per-IP admin login lockout (5 failures / 15m), registration allowlists, and smart snapshot auto-pruning.',
          },
          {
            icon: 'eyeoff',
            title: 'Privacy-First Observability',
            desc: 'Client IPs stay strictly in RAM for rate limiting (IPv6 /64 bucketed). Access JWTs carry opaque IDs only, and audit exports/backups are always audit-logged with operator reasons.',
          },
        ],
        e2eeEyebrow: 'Zero-Knowledge Architecture',
        e2eeTitle: 'Transparent privacy boundary — what the server sees vs never sees',
        e2eeSub:
          'Encryption alone is not enough if raw ciphertext and KDF salts leak casually through admin panels. Here is the exact boundary enforced by FluentRead Cloud.',
        boundaryMetaTitle: 'Metadata Stored for Operations',
        boundaryMetaSub: 'Minimum operational signals needed for auth, quotas, and sync integrity',
        boundaryMetaItems: [
          { k: 'Email address', v: 'Strictly for OTP login, step-up alerts, and registration policy (masked in Admin Privacy Mask & audit logs).' },
          { k: 'Device sessions', v: 'Device name, platform, and last active timestamp so you or admins can revoke lost devices.' },
          { k: 'Slot metadata', v: 'Fixed slot names (settings, vocabulary, corrections, materials), byte size, ETag, and revision count.' },
          { k: 'Truncated integrity proof', v: 'Admin API exposes only sha256_prefix (12 hex) & 8+4 hex cipher_fingerprint—proving encryption without exposing payload.' },
        ],
        boundaryNeverTitle: 'Strictly Never Visible to Server or Admin',
        boundaryNeverSub: 'Zero plaintext on the wire, in SQLite, or in any /api/admin/* endpoint',
        boundaryNeverItems: [
          { k: 'Sync passphrase & keys', v: 'Passphrase, PBKDF2 KEK, random 256-bit VMK, and per-upload HKDF subkeys never leave browser memory.' },
          { k: 'Settings & API keys', v: 'Translation providers, OpenAI/DeepL API keys, custom rules, vocabulary, and materials stay AES-256-GCM encrypted.' },
          { k: 'Offline brute-force material in Admin API', v: 'kdf_salt, wrapped_vmk, iv_b64, and raw ciphertext bytes are strictly withheld from all /api/admin/* responses.' },
          { k: 'Persistent client IP logs', v: 'Sync/auth rate-limit IPs stay RAM-only (IPv6 /64 bucketed); access JWTs contain zero email PII.' },
        ],
        boundaryNote:
          'Why withhold raw ciphertext & kdf_salt from Admin APIs? If an admin cookie were ever stolen, exposing wrapped_vmk + kdf_salt + raw ciphertext would let an attacker run offline GPU passphrase cracking. Keeping them strictly out of /api/admin/* closes that attack surface.',
        deployEyebrow: 'Deploy in 60 Seconds',
        deployTitle: 'From clone to encrypted multi-device sync in 3 steps',
        deploySub:
          'Start with hardened Docker Compose or a single static binary — then connect your FluentRead browser extension in seconds.',
        consoleEyebrow: 'Built-in Web Console',
        consoleTitle: 'Public Status Portal + Zero-Knowledge Admin Console',
        consoleSub:
          'Both interfaces follow FluentRead DESIGN.md, are embedded straight into the Go binary with zero external CDNs, and support Light/Dark themes and ZH/EN.',
        tracksEyebrow: 'Simple + Detailed Documentation',
        tracksTitle: 'Start fast, or dive straight into technical specs',
        tracksSub:
          'Choose the Quick Start track to get online in minutes, or jump into the Technical Reference for reverse proxies, environment variables, HTTP APIs, and threat modeling.',
        simpleBadge: 'Quick Start · 5 min',
        simpleTitle: 'Quick Start Track',
        simpleDesc: 'Step-by-step guides to deploy, connect FluentRead, and operate the Admin Console.',
        simpleLinks: [
          { text: 'Introduction & Core Features', href: '/guide/introduction' },
          { text: '60-Second Quick Start', href: '/guide/quick-start' },
          { text: 'Connect FluentRead Extension', href: '/guide/connect-extension' },
          { text: 'Admin Console & Privacy Mask Guide', href: '/guide/admin-console' },
          { text: 'FAQ & Troubleshooting', href: '/guide/faq' },
        ],
        detailBadge: 'Engineering Reference',
        detailTitle: 'Detailed Technical Reference',
        detailDesc: 'Complete specs for production operations, 30+ config vars, HTTP APIs, and ZK governance.',
        detailLinks: [
          { text: 'Production Deployment (Caddy / Nginx / systemd)', href: '/reference/deployment' },
          { text: 'Full Configuration Reference (30+ Vars)', href: '/reference/configuration' },
          { text: 'HTTP API Reference (/v1/* & /api/admin/*)', href: '/reference/api' },
          { text: 'Zero-Knowledge Security & Threat Model', href: '/reference/security' },
          { text: 'Local Development & Contributing', href: '/reference/development' },
        ],
        stats: [
          { num: '1 Binary', label: 'Go 1.23 API + SQLite + Embedded Console' },
          { num: '600,000', label: 'PBKDF2-SHA256 Key Derivation Iterations' },
          { num: '500 KiB', label: 'Default Per-User Quota (Unit-Aware Override)' },
          { num: '0 Leaks', label: 'No Plaintext, Raw Ciphertext, or Salt in /admin' },
        ],
        ctaBannerTitle: 'Own your FluentRead sync cloud today',
        ctaBannerDesc:
          'Deploy in 60 seconds with Docker Compose, keep every API key and wordbook end-to-end encrypted, and govern your instance with transparent zero-knowledge controls.',
        ctaBannerPrimary: 'Deploy Now',
        ctaBannerSecondary: 'Explore API Reference',
      }
    : {
        pill: 'FluentRead 官方同步服务端 · 零知识端到端加密 · Go 1.23 + SQLite',
        titleStart: '自托管云同步，',
        titleAccent: '服务端零明文。',
        desc: 'FluentRead（流畅阅读）官方开源零知识端到端加密云备份与多设备同步服务端。单个 Go 静态二进制集成嵌入式 SQLite 与 FluentRead 原生风格管理后台，60 秒完成私有部署。',
        ctaPrimary: '60 秒快速部署',
        ctaSecondary: '查看文档',
        ctaGithub: 'GitHub',
        trust: [
          '客户端零知识 E2EE（PBKDF2 60 万次 + AES-256-GCM）',
          '单文件静态 Go 二进制 + 内嵌 SQLite WAL',
          '管理后台严禁暴露原始密文、盐值与封装主密钥',
          '100% MIT 开源 · 零外部数据库与 CDN 依赖',
        ],
        whyEyebrow: '为什么选择 FluentRead Cloud',
        whyTitle: '坦诚的零知识安全架构，60 秒极简上手',
        whySub:
          '为个人、实验室与团队打造的私有同步服务端：让配置、翻译 API Key 与生词本安全跨设备同步，无需将隐私托管给任何第三方。',
        features: [
          {
            icon: 'shield',
            title: '真正的零知识端到端加密',
            desc: '同步口令、KEK、主密钥 VMK 与每次上传的 HKDF 子密钥永不离开浏览器扩展。服务端与管理后台绝不接触任何设置、API Key 或生词本明文。',
          },
          {
            icon: 'lock',
            title: '防离线爆破的零知识治理',
            desc: '所有 /api/admin/* 接口严格扣留原始密文、kdf_salt 与 wrapped_vmk，仅暴露截断密文指纹用于完整性核验，即便管理会话泄露也无法离线 GPU 爆破。',
          },
          {
            icon: 'box',
            title: '单文件二进制 + 内嵌 SQLite',
            desc: '纯 Go 1.23 标准库（CGO_ENABLED=0）与加固 SQLite（WAL、secure_delete=ON、0600 权限）。无需 PostgreSQL、Redis 或对象存储。',
          },
          {
            icon: 'chart',
            title: 'FluentRead 原生风格管理后台',
            desc: '可选 /admin 控制台：默认开启隐私遮罩、7/14/30 天活跃趋势、清晰的 KB/MB 配额控制、活跃管理员会话管理、GC 干跑预览与审计留痕备份。',
          },
          {
            icon: 'gauge',
            title: '生产级防滥用与访问控制',
            desc: '无密码邮箱 OTP 登录、高危操作二次验证、管理登录按 IP 暴力锁定（15 分钟 5 次失败触发 429）、注册白名单策略与旧快照自动裁剪。',
          },
          {
            icon: 'eyeoff',
            title: '隐私优先的可观测设计',
            desc: '客户端限流 IP 仅驻留内存（IPv6 按 /64 归桶），Access JWT 不含邮箱明文，高危操作支持填写运维原因并完整记入脱敏审计日志。',
          },
        ],
        e2eeEyebrow: '零知识安全边界',
        e2eeTitle: '坦诚透明：服务端能看到什么 vs 永不可见',
        e2eeSub:
          '仅仅加密正文还不够——如果在管理后台随意暴露原始密文与 KDF 盐值，依然会引入离线暴力破解面。以下是 FluentRead Cloud 严格执行的边界：',
        boundaryMetaTitle: '服务端仅存的运维元数据',
        boundaryMetaSub: '维持账号认证、配额治理与同步一致性所需的最小元数据',
        boundaryMetaItems: [
          { k: '邮箱地址', v: '仅用于 OTP 验证码登录、高危提醒与注册准入（管理后台默认「隐私遮罩」且审计日志脱敏）。' },
          { k: '设备会话', v: '设备名称、平台与最近活跃时间，便于用户或管理员随时吊销丢失设备。' },
          { k: '槽位元数据', v: '固定槽位名（settings、vocabulary、corrections、materials）、密文字节数、ETag 与版本号。' },
          { k: '截断完整性指纹', v: '管理接口仅展示 12 位 sha256_prefix 与 8+4 位 cipher_fingerprint，证明已加密而不泄露可爆破载荷。' },
        ],
        boundaryNeverTitle: '服务端与管理后台永不可见',
        boundaryNeverSub: '网络传输、SQLite 与全部 /api/admin/* 接口均零明文暴露',
        boundaryNeverItems: [
          { k: '同步口令与密钥', v: '口令、PBKDF2 KEK、256 位随机 VMK 与单次上传 HKDF 子密钥永不离开浏览器内存。' },
          { k: '配置、API Key 与生词本', v: '所有翻译服务密钥、译文样式、自定义规则、生词本与学习素材全程为客户端 AES-256-GCM 密文。' },
          { k: '管理接口中的离线爆破素材', v: 'kdf_salt、wrapped_vmk、iv_b64 与完整原始密文严格禁止出现在任何 /api/admin/* 响应中。' },
          { k: '持久化客户端 IP 日志', v: '同步/认证限流 IP 仅驻留内存（IPv6 按 /64 归桶）；Access JWT 不包含任何邮箱明文。' },
        ],
        boundaryNote:
          '为什么管理接口连原始密文和 kdf_salt 也不暴露？因为如果管理员会话被盗，攻击者一旦同时拿到 wrapped_vmk + kdf_salt + 原始密文，就能在本地 GPU 上离线爆破弱口令。将它们严格隔绝在 /api/admin/* 之外，从根源上关闭这条攻击路径。',
        deployEyebrow: '60 秒快速部署',
        deployTitle: '三步完成私有云同步上线',
        deploySub:
          '支持加固 Docker Compose 一键部署或单个 Go 静态二进制启动，随后在 FluentRead 扩展中填入地址即可同步。',
        consoleEyebrow: '内置 Web 控制台',
        consoleTitle: '公开状态页 + 零知识管理后台，开箱即用',
        consoleSub:
          '界面完全遵循 FluentRead DESIGN.md 设计规范，内嵌于单 Go 二进制中，零外部 CDN 请求，原生支持浅色/深色与中/英文切换。',
        tracksEyebrow: '简单上手 + 详细文档',
        tracksTitle: '既能一分钟跑起来，也能查清每个技术细节',
        tracksSub:
          '左侧面向快速自托管与日常使用，右侧提供生产反代、全量环境变量、HTTP API 契约与零知识安全治理规范。',
        simpleBadge: '新手友好 · 5 分钟上手',
        simpleTitle: '快速上手指南',
        simpleDesc: '用最简步骤完成私有部署、浏览器扩展接入与管理后台日常运维。',
        simpleLinks: [
          { text: '简介与核心特性', href: '/guide/introduction' },
          { text: '60 秒快速部署（Docker / 二进制）', href: '/guide/quick-start' },
          { text: '连接 FluentRead 浏览器扩展', href: '/guide/connect-extension' },
          { text: '管理后台与隐私遮罩使用指南', href: '/guide/admin-console' },
          { text: '常见问题与排错', href: '/guide/faq' },
        ],
        detailBadge: '深度技术参考',
        detailTitle: '详细技术文档',
        detailDesc: '覆盖生产级反代运维、全量配置项、完整 HTTP API 与零知识治理安全模型。',
        detailLinks: [
          { text: '生产部署与运维（Caddy / Nginx / systemd）', href: '/reference/deployment' },
          { text: '完整配置参考（30+ 环境变量与 CLI）', href: '/reference/configuration' },
          { text: 'HTTP API 参考（/v1/* 与 /api/admin/*）', href: '/reference/api' },
          { text: '零知识安全架构与威胁模型', href: '/reference/security' },
          { text: '本地开发与贡献指南', href: '/reference/development' },
        ],
        stats: [
          { num: '1 个二进制', label: '集成 Go 1.23 API + SQLite + 原生控制台' },
          { num: '600,000', label: 'PBKDF2-SHA256 本地密钥派生迭代次数' },
          { num: '500 KiB', label: '默认单用户配额（支持按用户 KB/MB 覆写）' },
          { num: '0 暴露', label: '管理后台绝不返回明文、原始密文或密钥盐值' },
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
            <div class="frc-brand-row">
              <img :src="withBase('/brand-icon.png')" alt="FluentRead" width="22" height="22" />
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
                <svg class="frc-trust-icon" width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
                  <path d="M20 6 9 17l-5-5" />
                </svg>
                <span>{{ item }}</span>
              </div>
            </div>
          </div>

          <!-- Live-style Envelope Card -->
          <div class="frc-hero-visual">
            <div class="frc-window-bar">
              <div class="frc-window-dots">
                <span></span><span></span><span></span>
              </div>
              <span class="frc-window-label">GET /api/admin/users/{id}</span>
              <span class="frc-window-badge">ZK Verified</span>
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
                  <div class="frc-mini-metric-label">{{ isEn ? 'Admin API' : '管理接口' }}</div>
                  <div class="frc-mini-metric-val">0 Raw Bytes</div>
                </div>
              </div>

              <div class="frc-packet-box">
                <div class="frc-packet-head">
                  <span>{{ isEn ? 'Safe Envelope Proof in Admin API' : '管理后台可见的安全信封证明' }}</span>
                  <span class="frc-packet-tag">No wrapped_vmk / salt</span>
                </div>
                <pre style="margin: 0; white-space: pre-wrap;">{
  "slot": "settings",
  "schema_version": 1,
  "byte_size": 14820,
  "sha256_prefix": "9f3c7a21e0b4",
  "cipher_fingerprint": "a1b2c3d4...ef90",
  "is_opaque_ciphertext": true
}</pre>
              </div>

              <div class="frc-hero-foot-note">
                <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
                  <rect width="18" height="11" x="3" y="11" rx="2" ry="2" />
                  <path d="M7 11V7a5 5 0 0 1 10 0v4" />
                </svg>
                <span>{{
                  isEn
                    ? 'Raw ciphertext, kdf_salt, and wrapped_vmk are never returned by Admin APIs.'
                    : '管理接口绝不返回原始密文、kdf_salt 与 wrapped_vmk。'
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
              <svg v-if="feat.icon === 'shield'" width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round">
                <path d="M12 22s8-4 8-10V5l-8-3-8 3v7c0 6 8 10 8 10z" />
                <path d="m9 12 2 2 4-4" />
              </svg>
              <svg v-else-if="feat.icon === 'lock'" width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round">
                <rect width="18" height="11" x="3" y="11" rx="2" ry="2" />
                <path d="M7 11V7a5 5 0 0 1 10 0v4" />
              </svg>
              <svg v-else-if="feat.icon === 'box'" width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round">
                <path d="M21 8a2 2 0 0 0-1-1.73l-7-4a2 2 0 0 0-2 0l-7 4A2 2 0 0 0 3 8v8a2 2 0 0 0 1 1.73l7 4a2 2 0 0 0 2 0l7-4A2 2 0 0 0 21 16Z" />
                <path d="m3.3 7 8.7 5 8.7-5" />
                <path d="M12 22V12" />
              </svg>
              <svg v-else-if="feat.icon === 'chart'" width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round">
                <path d="M3 3v18h18" />
                <path d="m19 9-5 5-4-4-3 3" />
              </svg>
              <svg v-else-if="feat.icon === 'gauge'" width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round">
                <path d="m12 14 4-4" />
                <path d="M3.34 19a10 10 0 1 1 17.32 0" />
              </svg>
              <svg v-else width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round">
                <path d="M9.88 9.88a3 3 0 1 0 4.24 4.24" />
                <path d="M10.73 5.08A10.43 10.43 0 0 1 12 5c7 0 10 7 10 7a13.16 13.16 0 0 1-1.67 2.68" />
                <path d="M6.61 6.61A13.526 13.526 0 0 0 2 12s3 7 10 7a9.74 9.74 0 0 0 5.39-1.61" />
                <line x1="2" x2="22" y1="2" y2="22" />
              </svg>
            </div>
            <h3>{{ feat.title }}</h3>
            <p>{{ feat.desc }}</p>
          </div>
        </div>
      </div>
    </section>

    <!-- Interactive E2EE Flow + Honest Server Sees vs Never Sees -->
    <section class="frc-section">
      <div class="frc-container">
        <div class="frc-section-header">
          <span class="frc-eyebrow">{{ copy.e2eeEyebrow }}</span>
          <h2 class="frc-section-title">{{ copy.e2eeTitle }}</h2>
          <p class="frc-section-sub">{{ copy.e2eeSub }}</p>
        </div>

        <E2eeFlowDiagram :lang="lang" />

        <!-- Honest Visibility Boundary -->
        <div class="frc-boundary-grid">
          <div class="frc-boundary-card">
            <div class="frc-boundary-head">
              <span class="frc-boundary-icon meta" aria-hidden="true">
                <svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round">
                  <path d="M2 12s3-7 10-7 10 7 10 7-3 7-10 7-10-7-10-7Z" />
                  <circle cx="12" cy="12" r="3" />
                </svg>
              </span>
              <div>
                <h3>{{ copy.boundaryMetaTitle }}</h3>
                <p class="frc-boundary-sub">{{ copy.boundaryMetaSub }}</p>
              </div>
            </div>
            <ul class="frc-boundary-list">
              <li v-for="item in copy.boundaryMetaItems" :key="item.k">
                <span class="frc-boundary-dot"></span>
                <span><strong>{{ item.k }}</strong> — {{ item.v }}</span>
              </li>
            </ul>
          </div>

          <div class="frc-boundary-card never">
            <div class="frc-boundary-head">
              <span class="frc-boundary-icon never" aria-hidden="true">
                <svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round">
                  <path d="M9.88 9.88a3 3 0 1 0 4.24 4.24" />
                  <path d="M10.73 5.08A10.43 10.43 0 0 1 12 5c7 0 10 7 10 7a13.16 13.16 0 0 1-1.67 2.68" />
                  <path d="M6.61 6.61A13.526 13.526 0 0 0 2 12s3 7 10 7a9.74 9.74 0 0 0 5.39-1.61" />
                  <line x1="2" x2="22" y1="2" y2="22" />
                </svg>
              </span>
              <div>
                <h3>{{ copy.boundaryNeverTitle }}</h3>
                <p class="frc-boundary-sub">{{ copy.boundaryNeverSub }}</p>
              </div>
            </div>
            <ul class="frc-boundary-list">
              <li v-for="item in copy.boundaryNeverItems" :key="item.k">
                <span class="frc-boundary-dot"></span>
                <span><strong>{{ item.k }}</strong> — {{ item.v }}</span>
              </li>
            </ul>
          </div>
        </div>

        <div class="frc-boundary-note">{{ copy.boundaryNote }}</div>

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
