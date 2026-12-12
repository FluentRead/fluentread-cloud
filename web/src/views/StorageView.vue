<script setup lang="ts">
import { computed, onMounted, ref } from 'vue';
import { useRouter } from 'vue-router';
import {
  CheckCircle2,
  Database,
  HardDrive,
  RefreshCw,
  Sparkles,
  Trash2,
} from 'lucide-vue-next';
import { ApiError, api, type AdminStorageStats } from '@/lib/api';
import { formatBytes } from '@/lib/format';
import { useI18n } from '@/lib/i18n';

const { t } = useI18n();
const router = useRouter();

const stats = ref<AdminStorageStats | null>(null);
const loading = ref(true);
const runningGc = ref(false);
const gcToast = ref('');

const pendingRows = computed(() => {
  const r = stats.value?.reclaimable;
  if (!r) return 0;
  return (
    r.expired_otps +
    r.expired_sessions +
    r.expired_refresh_tokens +
    r.expired_idempotency_keys +
    r.old_audit_logs
  );
});

const maxSlotBytes = computed(() => {
  if (!stats.value) return 1;
  return Math.max(1, ...stats.value.by_slot.map((s) => s.active_bytes + s.snapshot_bytes));
});

function slotLabel(slot: string): string {
  switch (slot) {
    case 'settings':
      return t('slotSettings');
    case 'vocabulary':
      return t('slotVocabulary');
    case 'corrections':
      return t('slotCorrections');
    case 'materials':
      return t('slotMaterials');
    default:
      return slot;
  }
}

async function load() {
  loading.value = true;
  try {
    stats.value = await api.getStorage();
  } catch (err) {
    if (err instanceof ApiError && err.status === 401) {
      await router.replace('/admin/login');
    }
  } finally {
    loading.value = false;
  }
}

async function triggerGC() {
  if (runningGc.value) return;
  runningGc.value = true;
  gcToast.value = '';
  try {
    const res = await api.runGC();
    const r = res.reclaimed;
    const sum =
      r.otp_challenges_deleted +
      r.sessions_deleted +
      r.refresh_tokens_deleted +
      r.idempotency_keys_deleted +
      r.grace_tokens_scrubbed +
      r.audit_logs_deleted;
    gcToast.value = t('gcDone', { n: sum });
    await load();
  } finally {
    runningGc.value = false;
  }
}

onMounted(load);
</script>

