<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue';
import { useRouter } from 'vue-router';
import ErrorBanner from '@/components/ErrorBanner.vue';
import FrIcon from '@/components/FrIcon.vue';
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
import { formatBytes, formatCompact, usagePercent } from '@/lib/format';
import { useI18n } from '@/lib/i18n';
import { usePrivacyMask } from '@/lib/privacy';
import { useKeyboardShortcuts } from '@/lib/shortcuts';
import { useToast } from '@/lib/toast';

const { t } = useI18n();
const { maskEmail } = usePrivacyMask();
const router = useRouter();
const toast = useToast();

const data = ref<AdminOverview | null>(null);
const analytics = ref<AdminAnalytics | null>(null);
const selectedDays = ref<AnalyticsWindowDays>(14);
const loading = ref(true);
const analyticsLoading = ref(false);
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

const suspendedCount = computed(() => data.value?.stats.suspended_users ?? 0);
const maxTotalStorage = computed(() => data.value?.stats.max_total_storage_bytes ?? 0);
const activeUsers7d = computed(
  () => data.value?.stats.active_users_7d ?? analytics.value?.active_users.d7 ?? 0,
);
const auditErrors24h = computed(() => data.value?.stats.audit_errors_24h ?? 0);
const auditWindowErrorRate = computed(() => {
  const rate = analytics.value?.audit_summary_window.error_rate_pct;
  return typeof rate === 'number' && Number.isFinite(rate) ? Number(rate.toFixed(1)) : 0;
});

