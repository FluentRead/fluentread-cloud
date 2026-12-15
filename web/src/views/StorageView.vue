<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue';
import {
  CheckCircle2,
  Clock,
  Database,
  Download,
  Eye,
  HardDrive,
  Info,
  Layers,
  RefreshCw,
  Sparkles,
  Table2,
  Trash2,
} from 'lucide-vue-next';
import ErrorBanner from '@/components/ErrorBanner.vue';
import SkeletonBlock from '@/components/SkeletonBlock.vue';
import DonutChart, { type DonutSegment } from '@/components/charts/DonutChart.vue';
import {
  api,
  isAbortError,
  isUnauthorizedError,
  type AdminStorageStats,
  type CheckpointResult,
  type GCPreviewResult,
} from '@/lib/api';
import { formatBytes, formatNumber, formatRelativeTime, usagePercent } from '@/lib/format';
import { useI18n } from '@/lib/i18n';
import { useKeyboardShortcuts } from '@/lib/shortcuts';
import { useToast } from '@/lib/toast';

const { t, locale } = useI18n();
const toast = useToast();

const stats = ref<AdminStorageStats | null>(null);
const loading = ref(true);
const loadError = ref('');
const actionError = ref('');

const previewingGc = ref(false);
const gcPreview = ref<GCPreviewResult | null>(null);
const runningGc = ref(false);

const checkpointing = ref(false);
const lastCheckpointDelta = ref<CheckpointResult | null>(null);
const downloadingBackup = ref(false);

let loadSeq = 0;
let loadAbort: AbortController | null = null;
let backupAbort: AbortController | null = null;

const pendingRows = computed(() => {
  const r = stats.value?.reclaimable;
  if (!r) return 0;
  if (typeof r.total_rows === 'number') return r.total_rows;
  return (
    r.expired_otps +
    r.expired_sessions +
    r.expired_refresh_tokens +
    r.expired_idempotency_keys +
    (r.expired_grace_tokens ?? 0) +
    (r.expired_admin_revoked ?? 0) +
    r.old_audit_logs
  );
});

const estimatedReclaimBytes = computed(() => stats.value?.reclaimable.estimated_reclaim_bytes ?? 0);

const maxSlotBytes = computed(() => {
  if (!stats.value) return 1;
  return Math.max(1, ...stats.value.by_slot.map((s) => s.active_bytes + s.snapshot_bytes));
});

const maxTotalStorage = computed(() => stats.value?.max_total_storage_bytes ?? 0);

const sqliteDonutSegments = computed<DonutSegment[]>(() => {
  if (!stats.value) return [];
  const main = stats.value.db_main_bytes ?? stats.value.db_file_bytes;
  const wal = stats.value.db_wal_bytes ?? 0;
  const freelist = stats.value.db_freelist_bytes ?? 0;
  const shm = stats.value.db_shm_bytes ?? 0;
  const activeMain = Math.max(0, main - freelist);
  return [
    {
      key: 'main',
      label: t('storageSqliteMain'),
      value: activeMain,
      displayValue: formatBytes(activeMain),
      color: 'var(--fr-chart-2)',
    },
    {
      key: 'wal',
      label: t('storageSqliteWal'),
      value: wal,
      displayValue: formatBytes(wal),
      color: 'var(--fr-chart-1)',
    },
    {
      key: 'freelist',
      label: t('storageSqliteFreelist'),
      value: freelist,
      displayValue: formatBytes(freelist),
      color: 'var(--fr-chart-4)',
    },
    ...(shm > 0
      ? [
          {
            key: 'shm',
            label: t('storageSqliteShm'),
            value: shm,
            displayValue: formatBytes(shm),
            color: 'var(--fr-chart-5)',
          },
        ]
      : []),
  ];
});

const tableRowEntries = computed(() => {
  const counts = stats.value?.table_row_counts;
  if (!counts) return [];
  return Object.entries(counts)
    .map(([name, count]) => ({ name, count }))
    .sort((a, b) => b.count - a.count);
});

