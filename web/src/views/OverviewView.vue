<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue';
import { useRouter } from 'vue-router';
import {
  Activity,
  AlertTriangle,
  ArrowUpRight,
  Ban,
  CheckCircle2,
  Clock,
  Database,
  Download,
  HardDrive,
  Laptop,
  Layers,
  RefreshCw,
  Settings,
  ShieldAlert,
  ShieldCheck,
  Sparkles,
  Users,
} from 'lucide-vue-next';
import ErrorBanner from '@/components/ErrorBanner.vue';
import SkeletonBlock from '@/components/SkeletonBlock.vue';
import ActivityTrendChart, { type ChartSeries } from '@/components/charts/ActivityTrendChart.vue';
import HorizontalBarChart, { type HorizontalBarItem } from '@/components/charts/HorizontalBarChart.vue';
import {
  api,
  isAbortError,
  isUnauthorizedError,
  type AdminAnalytics,
  type AdminOverview,
  type AnalyticsWindowDays,
} from '@/lib/api';
import { formatBytes, formatCompact, formatUptime, usagePercent } from '@/lib/format';
import { useI18n } from '@/lib/i18n';
import { useKeyboardShortcuts } from '@/lib/shortcuts';
import { useToast } from '@/lib/toast';

const { t, locale, formatAuditAction } = useI18n();
const router = useRouter();
const toast = useToast();

const data = ref<AdminOverview | null>(null);
const analytics = ref<AdminAnalytics | null>(null);
const selectedDays = ref<AnalyticsWindowDays>(14);
const loading = ref(true);
const analyticsLoading = ref(false);
const downloadingBackup = ref(false);
const errorMsg = ref('');

let fetchAbort: AbortController | null = null;
let fetchSeq = 0;
let analyticsAbort: AbortController | null = null;
let analyticsSeq = 0;

const periods: Array<{ days: AnalyticsWindowDays; labelKey: string }> = [
  { days: 7, labelKey: 'overviewPeriod7d' },
  { days: 14, labelKey: 'overviewPeriod14d' },
  { days: 30, labelKey: 'overviewPeriod30d' },
];

const isDevEnv = computed(() => Boolean(data.value && data.value.runtime.env !== 'prod'));
const suspendedCount = computed(() => data.value?.stats.suspended_users ?? 0);
const maxUsers = computed(() => data.value?.stats.max_users ?? 0);
const maxTotalStorage = computed(() => data.value?.stats.max_total_storage_bytes ?? 0);

const activeUsers7d = computed(
  () => data.value?.stats.active_users_7d ?? analytics.value?.active_users.d7 ?? 0,
);
const activeUsers30d = computed(
  () => data.value?.stats.active_users_30d ?? analytics.value?.active_users.d30 ?? 0,
);
const auditEvents24h = computed(() => data.value?.stats.audit_events_24h ?? 0);
const auditErrors24h = computed(() => data.value?.stats.audit_errors_24h ?? 0);
const auditWindowErrorRate = computed(() => {
  const rate = analytics.value?.audit_summary_window.error_rate_pct;
  if (typeof rate === 'number' && Number.isFinite(rate)) {
    return Number(rate.toFixed(1));
  }
  return 0;
});

const sqliteHealthy = computed(() => {
  if (!data.value) return true;
  const walBytes = data.value.stats.db_wal_bytes ?? 0;
  // Flag warning only if WAL grows very large (> 64 MB)
  return walBytes < 64 * 1024 * 1024;
});

const registrationLabel = computed(() => {
  const mode = data.value?.runtime.registration_mode;
  if (!mode || mode === 'open') return t('regModeOpen');
  if (mode === 'allowlist') return t('regModeAllowlist');
  if (mode === 'closed') return t('regModeClosed');
  return mode;
});

const httpsStatus = computed(() => {
  if (!data.value) return { ok: false, label: '' };
  if (data.value.security.hsts_enabled) {
    return { ok: true, label: t('postureEnabled') };
  }
  if (data.value.security.https_request) {
    return { ok: true, label: isDevEnv.value ? t('postureHttpsDev') : t('postureHttpsActive') };
  }
  return { ok: false, label: t('postureDevMode') };
});

const trendDates = computed(() => analytics.value?.trends.map((pt) => pt.date) ?? []);

