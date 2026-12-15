<script setup lang="ts">
import { computed, ref } from 'vue'

const props = withDefaults(defineProps<{ lang?: 'zh' | 'en' }>(), { lang: 'zh' })
const isEn = computed(() => props.lang === 'en')

const activeTab = ref<'docker' | 'binary' | 'extension'>('docker')
const copied = ref(false)
let copyTimer: ReturnType<typeof setTimeout> | null = null

const tabs = computed(() =>
  isEn.value
    ? [
        {
          id: 'docker' as const,
          step: '01',
          label: 'Docker Compose (60s)',
          title: 'Recommended for Production Self-Hosting',
          desc: 'Runs as non-root user 10001 with read-only rootfs, dropped capabilities, and persistent SQLite volume.',
          code: `git clone https://github.com/FluentRead/fluentread-cloud.git
cd fluentread-cloud
cp .env.example .env && chmod 600 .env

# Generate required 32-byte secrets & optional 24-byte Admin token:
openssl rand -hex 32   # -> JWT_SECRET
openssl rand -hex 32   # -> OTP_PEPPER
openssl rand -hex 24   # -> ADMIN_TOKEN (optional)

# Fill CORS_ORIGINS & SMTP/Resend in .env, then start:
docker compose up -d --build`,
        },
        {
          id: 'binary' as const,
          step: '02',
          label: 'Single Go Binary',
          title: 'Zero External Dependencies (CGO_ENABLED=0)',
          desc: 'Compile the embedded Vue 3 Web Console straight into one static binary with pure-Go SQLite.',
          code: `# 1. Build embedded Web Console assets
make web-install && make web-build

# 2. Build static Go binary
make build

# 3. Run locally with console OTP mailer & Admin Console enabled
ADMIN_TOKEN=dev-admin-token-change-me make dev
# Status Portal -> http://127.0.0.1:8787
# Admin Console -> http://127.0.0.1:8787/admin`,
        },
        {
          id: 'extension' as const,
          step: '03',
          label: 'Connect Extension',
          title: 'Pair FluentRead Browser Extension in 3 Steps',
          desc: 'Point the extension to your self-hosted HTTPS URL, verify your email OTP, and set your local passphrase.',
          code: `1. Open FluentRead Settings -> Cloud Backup -> FluentRead Cloud
2. Click the corner gear icon -> switch to Custom Server URL
3. Paste your server URL (e.g. https://cloud.yourdomain.com)
4. Sign in with the 6-digit email OTP
5. Create a local sync passphrase -> Encrypted multi-device sync is live`,
        },
      ]
    : [
        {
          id: 'docker' as const,
          step: '01',
          label: 'Docker Compose（60 秒）',
          title: '生产自托管推荐方式',
          desc: '默认以非 root 用户 10001 运行，只读根文件系统并剥离所有 Linux Capabilities，自动持久化 SQLite 数据卷。',
          code: `git clone https://github.com/FluentRead/fluentread-cloud.git
cd fluentread-cloud
cp .env.example .env && chmod 600 .env

# 生成必填 32 字节密钥与可选 24 字节管理后台令牌：
openssl rand -hex 32   # -> 填入 JWT_SECRET
openssl rand -hex 32   # -> 填入 OTP_PEPPER
openssl rand -hex 24   # -> 填入 ADMIN_TOKEN（可选）

# 编辑 .env 配置 CORS_ORIGINS 与 SMTP/Resend 后一键启动：
docker compose up -d --build`,
        },
        {
          id: 'binary' as const,
          step: '02',
          label: '单文件 Go 二进制',
          title: '零外部依赖（CGO_ENABLED=0 纯 Go 构建）',
          desc: '将 Vue 3 控制台内嵌编译为单个静态二进制，内置纯 Go SQLite，无需安装任何外部数据库。',
          code: `# 1. 构建内置 Web 控制台前端资源
make web-install && make web-build

# 2. 编译单个静态二进制文件
make build

# 3. 本地快速体验（验证码直接打印在终端，开启 /admin 管理后台）
ADMIN_TOKEN=dev-admin-token-change-me make dev
# 公开状态页 -> http://127.0.0.1:8787
# 管理控制台 -> http://127.0.0.1:8787/admin`,
        },
        {
          id: 'extension' as const,
          step: '03',
          label: '连接浏览器扩展',
          title: '3 步接入 FluentRead 浏览器扩展',
          desc: '在扩展中填入你的 HTTPS 服务地址，完成邮箱验证码登录并设置本地同步口令，即可跨设备自动同步。',
          code: `1. 打开 FluentRead 设置 -> 云备份 -> FluentRead 云
2. 点击角落齿轮图标 -> 切换为「自建服务地址」
3. 粘贴你的服务端地址（如 https://cloud.yourdomain.com）
4. 输入邮箱并填写 6 位验证码登录
5. 设置仅保存在本地的加密口令 -> 开启零知识多端同步`,
        },
      ],
)