const systemHealthy = computed(() => {
  if (!data.value) return true;
  const walBytes = data.value.stats.db_wal_bytes ?? 0;
  return auditErrors24h.value === 0 && walBytes < 64 * 1024 * 1024;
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

const quotaBucketItems = computed<HorizontalBarItem[]>(() => {
  const buckets = analytics.value?.quota_buckets ?? [];
  const totalUsers = Math.max(1, buckets.reduce((acc, b) => acc + b.user_count, 0));
  return buckets.map((b) => {
    let color = 'var(--fr-muted)';
    if (b.min_pct >= 100) color = 'var(--fr-danger)';
    else if (b.min_pct >= 80) color = 'var(--fr-warning)';
    else if (b.min_pct >= 50) color = 'var(--fr-brand)';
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
  <div class="space-y-5">
    <ErrorBanner
      v-if="errorMsg"
      :message="t('errLoadFailed', { msg: errorMsg })"
      :retrying="loading"
      @retry="load"
    />

    <!-- Minimal Control Strip (Period Selector + Refresh) -->
    <div class="flex items-center justify-end gap-2">
      <div
        class="inline-flex rounded-lg p-0.5"
        style="background: var(--fr-surface); border: 1px solid var(--fr-line)"
        role="group"
        aria-label="Analytics time range"
      >
        <button
          v-for="p in periods"
          :key="p.days"
          type="button"
          class="h-7 rounded-[6px] px-2.5 text-xs font-medium"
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
        class="fr-btn-secondary inline-flex h-8 items-center gap-1.5 px-3 text-xs font-medium"
        :disabled="loading"
        @click="load"
      >
        <FrIcon name="refresh" :size="13" :class="{ 'fr-spin': loading || analyticsLoading }" />
        <span>{{ t('refresh') }}</span>
      </button>
    </div>

    <!-- 4 Crisp, High-Signal KPI Cards (Neutral Surfaces, Monochrome FrIcon) -->
    <div v-if="loading && !data" class="grid grid-cols-1 gap-4 sm:grid-cols-2 xl:grid-cols-4">
      <div v-for="i in 4" :key="i" class="fr-card space-y-2.5 p-5">
        <SkeletonBlock height="0.8rem" />
        <SkeletonBlock height="1.6rem" />
        <SkeletonBlock height="0.7rem" />
      </div>
    </div>

    <div v-else class="grid grid-cols-1 gap-4 sm:grid-cols-2 xl:grid-cols-4">
      <!-- 1. Registered Accounts -->
      <div class="fr-card p-5">
        <div class="flex items-center justify-between">
          <span class="text-xs font-medium" style="color: var(--fr-muted)">{{ t('kpiAccounts') }}</span>
          <FrIcon name="users" :size="16" style="color: var(--fr-muted)" />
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
        <div class="tabular-nums mt-1.5 text-xs" style="color: var(--fr-muted)">
          {{ t('kpiActive7d', { d7: activeUsers7d }) }}
        </div>
      </div>

      <!-- 2. Encrypted Storage -->
      <div class="fr-card p-5">
        <div class="flex items-center justify-between">
          <span class="text-xs font-medium" style="color: var(--fr-muted)">{{ t('kpiStorage') }}</span>
          <FrIcon name="hard-drive" :size="16" style="color: var(--fr-muted)" />
        </div>
        <div class="tabular-nums mt-2.5 text-2xl font-semibold tracking-tight" style="color: var(--fr-ink)">
          {{ data ? formatBytes(data.stats.total_storage_bytes) : '—' }}
        </div>
        <div v-if="data && maxTotalStorage > 0" class="mt-2">
          <div class="tabular-nums flex items-center justify-between text-[11px]" style="color: var(--fr-muted)">
            <span>{{ formatBytes(maxTotalStorage) }}</span>
            <span>{{ usagePercent(data.stats.total_storage_bytes, maxTotalStorage) }}%</span>
          </div>
          <div class="mt-1 h-1.5 w-full overflow-hidden rounded-full" style="background: var(--fr-line)">
            <div
              class="h-full rounded-full"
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
        <div v-else class="tabular-nums mt-1.5 text-xs" style="color: var(--fr-muted)">
          {{ t('kpiDbSize', { size: data ? formatBytes(data.stats.db_file_bytes) : '—' }) }}
        </div>
      </div>

      <!-- 3. 24h Sync Uploads & Active Sessions -->
      <div class="fr-card p-5">
        <div class="flex items-center justify-between">
          <span class="text-xs font-medium" style="color: var(--fr-muted)">{{ t('kpiSyncs24hTitle') }}</span>
          <FrIcon name="cloud-upload" :size="16" style="color: var(--fr-muted)" />
        </div>
        <div class="tabular-nums mt-2.5 text-2xl font-semibold tracking-tight" style="color: var(--fr-ink)">
          {{ data ? formatCompact(data.stats.syncs_last_24h) : '—' }}
        </div>
        <div class="tabular-nums mt-1.5 text-xs" style="color: var(--fr-muted)">
          {{ t('kpiSessionsSub', { n: data?.stats.active_sessions ?? 0 }) }}
        </div>
      </div>

      <!-- 4. Service & Audit Health -->
      <div class="fr-card p-5">
        <div class="flex items-center justify-between">
          <span class="text-xs font-medium" style="color: var(--fr-muted)">{{ t('kpiHealthTitle') }}</span>
          <FrIcon name="shield" :size="16" style="color: var(--fr-muted)" />
        </div>
        <div class="mt-2.5 flex items-center gap-2">
          <span
            class="h-2.5 w-2.5 shrink-0 rounded-full"
            :style="
              systemHealthy
                ? 'background: var(--fr-success-dot); box-shadow: var(--fr-success-ring)'
                : 'background: var(--fr-warning)'
            "
          />
          <span
            class="text-xl font-semibold tracking-tight"
            :style="{ color: systemHealthy ? 'var(--fr-ink)' : 'var(--fr-warning)' }"
          >
            {{ systemHealthy ? t('kpiHealthHealthy') : t('kpiHealthWarn') }}
          </span>
        </div>
        <div class="tabular-nums mt-1.5 text-xs" style="color: var(--fr-muted)">
          {{ t('kpiAuditErrSub', { errors: auditErrors24h, rate: auditWindowErrorRate }) }}
        </div>
      </div>
    </div>

    <!-- 2 Clean Analytical Cards: Activity Trends + Quota Distribution & Top Users -->
    <div class="grid grid-cols-1 gap-5 lg:grid-cols-12">
      <!-- Chart 1: Activity Trends -->
      <section class="fr-card p-5 lg:col-span-7">
        <div>
          <h2 class="text-sm font-semibold" style="color: var(--fr-ink)">
            {{ t('chartActivityTitle') }}
          </h2>
          <p class="mt-0.5 text-xs" style="color: var(--fr-muted)">
            {{ t('chartActivitySub') }}
          </p>
        </div>

        <div v-if="(loading || analyticsLoading) && !analytics" class="mt-4">
          <SkeletonBlock height="14rem" />
        </div>
        <div v-else class="mt-4">
          <ActivityTrendChart
            :dates="trendDates"
            :series="activitySeries"
            mode="line"
            :height="240"
            :empty-text="t('chartAuditEmpty')"
          />
        </div>
      </section>

      <!-- Chart 2: Quota Distribution & Top Storage Users -->
      <section class="fr-card flex flex-col gap-5 p-5 lg:col-span-5">
        <div class="flex items-start justify-between gap-2">
          <div>
            <h2 class="text-sm font-semibold" style="color: var(--fr-ink)">
              {{ t('chartQuotaAndTopTitle') }}
            </h2>
            <p class="mt-0.5 text-xs" style="color: var(--fr-muted)">
              {{ t('chartQuotaAndTopSub') }}
            </p>
          </div>
          <router-link
            to="/admin/users"
            class="inline-flex shrink-0 items-center gap-1 text-xs font-medium no-underline"
            style="color: var(--fr-brand-strong)"
          >
            <span>{{ t('navUsers') }}</span>
            <FrIcon name="chevron-right" :size="13" />
          </router-link>
        </div>

        <div v-if="loading && !analytics">
          <SkeletonBlock :lines="4" height="1.5rem" />
        </div>
        <HorizontalBarChart v-else :items="quotaBucketItems" :empty-text="t('noData')" />

        <!-- Top Consumers List (Respects Privacy Mask) -->
        <div class="border-t pt-4" style="border-color: var(--fr-line)">
          <div
            v-if="!data || data.stats.top_consumers.length === 0"
            class="rounded-lg py-6 text-center text-xs"
            style="background: var(--fr-surface-soft); color: var(--fr-muted)"
          >
            {{ t('topConsumersEmpty') }}
          </div>
          <div v-else class="space-y-2">
            <button
              v-for="item in data.stats.top_consumers.slice(0, 5)"
              :key="item.user_id"
              type="button"
              class="fr-row-hover block w-full rounded-lg p-2.5 text-left"
              style="background: var(--fr-surface-soft); border: 1px solid var(--fr-line)"
              @click="router.push({ name: 'admin-users', query: { inspect: item.user_id } })"
            >
              <div class="flex items-center justify-between gap-2 text-xs">
                <div class="flex min-w-0 items-center gap-1.5">
                  <span class="truncate font-medium" style="color: var(--fr-ink)">
                    {{ maskEmail(item.email) }}
                  </span>
                  <span
                    v-if="item.status === 'suspended'"
                    class="shrink-0 rounded px-1.5 py-0.5 text-[11px] font-medium"
                    style="background: var(--fr-danger-soft); color: var(--fr-danger)"
                  >
                    {{ t('statusSuspended') }}
                  </span>
                </div>
                <span class="tabular-nums shrink-0 font-mono text-[11px]" style="color: var(--fr-muted)">
                  {{ formatBytes(item.total_bytes) }} / {{ formatBytes(item.quota_bytes) }}
                </span>
              </div>
              <div class="mt-1.5 h-1.5 w-full overflow-hidden rounded-full" style="background: var(--fr-line)">
                <div
                  class="h-full rounded-full"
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
        </div>
      </section>
    </div>
  </div>
</template>