<template>
  <div class="space-y-6">
    <!-- Toast -->
    <div
      v-if="gcToast"
      class="flex items-center gap-2 rounded-xl px-4 py-2.5 text-xs font-medium"
      style="background: var(--fr-success-soft); color: var(--fr-success)"
      role="status"
    >
      <CheckCircle2 class="h-4 w-4 shrink-0" />
      <span>{{ gcToast }}</span>
    </div>

    <!-- Top 3 Cards -->
    <div class="grid grid-cols-1 gap-4 sm:grid-cols-3">
      <div class="fr-card p-5">
        <div class="flex items-center justify-between">
          <span class="text-xs font-medium" style="color: var(--fr-muted)">{{ t('storageTotalEncrypted') }}</span>
          <span class="flex h-9 w-9 items-center justify-center rounded-xl" style="background: var(--fr-brand-soft); color: var(--fr-brand)">
            <HardDrive class="h-4 w-4" />
          </span>
        </div>
        <div class="tabular-nums mt-3 text-2xl font-semibold">
          {{ stats ? formatBytes(stats.total_storage_bytes) : '—' }}
        </div>
        <div class="tabular-nums mt-1 text-xs" style="color: var(--fr-muted)">
          {{
            stats
              ? t('storageActiveVsSnap', {
                  active: formatBytes(stats.total_active_bytes),
                  snap: formatBytes(stats.total_snapshot_bytes),
                })
              : '—'
          }}
        </div>
      </div>

      <div class="fr-card p-5">
        <div class="flex items-center justify-between">
          <span class="text-xs font-medium" style="color: var(--fr-muted)">{{ t('storageDbDisk') }}</span>
          <span class="flex h-9 w-9 items-center justify-center rounded-xl" style="background: var(--fr-info-soft); color: var(--fr-info)">
            <Database class="h-4 w-4" />
          </span>
        </div>
        <div class="tabular-nums mt-3 text-2xl font-semibold">
          {{ stats ? formatBytes(stats.db_file_bytes) : '—' }}
        </div>
        <div class="mt-1 text-xs" style="color: var(--fr-muted)">
          {{ t('storageDbMeta') }}
        </div>
      </div>

      <div class="fr-card p-5">
        <div class="flex items-center justify-between">
          <span class="text-xs font-medium" style="color: var(--fr-muted)">{{ t('storagePendingGc') }}</span>
          <span class="flex h-9 w-9 items-center justify-center rounded-xl" style="background: var(--fr-success-soft); color: var(--fr-success)">
            <Sparkles class="h-4 w-4" />
          </span>
        </div>
        <div class="tabular-nums mt-3 text-2xl font-semibold">
          {{ stats ? pendingRows : '—' }}
        </div>
        <div class="mt-1 text-xs" style="color: var(--fr-muted)">
          {{ t('storagePendingHint') }}
        </div>
      </div>
    </div>

    <!-- Breakdown + GC Panel -->
    <div class="grid grid-cols-1 gap-5 lg:grid-cols-12">
      <!-- Slot Breakdown -->
      <section class="fr-card p-5 lg:col-span-7">
        <div class="flex items-center justify-between">
          <h2 class="text-sm font-semibold">{{ t('storageBySlot') }}</h2>
          <button
            type="button"
            class="fr-btn-secondary inline-flex h-8 items-center gap-1.5 rounded-lg px-2.5 text-xs font-medium"
            :disabled="loading"
            @click="load"
          >
            <RefreshCw class="h-3.5 w-3.5" :class="{ 'animate-spin': loading }" />
            <span>{{ t('refresh') }}</span>
          </button>
        </div>

        <div v-if="stats" class="mt-4 space-y-4">
          <div v-for="row in stats.by_slot" :key="row.slot">
            <div class="flex items-center justify-between text-xs">
              <span class="font-medium">{{ slotLabel(row.slot) }}</span>
              <span class="tabular-nums" style="color: var(--fr-muted)">
                {{ formatBytes(row.active_bytes + row.snapshot_bytes) }}
                ({{ row.active_count }} / {{ row.snapshot_count }})
              </span>
            </div>
            <div class="mt-1.5 flex h-2 w-full overflow-hidden rounded-full" style="background: var(--fr-line)">
              <div
                class="h-full"
                :style="{
                  width: `${Math.round((row.active_bytes / maxSlotBytes) * 100)}%`,
                  background: 'var(--fr-brand)',
                }"
              />
              <div
                class="h-full"
                :style="{
                  width: `${Math.round((row.snapshot_bytes / maxSlotBytes) * 100)}%`,
                  background: 'var(--fr-info)',
                  opacity: 0.55,
                }"
              />
            </div>
          </div>
        </div>
      </section>

      <!-- Manual GC Trigger -->
      <section class="fr-card p-5 lg:col-span-5">
        <div class="flex items-center justify-between">
          <h2 class="text-sm font-semibold">{{ t('gcTitle') }}</h2>
          <button
            type="button"
            :disabled="runningGc"
            class="fr-btn-primary inline-flex h-9 items-center gap-1.5 rounded-lg px-3.5 text-xs font-medium"
            @click="triggerGC"
          >
            <Trash2 class="h-3.5 w-3.5" />
            <span>{{ runningGc ? t('gcRunning') : t('gcRunBtn') }}</span>
          </button>
        </div>

        <ul v-if="stats" class="fr-divide mt-4 text-xs">
          <li class="flex items-center justify-between py-2.5">
            <span style="color: var(--fr-muted)">{{ t('gcOtp') }}</span>
            <span class="tabular-nums font-mono font-medium">{{ stats.reclaimable.expired_otps }}</span>
          </li>
          <li class="flex items-center justify-between py-2.5">
            <span style="color: var(--fr-muted)">{{ t('gcSessions') }}</span>
            <span class="tabular-nums font-mono font-medium">{{ stats.reclaimable.expired_sessions }}</span>
          </li>
          <li class="flex items-center justify-between py-2.5">
            <span style="color: var(--fr-muted)">{{ t('gcRefresh') }}</span>
            <span class="tabular-nums font-mono font-medium">{{ stats.reclaimable.expired_refresh_tokens }}</span>
          </li>
          <li class="flex items-center justify-between py-2.5">
            <span style="color: var(--fr-muted)">{{ t('gcIdem') }}</span>
            <span class="tabular-nums font-mono font-medium">{{ stats.reclaimable.expired_idempotency_keys }}</span>
          </li>
          <li class="flex items-center justify-between py-2.5">
            <span style="color: var(--fr-muted)">{{ t('gcAudit') }}</span>
            <span class="tabular-nums font-mono font-medium">{{ stats.reclaimable.old_audit_logs }}</span>
          </li>
        </ul>
      </section>
    </div>
  </div>
</template>