const activitySeries = computed<ChartSeries[]>(() => {
  const trends = analytics.value?.trends ?? [];
  return [
    {
      key: 'sync_uploads',
      label: t('chartSeriesSyncs'),
      color: 'var(--fr-chart-1)',
      values: trends.map((pt) => pt.sync_uploads),
    },
    {
      key: 'logins',
      label: t('chartSeriesLogins'),
      color: 'var(--fr-chart-2)',
      values: trends.map((pt) => pt.logins),
    },
    {
      key: 'new_users',
      label: t('chartSeriesSignups'),
      color: 'var(--fr-chart-3)',
      values: trends.map((pt) => pt.new_users),
    },
  ];
});

const auditSeries = computed<ChartSeries[]>(() => {
  const trends = analytics.value?.trends ?? [];
  return [
    {
      key: 'audit_ok',
      label: t('chartSeriesAuditOk'),
      color: 'var(--fr-chart-3)',
      values: trends.map((pt) => pt.audit_ok),
    },
    {
      key: 'audit_warn',
      label: t('chartSeriesAuditWarn'),
      color: 'var(--fr-chart-4)',
      values: trends.map((pt) => pt.audit_warn),
    },
    {
      key: 'audit_error',
      label: t('chartSeriesAuditErr'),
      color: 'var(--fr-danger)',
      values: trends.map((pt) => pt.audit_error),
    },
  ];
});

const quotaBucketItems = computed<HorizontalBarItem[]>(() => {
  const buckets = analytics.value?.quota_buckets ?? [];
  const totalUsers = Math.max(1, buckets.reduce((acc, b) => acc + b.user_count, 0));
  return buckets.map((b) => {
    let color = 'var(--fr-chart-3)';
    if (b.min_pct >= 100) color = 'var(--fr-danger)';
    else if (b.min_pct >= 80) color = 'var(--fr-warning)';
    else if (b.min_pct >= 50) color = 'var(--fr-chart-1)';
    else if (b.min_pct >= 25) color = 'var(--fr-chart-2)';
    return {
      key: b.bucket,
      label: b.bucket,
      sublabel: b.total_bytes > 0 ? formatBytes(b.total_bytes) : undefined,
      value: b.user_count,
      displayValue: `${t('chartQuotaUsersCount', { n: b.user_count })} (${Math.round((b.user_count / totalUsers) * 100)}%)`,
      color,
    };
  });
});

function barColor(pct: number): string {
  if (pct >= 90) return 'var(--fr-danger)';
  if (pct >= 75) return 'var(--fr-warning)';
  return 'var(--fr-brand)';
}

async function load() {
  const seq = ++fetchSeq;
  fetchAbort?.abort();
  const ctrl = new AbortController();
  fetchAbort = ctrl;

  loading.value = true;
  errorMsg.value = '';
  try {
    const res = await api.getOverview(selectedDays.value, ctrl.signal);
    if (seq !== fetchSeq) return;
    data.value = res;
    if (res.analytics) {
      analytics.value = res.analytics;
    }
  } catch (err) {
    if (seq !== fetchSeq || isAbortError(err) || isUnauthorizedError(err)) return;
    errorMsg.value = err instanceof Error && err.message ? err.message : t('errNetwork');
  } finally {
    if (seq === fetchSeq) {
      loading.value = false;
    }
  }
}

async function selectPeriod(days: AnalyticsWindowDays) {
  if (selectedDays.value === days) return;
  selectedDays.value = days;

  const seq = ++analyticsSeq;
  analyticsAbort?.abort();
  const ctrl = new AbortController();
  analyticsAbort = ctrl;

  analyticsLoading.value = true;
  try {
    const res = await api.getAnalytics(days, ctrl.signal);
    if (seq !== analyticsSeq) return;
    analytics.value = res;
  } catch (err) {
    if (seq !== analyticsSeq || isAbortError(err) || isUnauthorizedError(err)) return;
    toast.error(t('errLoadFailed', { msg: err instanceof Error ? err.message : t('errNetwork') }));
  } finally {
    if (seq === analyticsSeq) {
      analyticsLoading.value = false;
    }
  }
}

async function quickDownloadBackup() {
  if (downloadingBackup.value) return;
  downloadingBackup.value = true;
  try {
    const { blob, filename } = await api.downloadBackup();
    const url = URL.createObjectURL(blob);
    const link = document.createElement('a');
    link.href = url;
    link.download = filename;
    document.body.appendChild(link);
    link.click();
    document.body.removeChild(link);
    URL.revokeObjectURL(url);
    toast.success(t('backupDone'));
  } catch (err) {
    if (isUnauthorizedError(err)) return;
    toast.error(t('errActionFailed', { msg: err instanceof Error ? err.message : t('errNetwork') }));
  } finally {
    downloadingBackup.value = false;
  }
}

