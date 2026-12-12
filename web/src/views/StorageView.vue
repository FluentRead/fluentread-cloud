<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue';
import {
  AlertCircle,
  CheckCircle2,
  Database,
  Download,
  HardDrive,
  Layers,
  RefreshCw,
  Sparkles,
  Trash2,
} from 'lucide-vue-next';
import { api, isAbortError, isUnauthorizedError, type AdminStorageStats } from '@/lib/api';
import { formatBytes, usagePercent } from '@/lib/format';
import { useI18n } from '@/lib/i18n';

const { t } = useI18n();

const stats = ref<AdminStorageStats | null>(null);
const loading = ref(true);
const loadError = ref('');
const actionError = ref('');
const runningGc = ref(false);
const checkpointing = ref(false);
const downloadingBackup = ref(false);
const toast = ref('');

let toastTimer: number | undefined;
let loadSeq = 0;
let loadAbort: AbortController | null = null;
let backupAbort: AbortController | null = null;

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

const maxTotalStorage = computed(() => stats.value?.max_total_storage_bytes ?? 0);

const hasDbBreakdown = computed(() => {
  if (!stats.value) return false;
  return (
    typeof stats.value.db_main_bytes === 'number' ||
    typeof stats.value.db_wal_bytes === 'number' ||
    typeof stats.value.db_freelist_bytes === 'number'
  );
});

function showToast(msg: string) {
  toast.value = msg;
  window.clearTimeout(toastTimer);
  toastTimer = window.setTimeout(() => {
    toast.value = '';
  }, 4000);
}

function barColor(pct: number): string {
  if (pct >= 90) return 'var(--fr-danger)';
  if (pct >= 75) return 'var(--fr-warning)';
  return 'var(--fr-brand)';
}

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
  const seq = ++loadSeq;
  loadAbort?.abort();
  const ctrl = new AbortController();
  loadAbort = ctrl;

  loading.value = true;
  loadError.value = '';
  try {
    const res = await api.getStorage(ctrl.signal);
    if (seq !== loadSeq) return;
    stats.value = res;
  } catch (err) {
    if (seq !== loadSeq || isAbortError(err) || isUnauthorizedError(err)) return;
    loadError.value = err instanceof Error && err.message ? err.message : t('errNetwork');
  } finally {
    if (seq === loadSeq) {
      loading.value = false;
    }
  }
}

async function triggerGC() {
  if (runningGc.value) return;
  runningGc.value = true;
  actionError.value = '';
  try {
    const res = await api.runGC();
    const r = res.reclaimed;
    const sum =
      r.otp_challenges_deleted +
      r.sessions_deleted +
      r.refresh_tokens_deleted +
      r.idempotency_keys_deleted +
      r.grace_tokens_scrubbed +
      r.audit_logs_deleted +
      (r.admin_revoked_deleted ?? 0);
    showToast(t('gcDone', { n: sum }));
    await load();
  } catch (err) {
    if (isUnauthorizedError(err)) return;
    actionError.value = err instanceof Error && err.message ? err.message : t('errNetwork');
  } finally {
    runningGc.value = false;
  }
}

async function triggerCheckpoint() {
  if (checkpointing.value) return;
  checkpointing.value = true;
  actionError.value = '';
  try {
    const res = await api.checkpointWAL();
    showToast(
      t('checkpointDone', {
        main: formatBytes(res.db_main_bytes),
        wal: formatBytes(res.db_wal_bytes),
      }),
    );
    await load();
  } catch (err) {
    if (isUnauthorizedError(err)) return;
    actionError.value = err instanceof Error && err.message ? err.message : t('errNetwork');
  } finally {
    checkpointing.value = false;
  }
}

async function triggerBackupDownload() {
  if (downloadingBackup.value) return;
  downloadingBackup.value = true;
  actionError.value = '';
  backupAbort?.abort();
  const ctrl = new AbortController();
  backupAbort = ctrl;
  try {
    const { blob, filename } = await api.downloadBackup(ctrl.signal);
    const url = URL.createObjectURL(blob);
    const link = document.createElement('a');
    link.href = url;
    link.download = filename;
    document.body.appendChild(link);
    link.click();
    document.body.removeChild(link);
    URL.revokeObjectURL(url);
    showToast(t('backupDone'));
  } catch (err) {
    if (isAbortError(err) || isUnauthorizedError(err)) return;
    actionError.value = err instanceof Error && err.message ? err.message : t('errNetwork');
  } finally {
    downloadingBackup.value = false;
  }
}

onMounted(() => {
  void load();
});

onUnmounted(() => {
  loadAbort?.abort();
  backupAbort?.abort();
  window.clearTimeout(toastTimer);
});
</script>