const gcBreakdownItems = computed(() => {
  const src = gcPreview.value?.reclaimed;
  const rec = stats.value?.reclaimable;
  return [
    {
      key: 'otp',
      label: t('gcOtp'),
      count: src ? src.otp_challenges_deleted : rec?.expired_otps ?? 0,
    },
    {
      key: 'sessions',
      label: t('gcSessions'),
      count: src ? src.sessions_deleted : rec?.expired_sessions ?? 0,
    },
    {
      key: 'refresh',
      label: t('gcRefresh'),
      count: src ? src.refresh_tokens_deleted : rec?.expired_refresh_tokens ?? 0,
    },
    {
      key: 'idem',
      label: t('gcIdem'),
      count: src ? src.idempotency_keys_deleted : rec?.expired_idempotency_keys ?? 0,
    },
    {
      key: 'grace',
      label: t('gcGrace'),
      count: src ? src.grace_tokens_scrubbed : rec?.expired_grace_tokens ?? 0,
    },
    {
      key: 'admin_revoked',
      label: t('gcAdminRevoked'),
      count: src ? src.admin_revoked_deleted ?? 0 : rec?.expired_admin_revoked ?? 0,
    },
    {
      key: 'audit',
      label: t('gcAudit'),
      count: src ? src.audit_logs_deleted : rec?.old_audit_logs ?? 0,
    },
  ];
});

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

