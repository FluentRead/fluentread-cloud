<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue';
import ConfirmModal from '@/components/ConfirmModal.vue';
import ErrorBanner from '@/components/ErrorBanner.vue';
import FrIcon from '@/components/FrIcon.vue';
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
const backupModalOpen = ref(false);
const diagnosticsOpen = ref(false);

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
    { key: 'otp', label: t('gcOtp'), count: src ? src.otp_challenges_deleted : rec?.expired_otps ?? 0 },
    { key: 'sessions', label: t('gcSessions'), count: src ? src.sessions_deleted : rec?.expired_sessions ?? 0 },
    { key: 'refresh', label: t('gcRefresh'), count: src ? src.refresh_tokens_deleted : rec?.expired_refresh_tokens ?? 0 },
    { key: 'idem', label: t('gcIdem'), count: src ? src.idempotency_keys_deleted : rec?.expired_idempotency_keys ?? 0 },
    { key: 'grace', label: t('gcGrace'), count: src ? src.grace_tokens_scrubbed : rec?.expired_grace_tokens ?? 0 },
    { key: 'admin_revoked', label: t('gcAdminRevoked'), count: src ? src.admin_revoked_deleted ?? 0 : rec?.expired_admin_revoked ?? 0 },
    { key: 'audit', label: t('gcAudit'), count: src ? src.audit_logs_deleted : rec?.old_audit_logs ?? 0 },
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
      toast.info(t('gcPreviewBanner', { rows: res.total_rows, bytes: formatBytes(res.estimated_reclaim_bytes) }));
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

