<script setup lang="ts">
import { computed, ref } from 'vue'
import { useData, withBase } from 'vitepress'

const props = withDefaults(defineProps<{ lang?: 'zh' | 'en' }>(), { lang: 'zh' })
const isEn = computed(() => props.lang === 'en')
const { isDark } = useData()

const activeView = ref<'overview' | 'portal' | 'users' | 'storage' | 'audit'>('overview')
const previewMode = ref<'auto' | 'light' | 'dark'>('auto')

const effectiveDark = computed(() => {
  if (previewMode.value === 'auto') return isDark.value
  return previewMode.value === 'dark'
})

const views = computed(() =>
  isEn.value
    ? [
        {
          id: 'overview' as const,
          label: 'Admin Overview',
          route: '/admin',
          caption:
            '4 high-signal KPIs, 7/14/30-day activity trends, quota distribution, and Privacy Mask toggle (default ON) to protect user PII during operations.',
          light: '/images/admin-overview-light.png',
          dark: '/images/admin-overview-dark.png',
          alt: 'FluentRead Cloud Admin Console Overview and Analytics',
        },
        {
          id: 'portal' as const,
          label: 'Public Status Portal',
          route: '/',
          caption:
            'Calm FluentRead-native portal for extension users: one-click copyable endpoint, transparent privacy boundary, 3-step setup guide, and hidden admin entry by default in prod.',
          light: '/images/portal-light.png',
          dark: '/images/portal-dark.png',
          alt: 'FluentRead Cloud Public Status Portal',
        },
        {
          id: 'users' as const,
          label: 'Users & ZK Inspector',
          route: '/admin/users',
          caption:
            'Unit-aware quota control, per-device revocation, operator reason audit prompt, and Zero-Knowledge Envelope Inspector (truncated fingerprint only — zero raw ciphertext or wrapped keys).',
          light: '/images/admin-users-drawer.png',
          dark: '/images/admin-users-drawer.png',
          alt: 'FluentRead Cloud User Quota and Zero-Knowledge Envelope Inspector',
        },
        {
          id: 'storage' as const,
          label: 'Storage & Backups',
          route: '/admin/storage',
          caption:
            'Slot ciphertext breakdown, GC dry-run preview before cleanup, WAL checkpoint delta, security-warned audited VACUUM INTO backup, and collapsible SQLite diagnostics.',
          light: '/images/admin-storage-light.png',
          dark: '/images/admin-storage-light.png',
          alt: 'FluentRead Cloud Storage and SQLite Maintenance',
        },
        {
          id: 'audit' as const,
          label: 'Security & Audit',
          route: '/admin/security',
          caption:
            'Privacy-masked audit logs with operator reasons & audited CSV/JSON export, Active Admin Sessions revocation, 10-point Security Checklist, and Mailer Test diagnostics.',
          light: '/images/admin-audit-light.png',
          dark: '/images/admin-audit-light.png',
          alt: 'FluentRead Cloud Security Audit Logs and Active Admin Sessions',
        },
      ]
    : [
        {
          id: 'overview' as const,
          label: '管理总览',
          route: '/admin',
          caption:
            '4 项核心 KPI、7/14/30 天业务活跃趋势图、配额分布与默认开启的「隐私遮罩」，在运维演示或截屏时默认保护用户邮箱隐私。',
          light: '/images/admin-overview-light.png',
          dark: '/images/admin-overview-dark.png',
          alt: 'FluentRead Cloud 管理后台总览与统计界面',
        },
        {
          id: 'portal' as const,
          label: '公开状态页',
          route: '/',
          caption:
            '面向 FluentRead 扩展用户的极简状态页：一键复制同步地址、透明隐私边界对比、3 步扩展接入指引；生产模式默认隐藏后台入口。',
          light: '/images/portal-light.png',
          dark: '/images/portal-dark.png',
          alt: 'FluentRead Cloud 公开状态页预览',
        },
        {
          id: 'users' as const,
          label: '用户与零知识检查器',
          route: '/admin/users',
          caption:
            '支持 KB/MB 清晰单位配额调整、单设备会话吊销、高危操作原因留痕，以及零知识密文信封检查器（仅展示截断指纹，绝不暴露原始密文与密钥盐值）。',
          light: '/images/admin-users-drawer.png',
          dark: '/images/admin-users-drawer.png',
          alt: 'FluentRead Cloud 用户配额与零知识密文信封检查器',
        },
        {
          id: 'storage' as const,
          label: '存储与在线备份',
          route: '/admin/storage',
          caption:
            '各槽位密文占比、GC 干跑预览与清理、WAL 检查点前后对比、带安全风险提示与审计留痕的 VACUUM INTO 在线备份，以及可折叠数据库底层诊断。',
          light: '/images/admin-storage-light.png',
          dark: '/images/admin-storage-light.png',
          alt: 'FluentRead Cloud 存储分析与 SQLite 维护界面',
        },
        {
          id: 'audit' as const,
          label: '安全与审计日志',
          route: '/admin/security',
          caption:
            '支持隐私遮罩、全文检索与审计留痕的 CSV/JSON 导出、活跃管理员会话管理与强制下线、10 项安全基线自检清单及发信诊断。',
          light: '/images/admin-audit-light.png',
          dark: '/images/admin-audit-light.png',
          alt: 'FluentRead Cloud 安全审计日志与管理员会话界面',
        },
      ],
)