async function triggerPreviewGC() {
  if (previewingGc.value || runningGc.value) return;
  previewingGc.value = true;
  actionError.value = '';
  try {
    const res = await api.previewGC();
    gcPreview.value = res;
    if (res.total_rows > 0) {
      toast.info(
        t('gcPreviewBanner', {
          rows: res.total_rows,
          bytes: formatBytes(res.estimated_reclaim_bytes),
        }),
      );
    } else {
      toast.info(t('gcPreviewClean'));
    }
  } catch (err) {
    if (isUnauthorizedError(err)) return;
    actionError.value = err instanceof Error && err.message ? err.message : t('errNetwork');
  } finally {
    previewingGc.value = false;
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
      res.total_rows ??
      r.otp_challenges_deleted +
        r.sessions_deleted +
        r.refresh_tokens_deleted +
        r.idempotency_keys_deleted +
        r.grace_tokens_scrubbed +
        r.audit_logs_deleted +
        (r.admin_revoked_deleted ?? 0);
    gcPreview.value = null;
    toast.success(t('gcDone', { n: sum }));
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
    lastCheckpointDelta.value = res;
    toast.success(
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
    toast.success(t('backupDone'));
    await load();
  } catch (err) {
    if (isAbortError(err) || isUnauthorizedError(err)) return;
    actionError.value = err instanceof Error && err.message ? err.message : t('errNetwork');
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
  loadAbort?.abort();
  backupAbort?.abort();
});
</script>

<template>
  <div class="space-y-6">
    <!-- Error Banner -->
    <ErrorBanner
      v-if="loadError || actionError"
      :message="loadError ? t('errLoadFailed', { msg: loadError }) : t('errActionFailed', { msg: actionError })"
      :retrying="loading"
      @retry="actionError = ''; load()"
    />

    <!-- Top 3 Summary Cards -->
    <div v-if="loading && !stats" class="grid grid-cols-1 gap-4 sm:grid-cols-3">
      <div v-for="i in 3" :key="i" class="fr-card space-y-3 p-5">
        <SkeletonBlock height="0.85rem" />
        <SkeletonBlock height="1.75rem" />
        <SkeletonBlock height="0.75rem" />
      </div>
    </div>

    <div v-else class="grid grid-cols-1 gap-4 sm:grid-cols-3">
      <!-- Total Ciphertext -->
      <div class="fr-card fr-card-hover p-5">
        <div class="flex items-center justify-between">
          <span class="text-xs font-medium" style="color: var(--fr-muted)">{{ t('storageTotalEncrypted') }}</span>
          <span class="flex h-9 w-9 items-center justify-center rounded-xl" style="background: var(--fr-brand-soft); color: var(--fr-brand)">
            <HardDrive class="h-4 w-4" />
          </span>
        </div>
        <div class="tabular-nums mt-2.5 text-2xl font-semibold">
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
              class="h-full rounded-full transition-all duration-300"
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

      <!-- SQLite Disk Footprint -->
      <div class="fr-card fr-card-hover p-5">
        <div class="flex items-center justify-between">
          <span class="text-xs font-medium" style="color: var(--fr-muted)">{{ t('storageDbDisk') }}</span>
          <span class="flex h-9 w-9 items-center justify-center rounded-xl" style="background: var(--fr-info-soft); color: var(--fr-info)">
            <Database class="h-4 w-4" />
          </span>
        </div>
        <div class="tabular-nums mt-2.5 text-2xl font-semibold">
          {{ stats ? formatBytes(stats.db_file_bytes) : '—' }}
        </div>
        <div class="tabular-nums mt-1 text-xs" style="color: var(--fr-muted)">
          {{
            stats
              ? t('storageDbBreakdown', {
                  main: formatBytes(stats.db_main_bytes ?? stats.db_file_bytes),
                  wal: formatBytes(stats.db_wal_bytes ?? 0),
                  free: formatBytes(stats.db_freelist_bytes ?? 0),
                })
              : '—'
          }}
        </div>
        <div class="mt-1 text-[11px]" style="color: var(--fr-muted)">
          {{ t('storageDbMeta') }}
        </div>
      </div>

      <!-- Pending GC -->
      <div class="fr-card fr-card-hover p-5">
        <div class="flex items-center justify-between">
          <span class="text-xs font-medium" style="color: var(--fr-muted)">{{ t('storagePendingGc') }}</span>
          <span class="flex h-9 w-9 items-center justify-center rounded-xl" style="background: var(--fr-success-soft); color: var(--fr-success)">
            <Sparkles class="h-4 w-4" />
          </span>
        </div>
        <div class="tabular-nums mt-2.5 text-2xl font-semibold">
          {{ stats ? formatNumber(pendingRows) : '—' }}
        </div>
        <div class="tabular-nums mt-1 text-xs" style="color: var(--fr-muted)">
          {{ t('storagePendingHint', { size: formatBytes(estimatedReclaimBytes) }) }}
        </div>
      </div>
    </div>

    <!-- SQLite Breakdown & Table Row Counts + Slot Breakdown -->
    <div class="grid grid-cols-1 gap-5 lg:grid-cols-12">
      <!-- SQLite Storage Breakdown + Table Counts -->
      <section class="fr-card p-5 lg:col-span-6">
        <div class="flex items-center justify-between gap-2">
          <div class="flex items-center gap-2">
            <Database class="h-4 w-4" style="color: var(--fr-info)" />
            <h2 class="text-sm font-semibold">{{ t('storageSqliteBreakdownTitle') }}</h2>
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

        <div v-if="stats" class="mt-5 space-y-5">
          <DonutChart
            :segments="sqliteDonutSegments"
            :center-label="t('storageDbDisk')"
            :center-value="formatBytes(stats.db_file_bytes)"
            :size="144"
          />

          <div
            v-if="stats.sqlite"
            class="tabular-nums rounded-xl px-3.5 py-2.5 font-mono text-[11px]"
            style="background: var(--fr-surface-soft); border: 1px solid var(--fr-line); color: var(--fr-muted)"
          >
            {{
              t('storageSqlitePages', {
                pageSize: formatBytes(stats.sqlite.page_size),
                pages: formatNumber(stats.sqlite.page_count),
                freePages: formatNumber(stats.sqlite.freelist_count),
              })
            }}
          </div>

          <!-- Table Row Counts -->
          <div v-if="tableRowEntries.length > 0">
            <div class="mb-2.5 flex items-center gap-1.5 text-xs font-semibold" style="color: var(--fr-ink)">
              <Table2 class="h-3.5 w-3.5" style="color: var(--fr-muted)" />
              <span>{{ t('storageTableCountsTitle') }}</span>
            </div>
            <div class="grid grid-cols-2 gap-2 sm:grid-cols-3">
              <div
                v-for="entry in tableRowEntries"
                :key="entry.name"
                class="flex items-center justify-between gap-2 rounded-xl px-3 py-2 text-xs"
                style="background: var(--fr-surface-soft); border: 1px solid var(--fr-line)"
              >
                <span class="truncate font-mono text-[11px]" style="color: var(--fr-muted)">{{ entry.name }}</span>
                <span class="tabular-nums shrink-0 font-mono font-semibold" style="color: var(--fr-ink)">
                  {{ formatNumber(entry.count) }}
                </span>
              </div>
            </div>
          </div>
        </div>
      </section>

      <!-- Slot Ciphertext Distribution -->
      <section class="fr-card p-5 lg:col-span-6">
        <div class="flex flex-wrap items-center justify-between gap-2">
          <h2 class="text-sm font-semibold">{{ t('storageBySlot') }}</h2>
          <div class="flex items-center gap-3 text-[11px]" style="color: var(--fr-muted)">
            <span class="inline-flex items-center gap-1.5">
              <span class="h-2.5 w-2.5 rounded-full" style="background: var(--fr-brand)" />
              {{ t('storageLegendActive') }}
            </span>
            <span class="inline-flex items-center gap-1.5">
              <span class="h-2.5 w-2.5 rounded-full" style="background: var(--fr-info); opacity: 0.7" />
              {{ t('storageLegendSnapshots') }}
            </span>
          </div>
        </div>

        <div v-if="loading && !stats" class="mt-4 space-y-3">
          <SkeletonBlock :lines="4" height="2rem" />
        </div>

        <div v-else-if="stats" class="mt-5 space-y-4">
          <div v-for="row in stats.by_slot" :key="row.slot">
            <div class="flex items-center justify-between gap-2 text-xs">
              <span class="font-medium" style="color: var(--fr-ink)">{{ slotLabel(row.slot) }}</span>
              <span class="tabular-nums font-mono text-[11px]" style="color: var(--fr-muted)">
                {{ formatBytes(row.active_bytes + row.snapshot_bytes) }}
                · {{ row.active_count }} {{ t('storageLegendActive') }} / {{ row.snapshot_count }} {{ t('storageLegendSnapshots') }}
              </span>
            </div>
            <div class="mt-1.5 flex h-2.5 w-full overflow-hidden rounded-full" style="background: var(--fr-line)">
              <div
                class="h-full transition-all duration-300"
                :style="{
                  width: `${Math.round((row.active_bytes / maxSlotBytes) * 100)}%`,
                  background: 'var(--fr-brand)',
                }"
              />
              <div
                class="h-full transition-all duration-300"
                :style="{
                  width: `${Math.round((row.snapshot_bytes / maxSlotBytes) * 100)}%`,
                  background: 'var(--fr-info)',
                  opacity: 0.65,
                }"
              />
            </div>
          </div>
        </div>
      </section>
    </div>

    <!-- Interactive Garbage Collection & SQLite Maintenance Row -->
    <div class="grid grid-cols-1 gap-5 lg:grid-cols-12">
      <!-- Garbage Collection Card with Dry-Run Preview -->
      <section class="fr-card p-5 lg:col-span-7">
        <div class="flex flex-wrap items-start justify-between gap-3">
          <div>
            <h2 class="text-sm font-semibold" style="color: var(--fr-ink)">{{ t('gcTitle') }}</h2>
            <p class="mt-1 text-xs leading-relaxed" style="color: var(--fr-muted)">
              {{ t('gcDesc') }}
            </p>
          </div>
          <div class="flex flex-wrap items-center gap-2">
            <button
              type="button"
              :disabled="previewingGc || runningGc"
              class="fr-btn-secondary inline-flex h-9 items-center gap-1.5 rounded-lg px-3 text-xs font-medium"
              @click="triggerPreviewGC"
            >
              <Eye class="h-3.5 w-3.5" style="color: var(--fr-info)" />
              <span>{{ previewingGc ? t('gcPreviewing') : t('gcPreviewBtn') }}</span>
            </button>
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
        </div>

        <!-- Dry-Run Preview Callout -->
        <div
          v-if="gcPreview"
          class="mt-4 flex items-start gap-2.5 rounded-xl px-3.5 py-2.5 text-xs"
          :style="
            gcPreview.total_rows > 0
              ? 'background: var(--fr-info-soft); color: var(--fr-info); border: 1px solid color-mix(in srgb, var(--fr-info) 24%, transparent)'
              : 'background: var(--fr-success-soft); color: var(--fr-success); border: 1px solid color-mix(in srgb, var(--fr-success) 24%, transparent)'
          "
          role="status"
        >
          <Info v-if="gcPreview.total_rows > 0" class="mt-0.5 h-4 w-4 shrink-0" />
          <CheckCircle2 v-else class="mt-0.5 h-4 w-4 shrink-0" />
          <span>
            {{
              gcPreview.total_rows > 0
                ? t('gcPreviewBanner', {
                    rows: formatNumber(gcPreview.total_rows),
                    bytes: formatBytes(gcPreview.estimated_reclaim_bytes),
                  })
                : t('gcPreviewClean')
            }}
          </span>
        </div>

        <ul v-if="stats" class="fr-divide mt-4 text-xs">
          <li
            v-for="item in gcBreakdownItems"
            :key="item.key"
            class="flex items-center justify-between py-2.5"
          >
            <span style="color: var(--fr-muted)">{{ item.label }}</span>
            <span
              class="tabular-nums rounded-md px-2 py-0.5 font-mono text-xs font-semibold"
              :style="
                item.count > 0
                  ? 'background: var(--fr-warning-soft); color: var(--fr-warning)'
                  : 'background: var(--fr-surface-soft); color: var(--fr-muted)'
              "
            >
              {{ formatNumber(item.count) }}
            </span>
          </li>
        </ul>
      </section>

      <!-- SQLite Maintenance & Snapshot Backup -->
      <section class="fr-card flex flex-col justify-between p-5 lg:col-span-5">
        <div>
          <h2 class="text-sm font-semibold" style="color: var(--fr-ink)">
            {{ t('storageMaintTitle') }}
          </h2>
          <p class="mt-1 text-xs leading-relaxed" style="color: var(--fr-muted)">
            {{ t('storageMaintDesc') }}
          </p>

          <!-- Maintenance Timestamps -->
          <div v-if="stats?.maintenance" class="mt-4 grid grid-cols-2 gap-2.5 text-xs">
            <div class="fr-card-soft px-3 py-2.5">
              <div class="flex items-center gap-1 text-[11px]" style="color: var(--fr-muted)">
                <Clock class="h-3 w-3" /> {{ t('storageLastGc') }}
              </div>
              <div class="tabular-nums mt-1 font-medium" style="color: var(--fr-ink)">
                {{ formatRelativeTime(stats.maintenance.last_gc_at, locale, t('never')) }}
              </div>
            </div>
            <div class="fr-card-soft px-3 py-2.5">
              <div class="flex items-center gap-1 text-[11px]" style="color: var(--fr-muted)">
                <Clock class="h-3 w-3" /> {{ t('storageLastCheckpoint') }}
              </div>
              <div class="tabular-nums mt-1 font-medium" style="color: var(--fr-ink)">
                {{ formatRelativeTime(stats.maintenance.last_checkpoint_at, locale, t('never')) }}
              </div>
            </div>
            <div class="fr-card-soft px-3 py-2.5">
              <div class="flex items-center gap-1 text-[11px]" style="color: var(--fr-muted)">
                <Clock class="h-3 w-3" /> {{ t('storageLastBackup') }}
              </div>
              <div class="tabular-nums mt-1 font-medium" style="color: var(--fr-ink)">
                {{ formatRelativeTime(stats.maintenance.last_backup_at, locale, t('never')) }}
              </div>
            </div>
            <div class="fr-card-soft px-3 py-2.5">
              <div class="text-[11px]" style="color: var(--fr-muted)">{{ t('storageEstBackup') }}</div>
              <div class="tabular-nums mt-1 font-mono font-medium" style="color: var(--fr-ink)">
                {{ formatBytes(stats.maintenance.estimated_backup_bytes || stats.db_file_bytes) }}
              </div>
            </div>
          </div>

          <!-- WAL Checkpoint Before/After Delta Feedback -->
          <div
            v-if="lastCheckpointDelta"
            class="mt-4 rounded-xl p-3.5 text-xs"
            style="background: var(--fr-success-soft); color: var(--fr-success); border: 1px solid color-mix(in srgb, var(--fr-success) 24%, transparent)"
            role="status"
          >
            <div class="flex items-center gap-1.5 font-semibold">
              <CheckCircle2 class="h-4 w-4 shrink-0" />
              <span>{{ t('checkpointDeltaTitle') }}</span>
            </div>
            <div class="tabular-nums mt-1.5 space-y-0.5 text-[11px]">
              <div v-if="lastCheckpointDelta.before && lastCheckpointDelta.after">
                {{
                  t('checkpointDeltaWal', {
                    before: formatBytes(lastCheckpointDelta.before.db_wal_bytes),
                    after: formatBytes(lastCheckpointDelta.after.db_wal_bytes),
                  })
                }}
              </div>
              <div v-if="typeof lastCheckpointDelta.reclaimed_wal_bytes === 'number'">
                {{ t('checkpointDeltaReclaimed', { bytes: formatBytes(Math.max(0, lastCheckpointDelta.reclaimed_wal_bytes)) }) }}
              </div>
            </div>
          </div>
        </div>

        <div class="mt-5 space-y-2.5">
          <button
            type="button"
            :disabled="checkpointing"
            class="fr-btn-secondary inline-flex h-10 w-full items-center justify-center gap-2 rounded-xl text-xs font-medium"
            @click="triggerCheckpoint"
          >
            <Layers class="h-4 w-4" style="color: var(--fr-info)" />
            <span>{{ checkpointing ? t('checkpointing') : t('checkpointBtn') }}</span>
          </button>

          <button
            type="button"
            :disabled="downloadingBackup"
            class="fr-btn-primary inline-flex h-10 w-full items-center justify-center gap-2 rounded-xl text-xs font-medium"
            @click="triggerBackupDownload"
          >
            <Download class="h-4 w-4" />
            <span>{{ downloadingBackup ? t('backingUp') : t('backupBtn') }}</span>
          </button>
        </div>
      </section>
    </div>
  </div>
</template>
