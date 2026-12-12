<script setup lang="ts">
import { onMounted, ref } from 'vue';
import { useRouter } from 'vue-router';
import {
  CheckCircle2,
  Clock,
  HardDrive,
  Laptop,
  Layers,
  RefreshCw,
  ShieldCheck,
  Users,
  AlertTriangle,
} from 'lucide-vue-next';
import { ApiError, api, type AdminOverview } from '@/lib/api';
import { formatBytes, formatUptime, usagePercent } from '@/lib/format';
import { useI18n } from '@/lib/i18n';

const { t, locale } = useI18n();
const router = useRouter();

const data = ref<AdminOverview | null>(null);
const loading = ref(true);

async function load() {
  loading.value = true;
  try {
    data.value = await api.getOverview();
  } catch (err) {
    if (err instanceof ApiError && err.status === 401) {
      await router.replace('/admin/login');
    }
  } finally {
    loading.value = false;
  }
}

onMounted(load);

function barColor(pct: number): string {
  if (pct >= 90) return 'var(--fr-danger)';
  if (pct >= 75) return 'var(--fr-warning)';
  return 'var(--fr-brand)';
}
</script>

<template>
  <div class="space-y-6">
    <!-- Quick Refresh Bar -->
    <div class="flex flex-wrap items-center justify-between gap-3">
      <div class="flex flex-wrap items-center gap-2 text-xs" style="color: var(--fr-muted)">
        <span
          v-if="data"
          class="inline-flex items-center gap-1.5 rounded-full px-2.5 py-1 font-medium"
          style="background: var(--fr-success-soft); color: var(--fr-success)"
        >
          <span class="h-1.5 w-1.5 rounded-full" style="background: var(--fr-success-dot)" />
          {{ data.runtime.env.toUpperCase() }} · v{{ data.runtime.version }}
        </span>
        <span v-if="data" class="tabular-nums inline-flex items-center gap-1">
          <Clock class="h-3.5 w-3.5" />
          {{ t('uptimeLabel') }} {{ formatUptime(data.runtime.uptime_sec, locale) }}
        </span>
      </div>

      <button
        type="button"
        class="fr-btn-secondary inline-flex h-9 items-center gap-1.5 rounded-lg px-3 text-xs font-medium"
        :disabled="loading"
        @click="load"
      >
        <RefreshCw class="h-3.5 w-3.5" :class="{ 'animate-spin': loading }" />
        <span>{{ t('refresh') }}</span>
      </button>
    </div>

    <!-- 4 KPI Squircle Cards -->
    <div class="grid grid-cols-1 gap-4 sm:grid-cols-2 xl:grid-cols-4">
      <div class="fr-card p-5">
        <div class="flex items-center justify-between">
          <span class="text-xs font-medium" style="color: var(--fr-muted)">{{ t('kpiAccounts') }}</span>
          <span
            class="flex h-9 w-9 items-center justify-center rounded-xl"
            style="background: var(--fr-brand-soft); color: var(--fr-brand)"
          >
            <Users class="h-4 w-4" />
          </span>
        </div>
        <div class="tabular-nums mt-3 text-2xl font-semibold" style="color: var(--fr-ink)">
          {{ data?.stats.total_users ?? '—' }}
        </div>
        <div class="tabular-nums mt-1 text-xs" style="color: var(--fr-muted)">
          {{ t('kpiVaultsSub', { n: data?.stats.initialized_vaults ?? 0 }) }}
        </div>
      </div>

      <div class="fr-card p-5">
        <div class="flex items-center justify-between">
          <span class="text-xs font-medium" style="color: var(--fr-muted)">{{ t('kpiStorage') }}</span>
          <span
            class="flex h-9 w-9 items-center justify-center rounded-xl"
            style="background: var(--fr-info-soft); color: var(--fr-info)"
          >
            <HardDrive class="h-4 w-4" />
          </span>
        </div>
        <div class="tabular-nums mt-3 text-2xl font-semibold" style="color: var(--fr-ink)">
          {{ data ? formatBytes(data.stats.total_storage_bytes) : '—' }}
        </div>
        <div class="tabular-nums mt-1 text-xs" style="color: var(--fr-muted)">
          {{ t('kpiDbSize') }}: {{ data ? formatBytes(data.stats.db_file_bytes) : '—' }}
        </div>
      </div>

      <div class="fr-card p-5">
        <div class="flex items-center justify-between">
          <span class="text-xs font-medium" style="color: var(--fr-muted)">{{ t('kpiSessions') }}</span>
          <span
            class="flex h-9 w-9 items-center justify-center rounded-xl"
            style="background: var(--fr-success-soft); color: var(--fr-success)"
          >
            <Laptop class="h-4 w-4" />
          </span>
        </div>
        <div class="tabular-nums mt-3 text-2xl font-semibold" style="color: var(--fr-ink)">
          {{ data?.stats.active_sessions ?? '—' }}
        </div>
        <div class="tabular-nums mt-1 text-xs" style="color: var(--fr-muted)">
          {{ t('kpiSyncs24h', { n: data?.stats.syncs_last_24h ?? 0 }) }}
        </div>
      </div>

      <div class="fr-card p-5">
        <div class="flex items-center justify-between">
          <span class="text-xs font-medium" style="color: var(--fr-muted)">{{ t('kpiSnapshots') }}</span>
          <span
            class="flex h-9 w-9 items-center justify-center rounded-xl"
            style="background: var(--fr-warning-soft); color: var(--fr-warning)"
          >
            <Layers class="h-4 w-4" />
          </span>
        </div>
        <div class="tabular-nums mt-3 text-2xl font-semibold" style="color: var(--fr-ink)">
          {{ data?.stats.total_snapshots ?? '—' }}
        </div>
        <div class="tabular-nums mt-1 text-xs" style="color: var(--fr-muted)">
          {{ t('kpiSlotsSub', { n: data?.stats.total_slots ?? 0 }) }}
        </div>
      </div>
    </div>

    <!-- Two-Column Detail Grid -->
    <div class="grid grid-cols-1 gap-5 lg:grid-cols-12">
      <!-- Top Storage Consumers -->
      <section class="fr-card p-5 lg:col-span-7">
        <div class="flex items-center justify-between">
          <h2 class="text-sm font-semibold" style="color: var(--fr-ink)">{{ t('topConsumersTitle') }}</h2>
          <router-link
            to="/admin/users"
            class="text-xs font-medium no-underline"
            style="color: var(--fr-brand-strong)"
          >
            {{ t('navUsers') }} →
          </router-link>
        </div>

        <div
          v-if="!data || data.stats.top_consumers.length === 0"
          class="mt-6 rounded-xl py-10 text-center text-xs"
          style="background: var(--fr-surface-soft); color: var(--fr-muted)"
        >
          {{ t('topConsumersEmpty') }}
        </div>

        <div v-else class="mt-4 space-y-3.5">
          <button
            v-for="item in data.stats.top_consumers"
            :key="item.user_id"
            type="button"
            class="block w-full rounded-xl p-2.5 text-left transition-colors hover:opacity-95"
            style="background: var(--fr-surface-soft); border: 1px solid var(--fr-line)"
            @click="router.push({ name: 'admin-users', query: { inspect: item.user_id } })"
          >
            <div class="flex items-center justify-between gap-2 text-xs">
              <span class="truncate font-medium" style="color: var(--fr-ink)">{{ item.email }}</span>
              <span class="tabular-nums shrink-0" style="color: var(--fr-muted)">
                {{ formatBytes(item.total_bytes) }} / {{ formatBytes(item.quota_bytes) }}
              </span>
            </div>
            <div class="mt-2 h-1.5 w-full overflow-hidden rounded-full" style="background: var(--fr-line)">
              <div
                class="h-full rounded-full transition-all duration-200"
                :style="{
                  width: `${Math.max(item.total_bytes > 0 ? 3 : 0, usagePercent(item.total_bytes, item.quota_bytes))}%`,
                  background: barColor(usagePercent(item.total_bytes, item.quota_bytes)),
                }"
              />
            </div>
          </button>
        </div>
      </section>

      <!-- Runtime & Security Posture -->
      <section class="fr-card p-5 lg:col-span-5">
        <div class="flex items-center gap-2">
          <ShieldCheck class="h-4 w-4" style="color: var(--fr-brand)" />
          <h2 class="text-sm font-semibold" style="color: var(--fr-ink)">{{ t('postureTitle') }}</h2>
        </div>

        <ul v-if="data" class="fr-divide mt-4 text-xs">
          <li class="flex items-center justify-between py-2.5">
            <span style="color: var(--fr-muted)">{{ t('postureZk') }}</span>
            <span class="inline-flex items-center gap-1 font-medium" style="color: var(--fr-success)">
              <CheckCircle2 class="h-3.5 w-3.5" /> {{ t('postureEnabled') }}
            </span>
          </li>
          <li class="flex items-center justify-between py-2.5">
            <span style="color: var(--fr-muted)">{{ t('postureSecureDelete') }}</span>
            <span class="inline-flex items-center gap-1 font-medium" style="color: var(--fr-success)">
              <CheckCircle2 class="h-3.5 w-3.5" /> {{ t('postureEnabled') }}
            </span>
          </li>
          <li class="flex items-center justify-between py-2.5">
            <span style="color: var(--fr-muted)">{{ t('postureHsts') }}</span>
            <span
              class="inline-flex items-center gap-1 font-medium"
              :style="data.security.hsts_enabled ? 'color: var(--fr-success)' : 'color: var(--fr-warning)'"
            >
              <CheckCircle2 v-if="data.security.hsts_enabled" class="h-3.5 w-3.5" />
              <AlertTriangle v-else class="h-3.5 w-3.5" />
              {{ data.security.hsts_enabled ? t('postureEnabled') : t('postureDevMode') }}
            </span>
          </li>
          <li class="flex items-center justify-between py-2.5">
            <span style="color: var(--fr-muted)">{{ t('postureMailer') }}</span>
            <span class="font-mono font-medium uppercase" style="color: var(--fr-ink)">
              {{ data.runtime.mailer_mode }}
            </span>
          </li>
          <li class="flex items-center justify-between py-2.5">
            <span style="color: var(--fr-muted)">{{ t('postureJanitor') }}</span>
            <span class="tabular-nums font-medium" style="color: var(--fr-ink)">
              {{ data.security.janitor_enabled ? `${data.security.janitor_interval_m}m` : t('postureDevMode') }}
            </span>
          </li>
          <li class="flex items-center justify-between py-2.5">
            <span style="color: var(--fr-muted)">{{ t('postureProxies') }}</span>
            <span class="tabular-nums font-medium" style="color: var(--fr-ink)">
              {{ data.security.trusted_proxies > 0 ? `${data.security.trusted_proxies} CIDR` : t('postureDirect') }}
            </span>
          </li>
        </ul>

        <div
          v-if="data"
          class="mt-4 flex items-center justify-between rounded-xl px-3 py-2 text-[11px] font-mono"
          style="background: var(--fr-surface-soft); color: var(--fr-muted)"
        >
          <span>{{ data.runtime.go_version }}</span>
          <span>Default {{ formatBytes(data.runtime.default_quota) }}/user</span>
        </div>
      </section>
    </div>
  </div>
</template>