async function confirmAndDownloadBackup() {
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
    backupModalOpen.value = false;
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
  onEscape: () => {
    if (backupModalOpen.value) backupModalOpen.value = false;
  },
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
  <div class="space-y-5">
    <ErrorBanner
      v-if="loadError || actionError"
      :message="loadError ? t('errLoadFailed', { msg: loadError }) : t('errActionFailed', { msg: actionError })"
      :retrying="loading"
      @retry="actionError = ''; load()"
    />

    <!-- Top 3 Summary Cards (Neutral, Monochrome FrIcon) -->
    <div v-if="loading && !stats" class="grid grid-cols-1 gap-4 sm:grid-cols-3">
      <div v-for="i in 3" :key="i" class="fr-card space-y-2.5 p-5">
        <SkeletonBlock height="0.8rem" />
        <SkeletonBlock height="1.6rem" />
        <SkeletonBlock height="0.7rem" />
      </div>
    </div>

    <div v-else class="grid grid-cols-1 gap-4 sm:grid-cols-3">
      <div class="fr-card p-5">
        <div class="flex items-center justify-between">
          <span class="text-xs font-medium" style="color: var(--fr-muted)">{{ t('storageTotalEncrypted') }}</span>
          <FrIcon name="hard-drive" :size="16" style="color: var(--fr-muted)" />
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
            <span>{{ formatBytes(maxTotalStorage) }}</span>
            <span>{{ usagePercent(stats.total_storage_bytes, maxTotalStorage) }}%</span>
          </div>
          <div class="mt-1 h-1.5 w-full overflow-hidden rounded-full" style="background: var(--fr-line)">
            <div
              class="h-full rounded-full"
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

      <div class="fr-card p-5">
        <div class="flex items-center justify-between">
          <span class="text-xs font-medium" style="color: var(--fr-muted)">{{ t('storageDbDisk') }}</span>
          <FrIcon name="database" :size="16" style="color: var(--fr-muted)" />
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
      </div>

      <div class="fr-card p-5">
        <div class="flex items-center justify-between">
          <span class="text-xs font-medium" style="color: var(--fr-muted)">{{ t('storagePendingGc') }}</span>
          <FrIcon name="sparkles" :size="16" style="color: var(--fr-muted)" />
        </div>
        <div class="tabular-nums mt-2.5 text-2xl font-semibold">
          {{ stats ? formatNumber(pendingRows) : '—' }}
        </div>
        <div class="tabular-nums mt-1 text-xs" style="color: var(--fr-muted)">
          {{ t('storagePendingHint', { size: formatBytes(estimatedReclaimBytes) }) }}
        </div>
      </div>
    </div>

    <!-- Primary Decision 1: Encrypted Storage by Slot Category -->
    <section class="fr-card p-5">
      <div class="flex flex-wrap items-center justify-between gap-2">
        <h2 class="text-sm font-semibold">{{ t('storageBySlot') }}</h2>
        <div class="flex items-center gap-4 text-xs" style="color: var(--fr-muted)">
          <span class="inline-flex items-center gap-1.5">
            <span class="h-2 w-2 rounded-full" style="background: var(--fr-brand)" />
            {{ t('storageLegendActive') }}
          </span>
          <span class="inline-flex items-center gap-1.5">
            <span class="h-2 w-2 rounded-full" style="background: var(--fr-muted); opacity: 0.65" />
            {{ t('storageLegendSnapshots') }}
          </span>
          <button
            type="button"
            class="fr-btn-secondary inline-flex h-8 items-center gap-1.5 px-2.5 text-xs font-medium"
            :disabled="loading"
            @click="load"
          >
            <FrIcon name="refresh" :size="13" :class="{ 'fr-spin': loading }" />
            <span>{{ t('refresh') }}</span>
          </button>
        </div>
      </div>

      <div v-if="loading && !stats" class="mt-4 space-y-3">
        <SkeletonBlock :lines="4" height="1.75rem" />
      </div>
      <div v-else-if="stats" class="mt-4 grid grid-cols-1 gap-4 sm:grid-cols-2">
        <div v-for="row in stats.by_slot" :key="row.slot" class="fr-card-soft p-3.5">
          <div class="flex items-center justify-between gap-2 text-xs">
            <span class="font-medium" style="color: var(--fr-ink)">{{ slotLabel(row.slot) }}</span>
            <span class="tabular-nums font-mono text-[11px]" style="color: var(--fr-muted)">
              {{ formatBytes(row.active_bytes + row.snapshot_bytes) }}
              · {{ row.active_count }}/{{ row.snapshot_count }}
            </span>
          </div>
          <div class="mt-2 flex h-2 w-full overflow-hidden rounded-full" style="background: var(--fr-line)">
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
                background: 'var(--fr-muted)',
                opacity: 0.55,
              }"
            />
          </div>
        </div>
      </div>
    </section>

    <!-- Primary Decisions 2 & 3: Data Minimization GC + WAL Checkpoint & Hot Backup -->
    <div class="grid grid-cols-1 gap-5 lg:grid-cols-12">
      <!-- GC Card -->
      <section class="fr-card p-5 lg:col-span-7">
        <div class="flex flex-wrap items-start justify-between gap-3">
          <div>
            <h2 class="text-sm font-semibold" style="color: var(--fr-ink)">{{ t('gcTitle') }}</h2>
            <p class="mt-0.5 text-xs" style="color: var(--fr-muted)">{{ t('gcDesc') }}</p>
          </div>
          <div class="flex items-center gap-2">
            <button
              type="button"
              :disabled="previewingGc || runningGc"
              class="fr-btn-secondary inline-flex h-8 items-center gap-1.5 px-3 text-xs font-medium"
              @click="triggerPreviewGC"
            >
              <FrIcon name="eye" :size="13" />
              <span>{{ previewingGc ? t('gcPreviewing') : t('gcPreviewBtn') }}</span>
            </button>
            <button
              type="button"
              :disabled="runningGc"
              class="fr-btn-primary inline-flex h-8 items-center gap-1.5 px-3 text-xs font-medium"
              @click="triggerGC"
            >
              <FrIcon name="trash" :size="13" />
              <span>{{ runningGc ? t('gcRunning') : t('gcRunBtn') }}</span>
            </button>
          </div>
        </div>

        <div
          v-if="gcPreview"
          class="mt-4 flex items-center gap-2 rounded-lg px-3 py-2 text-xs"
          :style="
            gcPreview.total_rows > 0
              ? 'background: var(--fr-info-soft); color: var(--fr-info)'
              : 'background: var(--fr-success-soft); color: var(--fr-success)'
          "
          role="status"
        >
          <FrIcon :name="gcPreview.total_rows > 0 ? 'info' : 'check-circle'" :size="14" class="shrink-0" />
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
            class="flex items-center justify-between py-2"
          >
            <span style="color: var(--fr-muted)">{{ item.label }}</span>
            <span
              class="tabular-nums font-mono text-xs font-medium"
              :style="{ color: item.count > 0 ? 'var(--fr-warning)' : 'var(--fr-muted)' }"
            >
              {{ formatNumber(item.count) }}
            </span>
          </li>
        </ul>
      </section>

      <!-- WAL Checkpoint & Hot Backup Card -->
      <section class="fr-card flex flex-col justify-between p-5 lg:col-span-5">
        <div>
          <h2 class="text-sm font-semibold" style="color: var(--fr-ink)">{{ t('storageMaintTitle') }}</h2>
          <p class="mt-0.5 text-xs" style="color: var(--fr-muted)">{{ t('storageMaintDesc') }}</p>

          <div v-if="stats?.maintenance" class="mt-4 grid grid-cols-2 gap-2.5 text-xs">
            <div class="fr-card-soft px-3 py-2.5">
              <div class="text-[11px]" style="color: var(--fr-muted)">{{ t('storageLastGc') }}</div>
              <div class="tabular-nums mt-0.5 font-medium" style="color: var(--fr-ink)">
                {{ formatRelativeTime(stats.maintenance.last_gc_at, locale, t('never')) }}
              </div>
            </div>
            <div class="fr-card-soft px-3 py-2.5">
              <div class="text-[11px]" style="color: var(--fr-muted)">{{ t('storageLastCheckpoint') }}</div>
              <div class="tabular-nums mt-0.5 font-medium" style="color: var(--fr-ink)">
                {{ formatRelativeTime(stats.maintenance.last_checkpoint_at, locale, t('never')) }}
              </div>
            </div>
            <div class="fr-card-soft px-3 py-2.5">
              <div class="text-[11px]" style="color: var(--fr-muted)">{{ t('storageLastBackup') }}</div>
              <div class="tabular-nums mt-0.5 font-medium" style="color: var(--fr-ink)">
                {{ formatRelativeTime(stats.maintenance.last_backup_at, locale, t('never')) }}
              </div>
            </div>
            <div class="fr-card-soft px-3 py-2.5">
              <div class="text-[11px]" style="color: var(--fr-muted)">{{ t('storageEstBackup') }}</div>
              <div class="tabular-nums mt-0.5 font-mono font-medium" style="color: var(--fr-ink)">
                {{ formatBytes(stats.maintenance.estimated_backup_bytes || stats.db_file_bytes) }}
              </div>
            </div>
          </div>

          <div
            v-if="lastCheckpointDelta && lastCheckpointDelta.before && lastCheckpointDelta.after"
            class="mt-3.5 flex items-center gap-2 rounded-lg px-3 py-2 text-xs"
            style="background: var(--fr-success-soft); color: var(--fr-success)"
            role="status"
          >
            <FrIcon name="check-circle" :size="14" class="shrink-0" />
            <span class="tabular-nums">
              {{
                t('checkpointDeltaWal', {
                  before: formatBytes(lastCheckpointDelta.before.db_wal_bytes),
                  after: formatBytes(lastCheckpointDelta.after.db_wal_bytes),
                  reclaimed: formatBytes(Math.max(0, lastCheckpointDelta.reclaimed_wal_bytes ?? 0)),
                })
              }}
            </span>
          </div>
        </div>

        <div class="mt-5 space-y-2.5">
          <button
            type="button"
            :disabled="checkpointing"
            class="fr-btn-secondary inline-flex h-9 w-full items-center justify-center gap-1.5 text-xs font-medium"
            @click="triggerCheckpoint"
          >
            <FrIcon name="layers" :size="14" />
            <span>{{ checkpointing ? t('checkpointing') : t('checkpointBtn') }}</span>
          </button>

          <button
            type="button"
            data-testid="backup-download-trigger"
            :disabled="downloadingBackup"
            class="fr-btn-primary inline-flex h-9 w-full items-center justify-center gap-1.5 text-xs font-medium"
            @click="backupModalOpen = true"
          >
            <FrIcon name="download" :size="14" />
            <span>{{ downloadingBackup ? t('backingUp') : t('backupBtn') }}</span>
          </button>
        </div>
      </section>
    </div>

    <!-- Single-Line Collapsible Disclosure: Low-Level Database Diagnostics (Collapsed by Default) -->
    <section class="fr-card overflow-hidden">
      <button
        type="button"
        data-testid="storage-diagnostics-toggle"
        class="flex w-full items-center justify-between px-5 py-3.5 text-left text-xs font-medium"
        style="color: var(--fr-muted)"
        :aria-expanded="diagnosticsOpen"
        @click="diagnosticsOpen = !diagnosticsOpen"
      >
        <span class="flex items-center gap-2">
          <FrIcon name="database" :size="14" />
          <span style="color: var(--fr-ink)">{{ t('storageDiagnosticsToggle') }}</span>
          <span v-if="stats?.sqlite && !diagnosticsOpen" class="tabular-nums hidden text-[11px] sm:inline">
            {{ stats.sqlite.journal_mode.toUpperCase() }} · {{ formatNumber(stats.sqlite.page_count) }} pages
          </span>
        </span>
        <FrIcon :name="diagnosticsOpen ? 'chevron-down' : 'chevron-right'" :size="14" />
      </button>

      <div
        v-if="diagnosticsOpen && stats"
        class="grid grid-cols-1 gap-5 border-t p-5 lg:grid-cols-12"
        style="border-color: var(--fr-line)"
      >
        <div class="space-y-4 lg:col-span-6">
          <DonutChart
            :segments="sqliteDonutSegments"
            :center-label="t('storageDbDisk')"
            :center-value="formatBytes(stats.db_file_bytes)"
            :size="136"
          />
          <div
            v-if="stats.sqlite"
            class="tabular-nums rounded-lg px-3 py-2 font-mono text-[11px]"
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
        </div>

        <div v-if="tableRowEntries.length > 0" class="lg:col-span-6">
          <div class="mb-2.5 text-xs font-semibold" style="color: var(--fr-ink)">
            {{ t('storageTableCountsTitle') }}
          </div>
          <div class="grid grid-cols-2 gap-2">
            <div
              v-for="entry in tableRowEntries"
              :key="entry.name"
              class="flex items-center justify-between gap-2 rounded-lg px-3 py-2 text-xs"
              style="background: var(--fr-surface-soft); border: 1px solid var(--fr-line)"
            >
              <span class="truncate font-mono text-[11px]" style="color: var(--fr-muted)">{{ entry.name }}</span>
              <span class="tabular-nums shrink-0 font-mono font-medium" style="color: var(--fr-ink)">
                {{ formatNumber(entry.count) }}
              </span>
            </div>
          </div>
        </div>
      </div>
    </section>

    <!-- Backup Security Warning Confirmation Modal -->
    <ConfirmModal
      :open="backupModalOpen"
      tone="warning"
      :title="t('backupModalTitle')"
      :description="t('backupModalDesc')"
      :confirm-label="t('backupModalConfirm')"
      :busy="downloadingBackup"
      @close="backupModalOpen = false"
      @confirm="confirmAndDownloadBackup"
    />
  </div>
</template>