<template>
  <div class="space-y-6">
    <!-- Toast -->
    <div
      v-if="toast"
      class="flex items-center gap-2 rounded-xl px-4 py-2.5 text-xs font-medium"
      style="background: var(--fr-success-soft); color: var(--fr-success)"
      role="status"
    >
      <CheckCircle2 class="h-4 w-4 shrink-0" />
      <span>{{ toast }}</span>
    </div>

    <!-- Error Banner (Load or Mutation) -->
    <div
      v-if="loadError || actionError"
      class="flex flex-wrap items-center justify-between gap-3 rounded-2xl px-4 py-3 text-xs"
      style="background: var(--fr-danger-soft); color: var(--fr-danger); border: 1px solid color-mix(in srgb, var(--fr-danger) 24%, transparent)"
      role="alert"
    >
      <div class="flex items-center gap-2">
        <AlertCircle class="h-4 w-4 shrink-0" />
        <span>
          {{
            loadError
              ? t('errLoadFailed', { msg: loadError })
              : t('errActionFailed', { msg: actionError })
          }}
        </span>
      </div>
      <button
        type="button"
        class="fr-btn-secondary inline-flex h-8 items-center gap-1.5 rounded-lg px-3 text-xs font-medium"
        :disabled="loading"
        @click="actionError = ''; load()"
      >
        <RefreshCw class="h-3.5 w-3.5" :class="{ 'animate-spin': loading }" />
        <span>{{ t('retry') }}</span>
      </button>
    </div>

    <!-- Top 3 Cards -->
    <div class="grid grid-cols-1 gap-4 sm:grid-cols-3">
      <!-- Total Ciphertext -->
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
        <div v-if="stats && maxTotalStorage > 0" class="mt-2.5">
          <div class="tabular-nums flex items-center justify-between text-[11px]" style="color: var(--fr-muted)">
            <span>
              {{
                t('capacityStorage', {
                  used: formatBytes(stats.total_storage_bytes),
                  max: formatBytes(maxTotalStorage),
                })
              }}
            </span>
            <span>{{ usagePercent(stats.total_storage_bytes, maxTotalStorage) }}%</span>
          </div>
          <div class="mt-1 h-1.5 w-full overflow-hidden rounded-full" style="background: var(--fr-line)">
            <div
              class="h-full rounded-full transition-all duration-200"
              :style="{
                width: `${Math.max(
                  stats.total_storage_bytes > 0 ? 3 : 0,
                  usagePercent(stats.total_storage_bytes, maxTotalStorage),
                )}%`,
                background: barColor(usagePercent(stats.total_storage_bytes, maxTotalStorage)),
              }"
            />
          </div>
        </div>
      </div>

      <!-- SQLite Disk + Maintenance Actions -->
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
        <div v-if="stats && hasDbBreakdown" class="tabular-nums mt-1 text-xs" style="color: var(--fr-muted)">
          {{
            t('storageDbBreakdown', {
              main: formatBytes(stats.db_main_bytes ?? 0),
              wal: formatBytes(stats.db_wal_bytes ?? 0),
              free: formatBytes(stats.db_freelist_bytes ?? 0),
            })
          }}
        </div>
        <div class="mt-1 text-[11px]" style="color: var(--fr-muted)">
          {{ t('storageDbMeta') }}
        </div>
        <div class="mt-3 flex flex-wrap items-center gap-2">
          <button
            type="button"
            :disabled="checkpointing"
            class="fr-btn-secondary inline-flex h-8 items-center gap-1.5 rounded-lg px-2.5 text-xs font-medium disabled:opacity-40"
            @click="triggerCheckpoint"
          >
            <Layers class="h-3.5 w-3.5" style="color: var(--fr-info)" />
            <span>{{ checkpointing ? t('checkpointing') : t('checkpointBtn') }}</span>
          </button>
          <button
            type="button"
            :disabled="downloadingBackup"
            class="fr-btn-secondary inline-flex h-8 items-center gap-1.5 rounded-lg px-2.5 text-xs font-medium disabled:opacity-40"
            @click="triggerBackupDownload"
          >
            <Download class="h-3.5 w-3.5" style="color: var(--fr-brand)" />
            <span>{{ downloadingBackup ? t('backingUp') : t('backupBtn') }}</span>
          </button>
        </div>
      </div>

      <!-- Pending GC -->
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
        <div class="flex flex-wrap items-center justify-between gap-2">
          <div class="flex flex-wrap items-center gap-3">
            <h2 class="text-sm font-semibold">{{ t('storageBySlot') }}</h2>
            <!-- 2-dot Active / Snapshots legend -->
            <div class="flex items-center gap-3 text-[11px]" style="color: var(--fr-muted)">
              <span class="inline-flex items-center gap-1.5">
                <span class="h-2 w-2 rounded-full" style="background: var(--fr-brand)" />
                {{ t('storageLegendActive') }}
              </span>
              <span class="inline-flex items-center gap-1.5">
                <span class="h-2 w-2 rounded-full" style="background: var(--fr-info); opacity: 0.65" />
                {{ t('storageLegendSnapshots') }}
              </span>
            </div>
          </div>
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

        <div v-if="loading && !stats" class="mt-6 py-8 text-center text-xs" style="color: var(--fr-muted)">
          {{ t('loading') }}
        </div>

        <div v-else-if="stats" class="mt-4 space-y-4">
          <div v-for="row in stats.by_slot" :key="row.slot">
            <div class="flex items-center justify-between gap-2 text-xs">
              <span class="font-medium">{{ slotLabel(row.slot) }}</span>
              <span class="tabular-nums" style="color: var(--fr-muted)">
                {{ formatBytes(row.active_bytes + row.snapshot_bytes) }}
                · {{ row.active_count }} {{ t('storageLegendActive') }} / {{ row.snapshot_count }} {{ t('storageLegendSnapshots') }}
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

        <div v-if="loading && !stats" class="mt-6 py-8 text-center text-xs" style="color: var(--fr-muted)">
          {{ t('loading') }}
        </div>

        <ul v-else-if="stats" class="fr-divide mt-4 text-xs">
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
