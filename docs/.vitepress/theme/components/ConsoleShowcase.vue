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
          label: 'Admin Overview & Analytics',
          route: '/admin',
          caption:
            'Real-time KPIs, 7/14/30-day activity & sync trends, quota distribution, SQLite WAL/freelist health, and security posture.',
          light: '/images/admin-overview-light.png',
          dark: '/images/admin-overview-dark.png',
          alt: 'FluentRead Cloud Admin Console Overview and Analytics',
        },
        {
          id: 'portal' as const,
          label: 'Public Status Portal',
          route: '/',
          caption:
            'Shareable instance status page with one-click copyable endpoint URL, registration policy, default quota limits, and E2EE explainer.',
          light: '/images/portal-light.png',
          dark: '/images/portal-dark.png',
          alt: 'FluentRead Cloud Public Status Portal',
        },
        {
          id: 'users' as const,
          label: 'Users & Quotas',
          route: '/admin/users',
          caption:
            'Inspect ciphertext-only slot metadata, adjust per-user quotas, suspend accounts, revoke individual devices, or review recent user audit logs.',
          light: '/images/admin-users-drawer.png',
          dark: '/images/admin-users-drawer.png',
          alt: 'FluentRead Cloud User Quota and Metadata Drawer',
        },
        {
          id: 'storage' as const,
          label: 'Storage & SQLite',
          route: '/admin/storage',
          caption:
            'SQLite Main/WAL/Freelist breakdown, slot ciphertext distribution, GC dry-run preview before cleanup, WAL checkpoint delta, and one-click VACUUM INTO backup.',
          light: '/images/admin-storage-light.png',
          dark: '/images/admin-storage-light.png',
          alt: 'FluentRead Cloud Storage and SQLite Maintenance',
        },
        {
          id: 'audit' as const,
          label: 'Security & Audit',
          route: '/admin/security',
          caption:
            'Searchable, filterable privacy-masked audit logs with top-action chips, live auto-refresh, CSV/JSON export, 10-point security checklist, and mailer diagnostics.',
          light: '/images/admin-audit-light.png',
          dark: '/images/admin-audit-light.png',
          alt: 'FluentRead Cloud Security Audit Logs and Export',
        },
      ]
    : [
        {
          id: 'overview' as const,
          label: '管理总览与统计分析',
          route: '/admin',
          caption:
            '实时运营 KPI、7/14/30 天活跃与同步趋势图、配额分布、SQLite WAL/空闲页健康状态与安全自检清单。',
          light: '/images/admin-overview-light.png',
          dark: '/images/admin-overview-dark.png',
          alt: 'FluentRead Cloud 管理后台总览与统计界面',
        },
        {
          id: 'portal' as const,
          label: '公开状态页',
          route: '/',
          caption:
            '可直接分享给用户的公开接入页：展示服务健康状态、一键复制同步地址、注册策略、配额说明与零知识加密图解。',
          light: '/images/portal-light.png',
          dark: '/images/portal-dark.png',
          alt: 'FluentRead Cloud 公开状态页预览',
        },
        {
          id: 'users' as const,
          label: '用户与配额',
          route: '/admin/users',
          caption:
            '仅展示密文元数据与槽位用量：支持单用户配额调整、停用/恢复账号、单设备会话吊销与近期用户审计事件追踪。',
          light: '/images/admin-users-drawer.png',
          dark: '/images/admin-users-drawer.png',
          alt: 'FluentRead Cloud 用户配额与密文元数据抽屉',
        },
        {
          id: 'storage' as const,
          label: '存储与 SQLite 维护',
          route: '/admin/storage',
          caption:
            '直观展示 SQLite 主库/WAL/空闲页构成、各槽位密文占比、GC 干跑预览与清理、WAL 检查点前后对比及一键 VACUUM INTO 在线备份。',
          light: '/images/admin-storage-light.png',
          dark: '/images/admin-storage-light.png',
          alt: 'FluentRead Cloud 存储分析与 SQLite 维护界面',
        },
        {
          id: 'audit' as const,
          label: '安全与审计日志',
          route: '/admin/security',
          caption:
            '支持全文检索、多维筛选、高频动作快捷标签、15 秒实时刷新、CSV/JSON 导出、10 项安全基线自检清单与在线发信诊断。',
          light: '/images/admin-audit-light.png',
          dark: '/images/admin-audit-light.png',
          alt: 'FluentRead Cloud 安全审计日志与导出界面',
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
  gap: 16px;
}

.showcase-controls {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 14px;
  flex-wrap: wrap;
}

.showcase-tabs {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}

.showcase-tab {
  padding: 9px 16px;
  border-radius: 10px;
  border: 1px solid var(--frc-line);
  background: var(--frc-surface);
  color: var(--frc-muted);
  font-size: 13.5px;
  font-weight: 600;
  cursor: pointer;
  transition: all 0.16s ease;
}

.showcase-tab:hover {
  color: var(--frc-ink);
  border-color: var(--frc-line-strong);
}

.showcase-tab.active {
  background: var(--frc-brand-soft);
  border-color: var(--frc-brand-border);
  color: var(--frc-brand-strong);
}

.showcase-theme-pills {
  display: inline-flex;
  padding: 3px;
  border-radius: 10px;
  background: var(--frc-surface-soft);
  border: 1px solid var(--frc-line);
}

.theme-pill {
  padding: 5px 12px;
  border-radius: 7px;
  border: none;
  background: transparent;
  color: var(--frc-muted);
  font-size: 12.5px;
  font-weight: 600;
  cursor: pointer;
}

.theme-pill.active {
  background: var(--frc-surface);
  color: var(--frc-ink);
  box-shadow: var(--frc-shadow-sm);
}

.showcase-frame {
  background: var(--frc-surface);
  border: 1px solid var(--frc-line);
  border-radius: 18px;
  overflow: hidden;
  box-shadow: var(--frc-shadow-lg);
}

.showcase-topbar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding: 12px 16px;
  background: var(--frc-surface-soft);
  border-bottom: 1px solid var(--frc-line);
}

.showcase-url {
  font-family: var(--vp-font-family-mono);
  font-size: 12px;
  color: var(--frc-muted);
  background: var(--frc-surface);
  border: 1px solid var(--frc-line);
  padding: 4px 14px;
  border-radius: 999px;
  max-width: 100%;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.showcase-chip {
  font-size: 11px;
  font-weight: 700;
  color: var(--frc-brand-strong);
  background: var(--frc-brand-soft);
  border: 1px solid var(--frc-brand-border);
  padding: 3px 9px;
  border-radius: 999px;
  white-space: nowrap;
}

.showcase-img-wrap {
  background: var(--vp-c-bg-alt);
  line-height: 0;
}

.showcase-img-wrap img {
  width: 100%;
  height: auto;
  display: block;
}

.showcase-caption {
  padding: 14px 20px;
  font-size: 13.5px;
  line-height: 1.6;
  color: var(--frc-muted);
  border-top: 1px solid var(--frc-line);
  background: var(--frc-surface);
}

@media (max-width: 640px) {
  .showcase-chip {
    display: none;
  }
}
</style>