const currentView = computed(() => views.value.find((v) => v.id === activeView.value) || views.value[0])
const currentSrc = computed(() =>
  withBase(effectiveDark.value ? currentView.value.dark : currentView.value.light),
)
</script>

<template>
  <div class="showcase-shell">
    <div class="showcase-controls">
      <div class="showcase-tabs" role="tablist">
        <button
          v-for="item in views"
          :key="item.id"
          type="button"
          role="tab"
          :aria-selected="activeView === item.id"
          class="showcase-tab"
          :class="{ active: activeView === item.id }"
          @click="activeView = item.id"
        >
          {{ item.label }}
        </button>
      </div>

      <div class="showcase-theme-pills" role="group" :aria-label="isEn ? 'Preview theme' : '预览主题'">
        <button
          type="button"
          class="theme-pill"
          :class="{ active: previewMode === 'light' || (previewMode === 'auto' && !isDark) }"
          @click="previewMode = 'light'"
        >
          {{ isEn ? 'Light' : '浅色' }}
        </button>
        <button
          type="button"
          class="theme-pill"
          :class="{ active: previewMode === 'dark' || (previewMode === 'auto' && isDark) }"
          @click="previewMode = 'dark'"
        >
          {{ isEn ? 'Dark' : '深色' }}
        </button>
      </div>
    </div>

    <div class="showcase-frame">
      <div class="showcase-topbar">
        <div class="frc-window-dots">
          <span></span><span></span><span></span>
        </div>
        <div class="showcase-url">https://cloud.yourdomain.com{{ currentView.route }}</div>
        <div class="showcase-chip">{{ isEn ? 'Embedded in Binary' : '内嵌单二进制' }}</div>
      </div>
      <div class="showcase-img-wrap">
        <img :src="currentSrc" :alt="currentView.alt" loading="lazy" />
      </div>
      <div class="showcase-caption">
        {{ currentView.caption }}
      </div>
    </div>
  </div>
</template>

<style scoped>
.showcase-shell {
  display: flex;
  flex-direction: column;
  gap: 14px;
}

.showcase-controls {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  flex-wrap: wrap;
}

.showcase-tabs {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
}

.showcase-tab {
  min-height: 36px;
  padding: 0 14px;
  border-radius: var(--fr-radius-sm);
  border: 1px solid var(--fr-line);
  background: var(--fr-surface);
  color: var(--fr-muted);
  font-size: 13px;
  font-weight: 600;
  cursor: pointer;
  transition: color var(--fr-duration-fast) var(--fr-ease-out),
    border-color var(--fr-duration-fast) var(--fr-ease-out),
    background-color var(--fr-duration-fast) var(--fr-ease-out);
}

.showcase-tab:hover {
  color: var(--fr-ink);
  border-color: var(--fr-line-strong);
}

.showcase-tab.active {
  background: var(--fr-brand-soft);
  border-color: var(--fr-brand-border);
  color: var(--fr-brand-strong);
}

.showcase-theme-pills {
  display: inline-flex;
  padding: 3px;
  border-radius: var(--fr-radius-sm);
  background: var(--fr-surface-soft);
  border: 1px solid var(--fr-line);
}

.theme-pill {
  padding: 4px 11px;
  border-radius: var(--fr-radius-xs);
  border: none;
  background: transparent;
  color: var(--fr-muted);
  font-size: 12px;
  font-weight: 600;
  cursor: pointer;
  transition: color var(--fr-duration-instant) var(--fr-ease-out),
    background-color var(--fr-duration-instant) var(--fr-ease-out);
}

.theme-pill.active {
  background: var(--fr-surface);
  color: var(--fr-ink);
  box-shadow: var(--fr-shadow-xs);
}

.showcase-frame {
  background: var(--fr-surface);
  border: 1px solid var(--fr-line);
  border-radius: var(--fr-radius-lg);
  overflow: hidden;
  box-shadow: var(--fr-shadow-md);
}

.showcase-topbar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding: 10px 14px;
  background: var(--fr-surface-soft);
  border-bottom: 1px solid var(--fr-line);
}

.showcase-url {
  font-family: var(--vp-font-family-mono);
  font-size: 12px;
  color: var(--fr-muted);
  background: var(--fr-surface);
  border: 1px solid var(--fr-line);
  padding: 3px 12px;
  border-radius: var(--fr-radius-full);
  max-width: 100%;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.showcase-chip {
  font-size: 11px;
  font-weight: 600;
  color: var(--fr-muted);
  background: var(--fr-surface);
  border: 1px solid var(--fr-line);
  padding: 2px 9px;
  border-radius: var(--fr-radius-full);
  white-space: nowrap;
}

.showcase-img-wrap {
  background: var(--fr-canvas);
  line-height: 0;
}

.showcase-img-wrap img {
  width: 100%;
  height: auto;
  display: block;
}

.showcase-caption {
  padding: 13px 18px;
  font-size: 13px;
  line-height: 1.6;
  color: var(--fr-muted);
  border-top: 1px solid var(--fr-line);
  background: var(--fr-surface);
}

@media (max-width: 640px) {
  .showcase-chip {
    display: none;
  }
}
</style>