const currentTab = computed(() => tabs.value.find((t) => t.id === activeTab.value) || tabs.value[0])

async function copyCode() {
  try {
    await navigator.clipboard.writeText(currentTab.value.code)
    copied.value = true
    if (copyTimer) clearTimeout(copyTimer)
    copyTimer = setTimeout(() => {
      copied.value = false
    }, 1800)
  } catch {
    copied.value = false
  }
}
</script>

<template>
  <div class="deploy-shell">
    <div class="deploy-tabs" role="tablist">
      <button
        v-for="tab in tabs"
        :key="tab.id"
        type="button"
        role="tab"
        :aria-selected="activeTab === tab.id"
        class="deploy-tab"
        :class="{ active: activeTab === tab.id }"
        @click="activeTab = tab.id; copied = false"
      >
        <span class="deploy-tab-step">{{ tab.step }}</span>
        <span>{{ tab.label }}</span>
      </button>
    </div>

    <div class="deploy-body">
      <div class="deploy-meta">
        <div>
          <h4>{{ currentTab.title }}</h4>
          <p>{{ currentTab.desc }}</p>
        </div>
        <button type="button" class="deploy-copy-btn" @click="copyCode">
          {{ copied ? (isEn ? 'Copied' : '已复制') : isEn ? 'Copy' : '复制命令' }}
        </button>
      </div>
      <pre class="deploy-pre"><code>{{ currentTab.code }}</code></pre>
    </div>
  </div>
</template>

<style scoped>
.deploy-shell {
  background: var(--fr-surface);
  border: 1px solid var(--fr-line);
  border-radius: var(--fr-radius-lg);
  overflow: hidden;
  box-shadow: var(--fr-shadow-xs);
}

.deploy-tabs {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  border-bottom: 1px solid var(--fr-line);
  background: var(--fr-surface-soft);
}

.deploy-tab {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 8px;
  padding: 13px 16px;
  font-size: 13.5px;
  font-weight: 600;
  color: var(--fr-muted);
  border: none;
  border-bottom: 2px solid transparent;
  background: transparent;
  cursor: pointer;
  transition: color var(--fr-duration-fast) var(--fr-ease-out),
    background-color var(--fr-duration-fast) var(--fr-ease-out),
    border-color var(--fr-duration-fast) var(--fr-ease-out);
}

.deploy-tab:hover {
  color: var(--fr-ink);
}

.deploy-tab.active {
  color: var(--fr-brand-strong);
  background: var(--fr-surface);
  border-bottom-color: var(--fr-brand);
}

.deploy-tab-step {
  font-family: var(--vp-font-family-mono);
  font-size: 11px;
  font-weight: 700;
  font-variant-numeric: tabular-nums;
  padding: 2px 7px;
  border-radius: var(--fr-radius-full);
  background: var(--fr-brand-soft);
  color: var(--fr-brand-strong);
}

.deploy-body {
  padding: 20px 22px 22px;
}

.deploy-meta {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 16px;
  margin-bottom: 14px;
}

.deploy-meta h4 {
  font-size: 1rem;
  font-weight: 600;
  margin: 0 0 4px;
  color: var(--fr-ink);
}

.deploy-meta p {
  font-size: 0.88rem;
  color: var(--fr-muted);
  margin: 0;
  line-height: 1.6;
}

.deploy-copy-btn {
  flex-shrink: 0;
  min-height: 34px;
  padding: 0 13px;
  border-radius: var(--fr-radius-sm);
  border: 1px solid var(--fr-line-strong);
  background: var(--fr-surface);
  color: var(--fr-ink);
  font-size: 12.5px;
  font-weight: 600;
  cursor: pointer;
  transition: border-color var(--fr-duration-fast) var(--fr-ease-out),
    color var(--fr-duration-fast) var(--fr-ease-out);
}

.deploy-copy-btn:hover {
  border-color: var(--fr-brand);
  color: var(--fr-brand-strong);
}

.deploy-pre {
  margin: 0;
  padding: 16px 18px;
  border-radius: var(--fr-radius-sm);
  background: var(--fr-code-bg);
  border: 1px solid var(--fr-code-border);
  color: var(--fr-code-fg);
  font-family: var(--vp-font-family-mono);
  font-size: 12.5px;
  line-height: 1.7;
  overflow-x: auto;
}

@media (max-width: 720px) {
  .deploy-tabs {
    grid-template-columns: 1fr;
  }

  .deploy-tab {
    justify-content: flex-start;
    border-bottom: 1px solid var(--fr-line);
  }

  .deploy-meta {
    flex-direction: column;
  }
}
</style>