useKeyboardShortcuts({
  onRefresh: () => void load(),
});

onMounted(() => {
  void load();
});

onUnmounted(() => {
  fetchAbort?.abort();
  analyticsAbort?.abort();
});
</script>

<template>
  <div class="space-y-6">
    <!-- Error Banner -->
    <ErrorBanner
      v-if="errorMsg"
      :message="t('errLoadFailed', { msg: errorMsg })"
      :retrying="loading"
      @retry="load"
    />

    <!-- Top Status & Period Control Bar -->
    <div class="flex flex-wrap items-center justify-between gap-3">
      <div class="flex flex-wrap items-center gap-2 text-xs" style="color: var(--fr-muted)">
        <span
          v-if="data && isDevEnv"
          class="inline-flex items-center gap-1.5 rounded-full px-2.5 py-1 font-semibold"
          style="background: var(--fr-warning-soft); color: var(--fr-warning)"
        >
          <AlertTriangle class="h-3 w-3" />
          {{ data.runtime.env.toUpperCase() }} · v{{ data.runtime.version }}
        </span>
        <span
          v-else-if="data"
          class="inline-flex items-center gap-1.5 rounded-full px-2.5 py-1 font-semibold"
          style="background: var(--fr-success-soft); color: var(--fr-success)"
        >
          <span class="h-2 w-2 rounded-full" style="background: var(--fr-success-dot)" />
          v{{ data.runtime.version }}
        </span>
        <span v-if="data" class="tabular-nums inline-flex items-center gap-1">
          <Clock class="h-3.5 w-3.5" />
          {{ t('uptimeLabel') }} {{ formatUptime(data.runtime.uptime_sec, locale) }}
        </span>
        <span
          v-if="data"
          class="hidden rounded-full px-2 py-0.5 font-mono text-[11px] sm:inline-flex"
          style="background: var(--fr-surface); border: 1px solid var(--fr-line)"
        >
          {{ data.runtime.go_version }}
        </span>
      </div>

      <div class="flex flex-wrap items-center gap-2">
        <!-- Period Selector (7d / 14d / 30d) -->
        <div
          class="inline-flex rounded-xl p-0.5"
          style="background: var(--fr-surface); border: 1px solid var(--fr-line)"
          role="group"
          aria-label="Analytics time range"
        >
          <button
            v-for="p in periods"
            :key="p.days"
            type="button"
            class="h-8 rounded-lg px-2.5 text-xs font-medium transition-colors"
            :style="
              selectedDays === p.days
                ? 'background: var(--fr-brand-soft); color: var(--fr-brand-on-soft)'
                : 'color: var(--fr-muted)'
            "
            @click="selectPeriod(p.days)"
          >
            {{ t(p.labelKey) }}
          </button>
        </div>

        <button
          type="button"
          class="fr-btn-secondary inline-flex h-9 items-center gap-1.5 rounded-lg px-3 text-xs font-medium"
          :disabled="loading"
          :title="t('shortcutRefresh')"
          @click="load"
        >
          <RefreshCw class="h-3.5 w-3.5" :class="{ 'animate-spin': loading || analyticsLoading }" />
          <span>{{ t('refresh') }}</span>
          <kbd class="fr-kbd hidden sm:inline-flex">R</kbd>
        </button>
      </div>
    </div>

    <!-- 6 KPI Cards Grid -->
    <div v-if="loading && !data" class="grid grid-cols-1 gap-4 sm:grid-cols-2 xl:grid-cols-3">
      <div v-for="i in 6" :key="i" class="fr-card space-y-3 p-5">
        <SkeletonBlock height="0.85rem" />
        <SkeletonBlock height="1.75rem" />
        <SkeletonBlock height="0.75rem" />
      </div>
    </div>

    <div v-else class="grid grid-cols-1 gap-4 sm:grid-cols-2 xl:grid-cols-3">
      <!-- 1. Total Users & Active 7d/30d -->
      <div class="fr-card fr-card-hover p-5">
        <div class="flex items-center justify-between">
          <span class="text-xs font-medium" style="color: var(--fr-muted)">{{ t('kpiAccounts') }}</span>
          <span
            class="flex h-9 w-9 items-center justify-center rounded-xl"
            style="background: var(--fr-brand-soft); color: var(--fr-brand)"
          >
            <Users class="h-4 w-4" />
          </span>
        </div>
        <div class="mt-2.5 flex items-baseline gap-2">
          <span class="tabular-nums text-2xl font-semibold tracking-tight" style="color: var(--fr-ink)">
            {{ data ? formatCompact(data.stats.total_users) : '—' }}
          </span>
          <span
            v-if="suspendedCount > 0"
            class="rounded-full px-2 py-0.5 text-[11px] font-medium"
            style="background: var(--fr-danger-soft); color: var(--fr-danger)"
          >
            {{ t('kpiSuspendedSub', { n: suspendedCount }) }}
          </span>
        </div>
        <div class="tabular-nums mt-1.5 flex flex-wrap items-center justify-between gap-1 text-xs" style="color: var(--fr-muted)">
          <span>{{ t('kpiActive7d30d', { d7: activeUsers7d, d30: activeUsers30d }) }}</span>
          <span>{{ t('kpiVaultsSub', { n: data?.stats.initialized_vaults ?? 0 }) }}</span>
        </div>
        <div v-if="data && maxUsers > 0" class="mt-2.5">
          <div class="tabular-nums flex items-center justify-between text-[11px]" style="color: var(--fr-muted)">
            <span>{{ t('capacityUsers', { used: data.stats.total_users, max: maxUsers }) }}</span>
            <span>{{ usagePercent(data.stats.total_users, maxUsers) }}%</span>
          </div>
          <div class="mt-1 h-1.5 w-full overflow-hidden rounded-full" style="background: var(--fr-line)">
            <div
              class="h-full rounded-full transition-all duration-300"
              :style="{
                width: `${Math.max(data.stats.total_users > 0 ? 3 : 0, usagePercent(data.stats.total_users, maxUsers))}%`,
                background: barColor(usagePercent(data.stats.total_users, maxUsers)),
              }"
            />
          </div>
        </div>
      </div>

      <!-- 2. Encrypted Storage vs Cap -->
      <div class="fr-card fr-card-hover p-5">
        <div class="flex items-center justify-between">
          <span class="text-xs font-medium" style="color: var(--fr-muted)">{{ t('kpiStorage') }}</span>
          <span
            class="flex h-9 w-9 items-center justify-center rounded-xl"
            style="background: var(--fr-info-soft); color: var(--fr-info)"
          >
            <HardDrive class="h-4 w-4" />
          </span>
        </div>
        <div class="tabular-nums mt-2.5 text-2xl font-semibold tracking-tight" style="color: var(--fr-ink)">
          {{ data ? formatBytes(data.stats.total_storage_bytes) : '—' }}
        </div>
        <div class="tabular-nums mt-1.5 text-xs" style="color: var(--fr-muted)">
          {{ t('kpiDbSize', { size: data ? formatBytes(data.stats.db_file_bytes) : '—' }) }}
        </div>
        <div v-if="data && maxTotalStorage > 0" class="mt-2.5">
          <div class="tabular-nums flex items-center justify-between text-[11px]" style="color: var(--fr-muted)">
            <span>
              {{
                t('capacityStorage', {
                  used: formatBytes(data.stats.total_storage_bytes),
                  max: formatBytes(maxTotalStorage),
                })
              }}
            </span>
            <span>{{ usagePercent(data.stats.total_storage_bytes, maxTotalStorage) }}%</span>
          </div>
          <div class="mt-1 h-1.5 w-full overflow-hidden rounded-full" style="background: var(--fr-line)">
            <div
              class="h-full rounded-full transition-all duration-300"
              :style="{
                width: `${Math.max(
                  data.stats.total_storage_bytes > 0 ? 3 : 0,
                  usagePercent(data.stats.total_storage_bytes, maxTotalStorage),
                )}%`,
                background: barColor(usagePercent(data.stats.total_storage_bytes, maxTotalStorage)),
              }"
            />
          </div>
        </div>
      </div>

      <!-- 3. Archived Snapshots & Slots -->
      <div class="fr-card fr-card-hover p-5">
        <div class="flex items-center justify-between">
          <span class="text-xs font-medium" style="color: var(--fr-muted)">{{ t('kpiSnapshots') }}</span>
          <span
            class="flex h-9 w-9 items-center justify-center rounded-xl"
            style="background: var(--fr-purple-soft); color: var(--fr-purple)"
          >
            <Layers class="h-4 w-4" />
          </span>
        </div>
        <div class="tabular-nums mt-2.5 text-2xl font-semibold tracking-tight" style="color: var(--fr-ink)">
          {{ data ? formatCompact(data.stats.total_snapshots) : '—' }}
        </div>
        <div class="tabular-nums mt-1.5 flex items-center justify-between text-xs" style="color: var(--fr-muted)">
          <span>{{ t('kpiSlotsSub', { n: data?.stats.total_slots ?? 0 }) }}</span>
          <span>{{ data ? formatBytes(data.stats.total_snapshot_bytes) : '—' }}</span>
        </div>
      </div>

      <!-- 4. Active Sessions & 24h Syncs -->
      <div class="fr-card fr-card-hover p-5">
        <div class="flex items-center justify-between">
          <span class="text-xs font-medium" style="color: var(--fr-muted)">{{ t('kpiSessions') }}</span>
          <span
            class="flex h-9 w-9 items-center justify-center rounded-xl"
            style="background: var(--fr-success-soft); color: var(--fr-success)"
          >
            <Laptop class="h-4 w-4" />
          </span>
        </div>
        <div class="tabular-nums mt-2.5 text-2xl font-semibold tracking-tight" style="color: var(--fr-ink)">
          {{ data ? formatCompact(data.stats.active_sessions) : '—' }}
        </div>
        <div class="tabular-nums mt-1.5 text-xs" style="color: var(--fr-muted)">
          {{ t('kpiSyncs24h', { n: data?.stats.syncs_last_24h ?? 0 }) }}
        </div>
      </div>

      <!-- 5. 24h Audit Events & Error Rate -->
      <div class="fr-card fr-card-hover p-5">
        <div class="flex items-center justify-between">
          <span class="text-xs font-medium" style="color: var(--fr-muted)">{{ t('kpiAudit24h') }}</span>
          <span
            class="flex h-9 w-9 items-center justify-center rounded-xl"
            :style="
              auditErrors24h > 0
                ? 'background: var(--fr-warning-soft); color: var(--fr-warning)'
                : 'background: var(--fr-success-soft); color: var(--fr-success)'
            "
          >
            <ShieldAlert v-if="auditErrors24h > 0" class="h-4 w-4" />
            <Activity v-else class="h-4 w-4" />
          </span>
        </div>
        <div class="tabular-nums mt-2.5 text-2xl font-semibold tracking-tight" style="color: var(--fr-ink)">
          {{ formatCompact(auditEvents24h) }}
        </div>
        <div class="tabular-nums mt-1.5 text-xs" style="color: var(--fr-muted)">
          {{ t('kpiAuditErrRate', { errors: auditErrors24h, rate: auditWindowErrorRate }) }}
        </div>
      </div>

      <!-- 6. SQLite WAL & System Health -->
      <div class="fr-card fr-card-hover p-5">
        <div class="flex items-center justify-between">
          <span class="text-xs font-medium" style="color: var(--fr-muted)">{{ t('kpiHealthTitle') }}</span>
          <span
            class="flex h-9 w-9 items-center justify-center rounded-xl"
            :style="
              sqliteHealthy
                ? 'background: var(--fr-success-soft); color: var(--fr-success)'
                : 'background: var(--fr-warning-soft); color: var(--fr-warning)'
            "
          >
            <Database class="h-4 w-4" />
          </span>
        </div>
        <div class="mt-2.5 flex items-center gap-2">
          <span
            class="inline-flex items-center gap-1.5 text-lg font-semibold"
            :style="sqliteHealthy ? 'color: var(--fr-success)' : 'color: var(--fr-warning)'"
          >
            <CheckCircle2 v-if="sqliteHealthy" class="h-5 w-5" />
            <AlertTriangle v-else class="h-5 w-5" />
            {{ sqliteHealthy ? t('kpiHealthHealthy') : t('kpiHealthDegraded') }}
          </span>
        </div>
        <div class="tabular-nums mt-1.5 text-xs" style="color: var(--fr-muted)">
          {{
            t('kpiHealthWal', {
              wal: formatBytes(data?.stats.db_wal_bytes ?? 0),
              main: formatBytes(data?.stats.db_main_bytes ?? data?.stats.db_file_bytes ?? 0),
            })
          }}
        </div>
      </div>
    </div>

    <!-- Interactive Charts Row 1: Activity Trends + Audit Health -->
    <div class="grid grid-cols-1 gap-5 lg:grid-cols-12">
      <!-- Activity Trend Line/Area Chart -->
      <section class="fr-card p-5 lg:col-span-7">
        <div class="flex flex-wrap items-start justify-between gap-2">
          <div>
            <h2 class="text-sm font-semibold" style="color: var(--fr-ink)">
              {{ t('chartActivityTitle') }}
            </h2>
            <p class="mt-0.5 text-xs" style="color: var(--fr-muted)">
              {{ t('chartActivitySub') }}
            </p>
          </div>
          <span
            class="tabular-nums rounded-full px-2.5 py-0.5 text-[11px] font-medium"
            style="background: var(--fr-surface-soft); color: var(--fr-muted); border: 1px solid var(--fr-line)"
          >
            {{ t('overviewLastUpdated', { days: selectedDays }) }}
          </span>
        </div>

        <div v-if="(loading || analyticsLoading) && !analytics" class="mt-4">
          <SkeletonBlock height="13rem" />
        </div>
        <div v-else class="mt-4">
          <ActivityTrendChart
            :dates="trendDates"
            :series="activitySeries"
            mode="line"
            :height="220"
            :empty-text="t('chartAuditEmpty')"
          />
        </div>
      </section>

      <!-- Audit Health Stacked Bar + Top Actions -->
      <section class="fr-card flex flex-col justify-between p-5 lg:col-span-5">
        <div>
          <div class="flex items-start justify-between gap-2">
            <div>
              <h2 class="text-sm font-semibold" style="color: var(--fr-ink)">
                {{ t('chartAuditTitle') }}
              </h2>
              <p class="mt-0.5 text-xs" style="color: var(--fr-muted)">
                {{ t('chartAuditSub') }}
              </p>
            </div>
            <router-link
              to="/admin/security"
              class="inline-flex items-center gap-0.5 text-xs font-medium no-underline"
              style="color: var(--fr-brand-strong)"
            >
              <span>{{ t('tabAudit') }}</span>
              <ArrowUpRight class="h-3.5 w-3.5" />
            </router-link>
          </div>

          <div v-if="(loading || analyticsLoading) && !analytics" class="mt-4">
            <SkeletonBlock height="12rem" />
          </div>
          <div v-else class="mt-4">
            <ActivityTrendChart
              :dates="trendDates"
              :series="auditSeries"
              mode="stacked-bar"
              :height="190"
              :empty-text="t('chartAuditEmpty')"
            />
          </div>
        </div>

        <!-- Top Actions Strip -->
        <div
          v-if="analytics && analytics.audit_summary_window.top_actions.length > 0"
          class="mt-4 border-t pt-3"
          style="border-color: var(--fr-line)"
        >
          <div class="text-[11px] font-semibold uppercase tracking-wide" style="color: var(--fr-muted)">
            {{ t('topActionsLabel') }}
          </div>
          <div class="mt-2 flex flex-wrap gap-1.5">
            <router-link
              v-for="item in analytics.audit_summary_window.top_actions.slice(0, 5)"
              :key="item.action"
              :to="{ name: 'admin-security', query: { tab: 'audit', action: item.action } }"
              class="inline-flex items-center gap-1.5 rounded-lg px-2 py-1 text-[11px] font-medium no-underline transition-colors"
              style="background: var(--fr-surface-soft); border: 1px solid var(--fr-line); color: var(--fr-ink)"
            >
              <span>{{ formatAuditAction(item.action) }}</span>
              <span class="tabular-nums font-mono" style="color: var(--fr-brand-on-soft)">{{ item.count }}</span>
            </router-link>
          </div>
        </div>
      </section>
    </div>

    <!-- Interactive Charts Row 2: Quota Distribution + Top Storage Users -->
    <div class="grid grid-cols-1 gap-5 lg:grid-cols-12">
      <!-- Quota Distribution Buckets -->
      <section class="fr-card p-5 lg:col-span-5">
        <div>
          <h2 class="text-sm font-semibold" style="color: var(--fr-ink)">
            {{ t('chartQuotaDistTitle') }}
          </h2>
          <p class="mt-0.5 text-xs" style="color: var(--fr-muted)">
            {{ t('chartQuotaDistSub') }}
          </p>
        </div>

        <div v-if="loading && !analytics" class="mt-4 space-y-3">
          <SkeletonBlock :lines="4" height="1.5rem" />
        </div>
        <div v-else class="mt-4">
          <HorizontalBarChart :items="quotaBucketItems" :empty-text="t('noData')" />
        </div>
      </section>

      <!-- Top Storage Users -->
      <section class="fr-card p-5 lg:col-span-7">
        <div class="flex items-start justify-between gap-2">
          <div>
            <h2 class="text-sm font-semibold" style="color: var(--fr-ink)">
              {{ t('topConsumersTitle') }}
            </h2>
            <p class="mt-0.5 text-xs" style="color: var(--fr-muted)">
              {{ t('topConsumersSub') }}
            </p>
          </div>
          <router-link
            to="/admin/users"
            class="inline-flex items-center gap-0.5 text-xs font-medium no-underline"
            style="color: var(--fr-brand-strong)"
          >
            <span>{{ t('navUsers') }}</span>
            <ArrowUpRight class="h-3.5 w-3.5" />
          </router-link>
        </div>

        <div v-if="loading && !data" class="mt-4 space-y-3">
          <SkeletonBlock :lines="4" height="2.75rem" />
        </div>
        <div
          v-else-if="!data || data.stats.top_consumers.length === 0"
          class="mt-5 rounded-xl py-10 text-center text-xs"
          style="background: var(--fr-surface-soft); color: var(--fr-muted)"
        >
          {{ t('topConsumersEmpty') }}
        </div>
        <div v-else class="mt-4 space-y-2.5">
          <button
            v-for="item in data.stats.top_consumers"
            :key="item.user_id"
            type="button"
            class="fr-row-hover block w-full rounded-xl p-3 text-left"
            style="background: var(--fr-surface-soft); border: 1px solid var(--fr-line)"
            @click="router.push({ name: 'admin-users', query: { inspect: item.user_id } })"
          >
            <div class="flex items-center justify-between gap-2 text-xs">
              <div class="flex min-w-0 items-center gap-2">
                <span class="truncate font-semibold" style="color: var(--fr-ink)">{{ item.email }}</span>
                <span
                  v-if="item.status === 'suspended'"
                  class="inline-flex shrink-0 items-center gap-0.5 rounded-full px-1.5 py-0.5 text-[10px] font-semibold"
                  style="background: var(--fr-danger-soft); color: var(--fr-danger)"
                >
                  <Ban class="h-2.5 w-2.5" />
                  {{ t('statusSuspended') }}
                </span>
              </div>
              <span class="tabular-nums shrink-0 font-mono text-[11px]" style="color: var(--fr-muted)">
                {{ formatBytes(item.total_bytes) }} / {{ formatBytes(item.quota_bytes) }}
                <span class="ml-1 font-semibold" style="color: var(--fr-ink)">
                  ({{ Math.round(item.utilization_pct ?? usagePercent(item.total_bytes, item.quota_bytes)) }}%)
                </span>
              </span>
            </div>
            <div class="mt-2 h-1.5 w-full overflow-hidden rounded-full" style="background: var(--fr-line)">
              <div
                class="h-full rounded-full transition-all duration-300"
                :style="{
                  width: `${Math.max(
                    item.total_bytes > 0 ? 3 : 0,
                    Math.min(100, Math.round(item.utilization_pct ?? usagePercent(item.total_bytes, item.quota_bytes))),
                  )}%`,
                  background: barColor(item.utilization_pct ?? usagePercent(item.total_bytes, item.quota_bytes)),
                }"
              />
            </div>
          </button>
        </div>
      </section>
    </div>

    <!-- Live System Health & Quick Actions Strip -->
    <section class="fr-card p-5">
      <div class="flex flex-wrap items-center justify-between gap-3">
        <div class="flex items-center gap-2">
          <ShieldCheck class="h-4 w-4" style="color: var(--fr-brand)" />
          <h2 class="text-sm font-semibold" style="color: var(--fr-ink)">
            {{ t('quickActionsTitle') }}
          </h2>
        </div>

        <div class="flex flex-wrap items-center gap-2">
          <router-link
            to="/admin/storage"
            class="fr-btn-secondary inline-flex h-8 items-center gap-1.5 rounded-lg px-3 text-xs font-medium no-underline"
          >
            <Sparkles class="h-3.5 w-3.5" style="color: var(--fr-brand)" />
            <span>{{ t('quickActionGc') }}</span>
          </router-link>
          <button
            type="button"
            class="fr-btn-secondary inline-flex h-8 items-center gap-1.5 rounded-lg px-3 text-xs font-medium"
            :disabled="downloadingBackup"
            @click="quickDownloadBackup"
          >
            <Download class="h-3.5 w-3.5" style="color: var(--fr-info)" />
            <span>{{ downloadingBackup ? t('backingUp') : t('quickActionBackup') }}</span>
          </button>
          <router-link
            :to="{ name: 'admin-security', query: { tab: 'audit' } }"
            class="fr-btn-secondary inline-flex h-8 items-center gap-1.5 rounded-lg px-3 text-xs font-medium no-underline"
          >
            <Activity class="h-3.5 w-3.5" style="color: var(--fr-success)" />
            <span>{{ t('quickActionAudit') }}</span>
          </router-link>
          <router-link
            :to="{ name: 'admin-security', query: { tab: 'config' } }"
            class="fr-btn-secondary inline-flex h-8 items-center gap-1.5 rounded-lg px-3 text-xs font-medium no-underline"
          >
            <Settings class="h-3.5 w-3.5" style="color: var(--fr-muted)" />
            <span>{{ t('quickActionConfig') }}</span>
          </router-link>
        </div>
      </div>

      <div v-if="data" class="mt-4 grid grid-cols-2 gap-3 sm:grid-cols-3 lg:grid-cols-6">
        <div class="fr-card-soft px-3 py-2.5">
          <div class="text-[11px]" style="color: var(--fr-muted)">{{ t('postureZk') }}</div>
          <div class="mt-1 inline-flex items-center gap-1 text-xs font-semibold" style="color: var(--fr-success)">
            <CheckCircle2 class="h-3.5 w-3.5" /> {{ t('postureEnabled') }}
          </div>
        </div>
        <div class="fr-card-soft px-3 py-2.5">
          <div class="text-[11px]" style="color: var(--fr-muted)">{{ t('postureSecureDelete') }}</div>
          <div class="mt-1 inline-flex items-center gap-1 text-xs font-semibold" style="color: var(--fr-success)">
            <CheckCircle2 class="h-3.5 w-3.5" /> {{ t('postureEnabled') }}
          </div>
        </div>
        <div class="fr-card-soft px-3 py-2.5">
          <div class="text-[11px]" style="color: var(--fr-muted)">{{ t('postureHsts') }}</div>
          <div
            class="mt-1 inline-flex items-center gap-1 text-xs font-semibold"
            :style="httpsStatus.ok ? 'color: var(--fr-success)' : 'color: var(--fr-warning)'"
          >
            <CheckCircle2 v-if="httpsStatus.ok" class="h-3.5 w-3.5" />
            <AlertTriangle v-else class="h-3.5 w-3.5" />
            {{ httpsStatus.label }}
          </div>
        </div>
        <div class="fr-card-soft px-3 py-2.5">
          <div class="text-[11px]" style="color: var(--fr-muted)">{{ t('postureMailer') }}</div>
          <div
            class="mt-1 inline-flex items-center gap-1 font-mono text-xs font-semibold uppercase"
            :style="data.security.mailer_production ? 'color: var(--fr-success)' : 'color: var(--fr-warning)'"
          >
            <CheckCircle2 v-if="data.security.mailer_production" class="h-3.5 w-3.5" />
            <AlertTriangle v-else class="h-3.5 w-3.5" />
            {{ data.runtime.mailer_mode }}
          </div>
        </div>
        <div class="fr-card-soft px-3 py-2.5">
          <div class="text-[11px]" style="color: var(--fr-muted)">{{ t('postureRegistration') }}</div>
          <div class="mt-1 truncate text-xs font-semibold" style="color: var(--fr-ink)">
            {{ registrationLabel }}
          </div>
        </div>
        <div class="fr-card-soft px-3 py-2.5">
          <div class="text-[11px]" style="color: var(--fr-muted)">{{ t('postureJanitor') }}</div>
          <div class="tabular-nums mt-1 text-xs font-semibold" style="color: var(--fr-ink)">
            {{ data.security.janitor_enabled ? `${data.security.janitor_interval_m}m` : t('postureDevMode') }}
          </div>
        </div>
      </div>
    </section>
  </div>
</template>
