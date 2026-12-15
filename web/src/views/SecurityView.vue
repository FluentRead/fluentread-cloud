<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue';
import { useRoute, useRouter } from 'vue-router';
import {
  AlertCircle,
  AlertTriangle,
  CheckCircle2,
  ChevronDown,
  ChevronRight,
  Clock,
  Copy,
  Download,
  Info,
  Mail,
  Radio,
  RefreshCw,
  Search,
  Send,
  Settings,
  Shield,
  ShieldCheck,
  X,
  XCircle,
} from 'lucide-vue-next';
import EmptyState from '@/components/EmptyState.vue';
import ErrorBanner from '@/components/ErrorBanner.vue';
import PaginationBar from '@/components/PaginationBar.vue';
import SkeletonBlock from '@/components/SkeletonBlock.vue';
import {
  ApiError,
  api,
  isAbortError,
  isUnauthorizedError,
  type AdminConfigSnapshot,
  type AuditActorType,
  type AuditListSummary,
  type AuditLogEntry,
  type MailerDiagnostics,
} from '@/lib/api';
import {
  copyTextToClipboard,
  formatBytes,
  formatDateTimeFull,
  formatNumber,
  formatRelativeTime,
  formatTime,
} from '@/lib/format';
import { useI18n } from '@/lib/i18n';
import { useKeyboardShortcuts } from '@/lib/shortcuts';
import { useToast } from '@/lib/toast';

const { t, locale, formatAuditAction, formatChecklistTitle } = useI18n();
const toast = useToast();
const route = useRoute();
const router = useRouter();

type Tab = 'audit' | 'config' | 'mailer';
type TimeRange = '' | '24h' | '7d' | '30d';

const activeTab = ref<Tab>('audit');

// Audit state
const auditEntries = ref<AuditLogEntry[]>([]);
const auditSummary = ref<AuditListSummary | null>(null);
const auditTotal = ref(0);
const auditPage = ref(1);
const auditLimit = ref(25);
const auditQuery = ref('');
const auditActorType = ref<AuditActorType>('');
const auditAction = ref('');
const auditStatus = ref('');
const auditRange = ref<TimeRange>('');
const auditLoading = ref(false);
const auditError = ref('');
const autoRefresh = ref(false);
const exporting = ref<'csv' | 'json' | null>(null);
const expandedId = ref<number | null>(null);
const auditSearchInputRef = ref<HTMLInputElement | null>(null);

// Config state
const configSnap = ref<AdminConfigSnapshot | null>(null);
const configLoading = ref(false);
const configError = ref('');

// Mailer test state
const testEmail = ref('');
const emailValidationError = ref('');
const sendingMail = ref(false);
const mailResult = ref<{
  ok: boolean;
  text: string;
  latencyMs?: number;
  testedAt?: string;
  diagnostics?: MailerDiagnostics;
} | null>(null);

// Request guards, abort controllers & timers
let auditSeq = 0;
let auditAbort: AbortController | null = null;
let configSeq = 0;
let configAbort: AbortController | null = null;
let searchTimer: number | undefined;
let autoRefreshTimer: number | undefined;

const defaultActionOptions = [
  'admin_login',
  'admin_login_rate_limited',
  'admin_logout',
  'admin_quota_update',
  'admin_suspend_user',
  'admin_unsuspend_user',
  'admin_revoke_session',
  'admin_revoke_sessions',
  'admin_reset_vault',
  'admin_delete_user',
  'admin_gc_run',
  'system_gc_run',
  'admin_wal_checkpoint',
  'admin_db_backup',
  'admin_audit_export',
  'mailer_test',
  'auth_login',
  'otp_send',
  'otp_verify',
  'otp_max_attempts',
  'refresh_token_reuse',
  'vault_init',
  'vault_sync',
  'key_rewrap',
  'vault_reset',
  'account_delete',
];

const availableActions = computed(() => {
  const merged = new Set<string>(defaultActionOptions);
  for (const act of auditSummary.value?.available_actions ?? []) {
    if (act) merged.add(act);
  }
  return Array.from(merged);
});

const hasActiveAuditFilters = computed(() =>
  Boolean(
    auditQuery.value.trim() ||
      auditActorType.value ||
      auditAction.value ||
      auditStatus.value ||
      auditRange.value,
  ),
);

const isNonProdMailer = computed(() => {
  const mode = configSnap.value?.mailer.mode;
  return mode === 'console' || mode === 'stub';
});

const checklistPassCount = computed(
  () => (configSnap.value?.checklist ?? []).filter((c) => c.status === 'pass').length,
);

function computeFromIso(range: TimeRange): string | undefined {
  if (!range) return undefined;
  const now = Date.now();
  const msMap: Record<Exclude<TimeRange, ''>, number> = {
    '24h': 24 * 3600 * 1000,
    '7d': 7 * 24 * 3600 * 1000,
    '30d': 30 * 24 * 3600 * 1000,
  };
  return new Date(now - msMap[range]).toISOString();
}

function inferActorType(entry: AuditLogEntry): string {
  if (entry.actor_type) return entry.actor_type;
  if (entry.actor === 'admin' || entry.action.startsWith('admin_')) return 'admin';
  if (entry.actor === 'system' || entry.actor === 'janitor') return 'system';
  return 'user';
}

function actorBadgeStyle(actorType: string): string {
  if (actorType === 'admin') {
    return 'background: var(--fr-brand-soft); color: var(--fr-brand-on-soft)';
  }
  if (actorType === 'system') {
    return 'background: var(--fr-purple-soft); color: var(--fr-purple)';
  }
  return 'background: var(--fr-info-soft); color: var(--fr-info)';
}

function auditStatusStyle(status: string): string {
  if (status === 'ok') {
    return 'background: var(--fr-success-soft); color: var(--fr-success)';
  }
  if (status === 'warn' || status === 'rate_limited') {
    return 'background: var(--fr-warning-soft); color: var(--fr-warning)';
  }
  return 'background: var(--fr-danger-soft); color: var(--fr-danger)';
}

function checklistTone(status: 'pass' | 'warn' | 'fail') {
  if (status === 'pass') {
    return {
      bg: 'var(--fr-success-soft)',
      fg: 'var(--fr-success)',
      label: t('checklistStatusPass'),
    };
  }
  if (status === 'warn') {
    return {
      bg: 'var(--fr-warning-soft)',
      fg: 'var(--fr-warning)',
      label: t('checklistStatusWarn'),
    };
  }
  return {
    bg: 'var(--fr-danger-soft)',
    fg: 'var(--fr-danger)',
    label: t('checklistStatusFail'),
  };
}

function registrationModeLabel(mode?: string): string {
  if (!mode || mode === 'open') return t('regModeOpen');
  if (mode === 'allowlist') return t('regModeAllowlist');
  if (mode === 'closed') return t('regModeClosed');
  return mode;
}

function switchTab(next: Tab) {
  activeTab.value = next;
  const query = { ...route.query, tab: next };
  void router.replace({ query });
}

function resetAuditFilters() {
  auditQuery.value = '';
  auditActorType.value = '';
  auditAction.value = '';
  auditStatus.value = '';
  auditRange.value = '';
  auditPage.value = 1;
  void loadAudit();
}

function toggleExpand(id: number) {
  expandedId.value = expandedId.value === id ? null : id;
}

async function copyValue(val: string) {
  if (!val) return;
  const ok = await copyTextToClipboard(val);
  if (ok) toast.success(t('copiedValue'));
  else toast.error(t('copyFailed'));
}

async function copyEntryJson(entry: AuditLogEntry) {
  await copyValue(JSON.stringify(entry, null, 2));
}

async function loadAudit(silent = false) {
  const seq = ++auditSeq;
  auditAbort?.abort();
  const ctrl = new AbortController();
  auditAbort = ctrl;

  if (!silent) {
    auditLoading.value = true;
  }
  auditError.value = '';
  try {
    const res = await api.listAudit(
      {
        q: auditQuery.value.trim() || undefined,
        actor_type: auditActorType.value || undefined,
        action: auditAction.value || undefined,
        status: auditStatus.value || undefined,
        from: computeFromIso(auditRange.value),
        page: auditPage.value,
        limit: auditLimit.value,
      },
      ctrl.signal,
    );
    if (seq !== auditSeq) return;
    auditEntries.value = res.entries;
    auditTotal.value = res.total;
    auditSummary.value = res.summary ?? null;
  } catch (err) {
    if (seq !== auditSeq || isAbortError(err) || isUnauthorizedError(err)) return;
    auditError.value = err instanceof Error && err.message ? err.message : t('errNetwork');
  } finally {
    if (seq === auditSeq) {
      auditLoading.value = false;
    }
  }
}

async function handleExport(format: 'csv' | 'json') {
  if (exporting.value) return;
  exporting.value = format;
  try {
    const { blob, filename } = await api.exportAudit({
      format,
      q: auditQuery.value.trim() || undefined,
      actor_type: auditActorType.value || undefined,
      action: auditAction.value || undefined,
      status: auditStatus.value || undefined,
      from: computeFromIso(auditRange.value),
      limit: 5000,
    });
    const url = URL.createObjectURL(blob);
    const link = document.createElement('a');
    link.href = url;
    link.download = filename;
    document.body.appendChild(link);
    link.click();
    document.body.removeChild(link);
    URL.revokeObjectURL(url);
    toast.success(t('auditExportSuccess'));
  } catch (err) {
    if (isUnauthorizedError(err)) return;
    toast.error(t('errActionFailed', { msg: err instanceof Error ? err.message : t('errNetwork') }));
  } finally {
    exporting.value = null;
  }
}

async function loadConfig() {
  const seq = ++configSeq;
  configAbort?.abort();
  const ctrl = new AbortController();
  configAbort = ctrl;

  configLoading.value = true;
  configError.value = '';
  try {
    const res = await api.getConfig(ctrl.signal);
    if (seq !== configSeq) return;
    configSnap.value = res;
  } catch (err) {
    if (seq !== configSeq || isAbortError(err) || isUnauthorizedError(err)) return;
    configError.value = err instanceof Error && err.message ? err.message : t('errNetwork');
  } finally {
    if (seq === configSeq) {
      configLoading.value = false;
    }
  }
}

function handleAuditPageChange(nextPage: number) {
  auditPage.value = nextPage;
  expandedId.value = null;
  void loadAudit();
}

function handleAuditLimitChange(nextLimit: number) {
  auditLimit.value = nextLimit;
  auditPage.value = 1;
  expandedId.value = null;
  void loadAudit();
}

function validateEmail(addr: string): boolean {
  return /^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(addr.trim());
}

async function handleSendTestEmail() {
  const trimmed = testEmail.value.trim();
  emailValidationError.value = '';
  if (!validateEmail(trimmed)) {
    emailValidationError.value = t('mailerInvalidEmail');
    return;
  }
  if (sendingMail.value) return;

  sendingMail.value = true;
  mailResult.value = null;
  try {
    const res = await api.sendTestEmail(trimmed);
    mailResult.value = {
      ok: true,
      text: t('mailerSentOk'),
      latencyMs: res.latency_ms,
      testedAt: res.tested_at,
      diagnostics: res.diagnostics,
    };
    toast.success(t('mailerSentOk'));
    void loadAudit(true);
  } catch (err) {
    if (isUnauthorizedError(err)) return;
    let diag: MailerDiagnostics | undefined;
    let latency: number | undefined;
    if (err instanceof ApiError && err.details) {
      const d = err.details;
      if (typeof d.latency_ms === 'number') latency = d.latency_ms;
      if (d.diagnostics && typeof d.diagnostics === 'object') {
        diag = d.diagnostics as MailerDiagnostics;
      }
    }
    mailResult.value = {
      ok: false,
      text: err instanceof Error && err.message ? err.message : t('errNetwork'),
      latencyMs: latency,
      diagnostics: diag,
    };
  } finally {
    sendingMail.value = false;
  }
}

watch(auditQuery, (val) => {
  window.clearTimeout(searchTimer);
  if (!val) {
    auditPage.value = 1;
    void loadAudit();
    return;
  }
  searchTimer = window.setTimeout(() => {
    auditPage.value = 1;
    void loadAudit();
  }, 240);
});

watch([auditActorType, auditAction, auditStatus, auditRange], () => {
  auditPage.value = 1;
  expandedId.value = null;
  void loadAudit();
});

watch(autoRefresh, (enabled) => {
  window.clearInterval(autoRefreshTimer);
  if (enabled) {
    autoRefreshTimer = window.setInterval(() => {
      if (activeTab.value === 'audit') {
        void loadAudit(true);
      }
    }, 15_000);
  }
});

useKeyboardShortcuts({
  onSearch: () => {
    if (activeTab.value === 'audit') {
      auditSearchInputRef.value?.focus();
    }
  },
  onRefresh: () => {
    if (activeTab.value === 'audit') void loadAudit();
    else if (activeTab.value === 'config') void loadConfig();
  },
  onEscape: () => {
    expandedId.value = null;
  },
});

onMounted(() => {
  const qTab = route.query.tab;
  if (qTab === 'audit' || qTab === 'config' || qTab === 'mailer') {
    activeTab.value = qTab;
  }
  if (typeof route.query.action === 'string' && route.query.action) {
    auditAction.value = route.query.action;
  }
  void Promise.all([loadAudit(), loadConfig()]);
});

onUnmounted(() => {
  window.clearTimeout(searchTimer);
  window.clearInterval(autoRefreshTimer);
  auditAbort?.abort();
  configAbort?.abort();
});
</script>

<template>
  <div class="space-y-5">
    <!-- Segmented Tabs -->
    <div
      class="inline-flex flex-wrap rounded-xl p-1"
      style="background: var(--fr-surface); border: 1px solid var(--fr-line)"
      role="tablist"
    >
      <button
        type="button"
        role="tab"
        :aria-selected="activeTab === 'audit'"
        class="inline-flex h-9 items-center gap-1.5 rounded-lg px-3.5 text-xs font-medium transition-colors"
        :style="
          activeTab === 'audit'
            ? 'background: var(--fr-brand-soft); color: var(--fr-brand-on-soft)'
            : 'color: var(--fr-muted)'
        "
        @click="switchTab('audit')"
      >
        <Shield class="h-3.5 w-3.5" />
        <span>{{ t('tabAudit') }}</span>
      </button>
      <button
        type="button"
        role="tab"
        :aria-selected="activeTab === 'config'"
        class="inline-flex h-9 items-center gap-1.5 rounded-lg px-3.5 text-xs font-medium transition-colors"
        :style="
          activeTab === 'config'
            ? 'background: var(--fr-brand-soft); color: var(--fr-brand-on-soft)'
            : 'color: var(--fr-muted)'
        "
        @click="switchTab('config')"
      >
        <Settings class="h-3.5 w-3.5" />
        <span>{{ t('tabConfig') }}</span>
      </button>
      <button
        type="button"
        role="tab"
        :aria-selected="activeTab === 'mailer'"
        class="inline-flex h-9 items-center gap-1.5 rounded-lg px-3.5 text-xs font-medium transition-colors"
        :style="
          activeTab === 'mailer'
            ? 'background: var(--fr-brand-soft); color: var(--fr-brand-on-soft)'
            : 'color: var(--fr-muted)'
        "
        @click="switchTab('mailer')"
      >
        <Mail class="h-3.5 w-3.5" />
        <span>{{ t('tabMailer') }}</span>
      </button>
    </div>

    <!-- ==================== TAB 1: AUDIT LOGS ==================== -->
    <section v-if="activeTab === 'audit'" class="space-y-4">
      <ErrorBanner
        v-if="auditError"
        :message="t('errLoadFailed', { msg: auditError })"
        :retrying="auditLoading"
        @retry="loadAudit()"
      />

      <!-- Summary Metric Strip -->
      <div v-if="auditSummary" class="grid grid-cols-2 gap-3 sm:grid-cols-4">
        <div class="fr-card px-4 py-3">
          <div class="text-[11px]" style="color: var(--fr-muted)">{{ t('auditSummaryTotal') }}</div>
          <div class="tabular-nums mt-1 text-xl font-semibold" style="color: var(--fr-ink)">
            {{ formatNumber(auditSummary.total_filtered) }}
          </div>
        </div>
        <button
          type="button"
          class="fr-card fr-card-hover px-4 py-3 text-left"
          @click="auditStatus = auditStatus === 'ok' ? '' : 'ok'"
        >
          <div class="text-[11px]" style="color: var(--fr-muted)">{{ t('auditSummaryOk') }}</div>
          <div class="tabular-nums mt-1 text-xl font-semibold" style="color: var(--fr-success)">
            {{ formatNumber(auditSummary.by_status.ok) }}
          </div>
        </button>
        <button
          type="button"
          class="fr-card fr-card-hover px-4 py-3 text-left"
          @click="auditStatus = auditStatus === 'warn' ? '' : 'warn'"
        >
          <div class="text-[11px]" style="color: var(--fr-muted)">{{ t('auditSummaryWarn') }}</div>
          <div class="tabular-nums mt-1 text-xl font-semibold" style="color: var(--fr-warning)">
            {{ formatNumber(auditSummary.by_status.warn) }}
          </div>
        </button>
        <button
          type="button"
          class="fr-card fr-card-hover px-4 py-3 text-left"
          @click="auditStatus = auditStatus === 'error' ? '' : 'error'"
        >
          <div class="text-[11px]" style="color: var(--fr-muted)">{{ t('auditSummaryError') }}</div>
          <div class="tabular-nums mt-1 text-xl font-semibold" style="color: var(--fr-danger)">
            {{ formatNumber(auditSummary.by_status.failed + auditSummary.by_status.error) }}
          </div>
        </button>
      </div>

      <!-- Full Audit Filter Toolbar + Table -->
      <div class="fr-card overflow-hidden">
        <div class="space-y-3 border-b p-4" style="border-color: var(--fr-line)">
          <!-- Row 1: Search + Live/Refresh/Export -->
          <div class="flex flex-col gap-2.5 lg:flex-row lg:items-center lg:justify-between">
            <div class="relative flex-1 lg:max-w-md">
              <Search class="pointer-events-none absolute top-1/2 left-3 h-4 w-4 -translate-y-1/2" style="color: var(--fr-muted)" />
              <input
                ref="auditSearchInputRef"
                v-model="auditQuery"
                type="text"
                class="fr-input h-9 w-full pr-8 pl-9 text-xs"
                :placeholder="t('auditSearchPlaceholder')"
              />
              <button
                v-if="auditQuery"
                type="button"
                class="absolute top-1/2 right-2 inline-flex h-5 w-5 -translate-y-1/2 items-center justify-center rounded"
                style="color: var(--fr-muted)"
                :aria-label="t('clearSearch')"
                @click="auditQuery = ''"
              >
                <X class="h-3.5 w-3.5" />
              </button>
            </div>

            <div class="flex flex-wrap items-center gap-2">
              <button
                type="button"
                class="inline-flex h-9 items-center gap-1.5 rounded-lg px-3 text-xs font-medium transition-colors"
                :style="
                  autoRefresh
                    ? 'background: var(--fr-success-soft); color: var(--fr-success); border: 1px solid color-mix(in srgb, var(--fr-success) 30%, transparent)'
                    : 'background: var(--fr-surface); color: var(--fr-muted); border: 1px solid var(--fr-line)'
                "
                @click="autoRefresh = !autoRefresh"
              >
                <Radio class="h-3.5 w-3.5" :class="{ 'animate-pulse': autoRefresh }" />
                <span>{{ autoRefresh ? t('auditAutoRefreshOn') : t('auditAutoRefresh') }}</span>
              </button>

              <button
                type="button"
                class="fr-btn-secondary inline-flex h-9 items-center gap-1.5 rounded-lg px-3 text-xs font-medium"
                :disabled="auditLoading"
                @click="loadAudit()"
              >
                <RefreshCw class="h-3.5 w-3.5" :class="{ 'animate-spin': auditLoading }" />
                <span>{{ t('refresh') }}</span>
              </button>

              <button
                type="button"
                class="fr-btn-secondary inline-flex h-9 items-center gap-1.5 rounded-lg px-3 text-xs font-medium"
                :disabled="Boolean(exporting)"
                @click="handleExport('csv')"
              >
                <Download class="h-3.5 w-3.5" style="color: var(--fr-brand)" />
                <span>{{ exporting === 'csv' ? t('working') : t('auditExportCsv') }}</span>
              </button>

              <button
                type="button"
                class="fr-btn-secondary inline-flex h-9 items-center gap-1.5 rounded-lg px-3 text-xs font-medium"
                :disabled="Boolean(exporting)"
                @click="handleExport('json')"
              >
                <Download class="h-3.5 w-3.5" style="color: var(--fr-info)" />
                <span>{{ exporting === 'json' ? t('working') : t('auditExportJson') }}</span>
              </button>
            </div>
          </div>

          <!-- Row 2: Dropdown Filters + Reset -->
          <div class="flex flex-wrap items-center gap-2">
            <select
              v-model="auditAction"
              class="fr-input h-8 px-2.5 text-xs font-medium"
              aria-label="Filter event type"
            >
              <option value="">{{ t('auditFilterAll') }}</option>
              <option v-for="act in availableActions" :key="act" :value="act">
                {{ formatAuditAction(act) }} ({{ act }})
              </option>
            </select>

            <select
              v-model="auditActorType"
              class="fr-input h-8 px-2.5 text-xs font-medium"
              aria-label="Filter actor type"
            >
              <option value="">{{ t('auditActorAll') }}</option>
              <option value="admin">{{ t('auditActorAdmin') }}</option>
              <option value="user">{{ t('auditActorUser') }}</option>
              <option value="system">{{ t('auditActorSystem') }}</option>
            </select>

            <select
              v-model="auditStatus"
              class="fr-input h-8 px-2.5 text-xs font-medium"
              aria-label="Filter status"
            >
              <option value="">{{ t('auditStatusAll') }}</option>
              <option value="ok">{{ t('auditStatusOk') }}</option>
              <option value="warn">{{ t('auditStatusWarn') }}</option>
              <option value="error">{{ t('auditStatusFailed') }}</option>
            </select>

            <select
              v-model="auditRange"
              class="fr-input h-8 px-2.5 text-xs font-medium"
              aria-label="Filter time range"
            >
              <option value="">{{ t('auditRangeAll') }}</option>
              <option value="24h">{{ t('auditRange24h') }}</option>
              <option value="7d">{{ t('auditRange7d') }}</option>
              <option value="30d">{{ t('auditRange30d') }}</option>
            </select>

            <button
              v-if="hasActiveAuditFilters"
              type="button"
              class="fr-btn-ghost inline-flex h-8 items-center gap-1 rounded-lg px-2.5 text-xs font-medium"
              @click="resetAuditFilters"
            >
              <X class="h-3 w-3" />
              <span>{{ t('resetFilters') }}</span>
            </button>
          </div>

          <!-- Top Actions Quick Chips -->
          <div
            v-if="auditSummary && auditSummary.top_actions.length > 0"
            class="flex flex-wrap items-center gap-1.5 pt-0.5"
          >
            <span class="text-[11px] font-medium" style="color: var(--fr-muted)">
              {{ t('topActionsLabel') }}:
            </span>
            <button
              v-for="item in auditSummary.top_actions.slice(0, 6)"
              :key="item.action"
              type="button"
              class="inline-flex items-center gap-1 rounded-full px-2 py-0.5 text-[11px] font-medium transition-colors"
              :style="
                auditAction === item.action
                  ? 'background: var(--fr-brand-soft); color: var(--fr-brand-on-soft); border: 1px solid var(--fr-brand-border)'
                  : 'background: var(--fr-surface-soft); color: var(--fr-muted); border: 1px solid var(--fr-line)'
              "
              @click="auditAction = auditAction === item.action ? '' : item.action"
            >
              <span>{{ formatAuditAction(item.action) }}</span>
              <span class="tabular-nums font-mono opacity-80">{{ item.count }}</span>
            </button>
          </div>
        </div>

        <!-- Loading Skeleton -->
        <div v-if="auditLoading && auditEntries.length === 0" class="space-y-2.5 p-5">
          <SkeletonBlock v-for="i in 6" :key="i" height="2.4rem" />
        </div>

        <!-- Empty State -->
        <EmptyState
          v-else-if="auditEntries.length === 0"
          :icon="Shield"
          :title="t('auditEmptyTitle')"
          :description="t('auditEmptyDesc')"
        >
          <template v-if="hasActiveAuditFilters" #action>
            <button
              type="button"
              class="fr-btn-secondary h-8 rounded-lg px-3 text-xs font-medium"
              @click="resetAuditFilters"
            >
              {{ t('resetFilters') }}
            </button>
          </template>
        </EmptyState>

        <!-- Structured Audit List with Expandable Detail Inspector -->
        <div v-else class="fr-divide">
          <!-- Column Header (Desktop) -->
          <div
            class="hidden grid-cols-12 gap-3 px-4 py-2.5 text-[11px] font-semibold uppercase tracking-wider md:grid"
            style="background: var(--fr-surface-soft); color: var(--fr-muted)"
          >
            <div class="col-span-2">{{ t('auditColTime') }}</div>
            <div class="col-span-1">{{ t('auditColStatus') }}</div>
            <div class="col-span-2">{{ t('auditColActor') }}</div>
            <div class="col-span-4">{{ t('auditColEvent') }}</div>
            <div class="col-span-3">{{ t('auditColTarget') }}</div>
          </div>

          <div v-for="entry in auditEntries" :key="entry.id">
            <button
              type="button"
              class="fr-row-hover grid w-full grid-cols-1 gap-2 px-4 py-3 text-left text-xs md:grid-cols-12 md:items-center md:gap-3"
              :aria-expanded="expandedId === entry.id"
              @click="toggleExpand(entry.id)"
            >
              <!-- Time -->
              <div class="tabular-nums flex items-center gap-1.5 md:col-span-2" style="color: var(--fr-muted)">
                <ChevronDown v-if="expandedId === entry.id" class="h-3.5 w-3.5 shrink-0" />
                <ChevronRight v-else class="h-3.5 w-3.5 shrink-0 opacity-60" />
                <div class="min-w-0">
                  <div class="font-medium" style="color: var(--fr-ink)">
                    {{ formatTime(entry.created_at, locale, '') }}
                  </div>
                  <div class="text-[10px]">
                    {{ formatRelativeTime(entry.created_at, locale, '') }}
                  </div>
                </div>
              </div>

              <!-- Status -->
              <div class="md:col-span-1">
                <span
                  class="inline-flex rounded-md px-2 py-0.5 font-mono text-[11px] font-semibold"
                  :style="auditStatusStyle(entry.status)"
                >
                  {{ entry.status }}
                </span>
              </div>

              <!-- Actor -->
              <div class="flex min-w-0 items-center gap-1.5 md:col-span-2">
                <span
                  class="shrink-0 rounded px-1.5 py-0.5 text-[10px] font-semibold uppercase"
                  :style="actorBadgeStyle(inferActorType(entry))"
                >
                  {{ inferActorType(entry) }}
                </span>
                <span class="truncate font-mono text-[11px]" style="color: var(--fr-muted)">
                  {{ entry.actor }}
                </span>
              </div>

              <!-- Localized Human Description + Action Key -->
              <div class="min-w-0 md:col-span-4">
                <div class="truncate font-medium" style="color: var(--fr-ink)">
                  {{ formatAuditAction(entry.action) }}
                </div>
                <div class="truncate font-mono text-[11px]" style="color: var(--fr-muted)">
                  {{ entry.action }}
                </div>
              </div>

              <!-- Target & Detail Preview -->
              <div class="min-w-0 md:col-span-3">
                <div v-if="entry.target" class="truncate font-mono text-[11px]" style="color: var(--fr-ink-secondary)">
                  {{ entry.target }}
                </div>
                <div v-if="entry.detail" class="truncate text-[11px]" style="color: var(--fr-muted)">
                  {{ entry.detail }}
                </div>
                <span v-if="!entry.target && !entry.detail" style="color: var(--fr-muted)">—</span>
              </div>
            </button>

            <!-- Expandable Detail Panel -->
            <div
              v-if="expandedId === entry.id"
              class="border-t px-4 py-3.5 text-xs sm:px-8"
              style="background: var(--fr-surface-soft); border-color: var(--fr-line)"
            >
              <div class="flex flex-wrap items-center justify-between gap-2">
                <span class="text-xs font-semibold" style="color: var(--fr-ink)">
                  {{ t('auditDetailTitle') }} #{{ entry.id }}
                </span>
                <button
                  type="button"
                  class="fr-btn-secondary inline-flex h-7 items-center gap-1 rounded-lg px-2.5 text-[11px] font-medium"
                  @click.stop="copyEntryJson(entry)"
                >
                  <Copy class="h-3 w-3" />
                  <span>{{ t('auditCopyJson') }}</span>
                </button>
              </div>
              <dl class="mt-3 grid grid-cols-1 gap-x-6 gap-y-2 sm:grid-cols-2 lg:grid-cols-3">
                <div>
                  <dt class="text-[10px] uppercase" style="color: var(--fr-muted)">{{ t('auditDetailTimestamp') }}</dt>
                  <dd class="tabular-nums mt-0.5 font-mono">{{ formatDateTimeFull(entry.created_at, locale) }}</dd>
                </div>
                <div>
                  <dt class="text-[10px] uppercase" style="color: var(--fr-muted)">{{ t('auditDetailActor') }}</dt>
                  <dd class="mt-0.5 font-mono">{{ entry.actor }} ({{ inferActorType(entry) }})</dd>
                </div>
                <div>
                  <dt class="text-[10px] uppercase" style="color: var(--fr-muted)">{{ t('auditDetailAction') }}</dt>
                  <dd class="mt-0.5 font-mono">{{ entry.action }}</dd>
                </div>
                <div>
                  <dt class="text-[10px] uppercase" style="color: var(--fr-muted)">{{ t('auditDetailTarget') }}</dt>
                  <dd class="mt-0.5 break-all font-mono">{{ entry.target || '—' }}</dd>
                </div>
                <div class="sm:col-span-2">
                  <dt class="text-[10px] uppercase" style="color: var(--fr-muted)">{{ t('auditDetailRaw') }}</dt>
                  <dd
                    class="mt-0.5 break-all rounded-lg px-2.5 py-1.5 font-mono text-[11px]"
                    style="background: var(--fr-surface); border: 1px solid var(--fr-line)"
                  >
                    {{ entry.detail || '—' }}
                  </dd>
                </div>
              </dl>
            </div>
          </div>
        </div>

        <!-- Pagination -->
        <PaginationBar
          v-if="auditEntries.length > 0"
          :page="auditPage"
          :limit="auditLimit"
          :total="auditTotal"
          :loading="auditLoading"
          :page-sizes="[25, 50, 100]"
          @update:page="handleAuditPageChange"
          @update:limit="handleAuditLimitChange"
        />
      </div>
    </section>

    <!-- ==================== TAB 2: RUNTIME CONFIG & CHECKLIST ==================== -->
    <section v-if="activeTab === 'config'" class="space-y-5">
      <ErrorBanner
        v-if="configError"
        :message="t('errLoadFailed', { msg: configError })"
        :retrying="configLoading"
        @retry="loadConfig"
      />

      <div v-if="configLoading && !configSnap" class="space-y-4">
        <SkeletonBlock height="10rem" />
        <div class="grid grid-cols-1 gap-4 md:grid-cols-2">
          <SkeletonBlock height="12rem" />
          <SkeletonBlock height="12rem" />
        </div>
      </div>

      <template v-else-if="configSnap">
        <!-- Structured Security & Readiness Checklist -->
        <div v-if="configSnap.checklist && configSnap.checklist.length > 0" class="fr-card p-5">
          <div class="flex flex-wrap items-center justify-between gap-2">
            <div class="flex items-center gap-2">
              <ShieldCheck class="h-4 w-4" style="color: var(--fr-brand)" />
              <h2 class="text-sm font-semibold" style="color: var(--fr-ink)">
                {{ t('checklistTitle') }}
              </h2>
            </div>
            <div class="flex items-center gap-2">
              <span
                class="tabular-nums rounded-full px-2.5 py-1 text-xs font-semibold"
                :style="
                  checklistPassCount === configSnap.checklist.length
                    ? 'background: var(--fr-success-soft); color: var(--fr-success)'
                    : 'background: var(--fr-warning-soft); color: var(--fr-warning)'
                "
              >
                {{ t('checklistScore', { pass: checklistPassCount, total: configSnap.checklist.length }) }}
              </span>
              <button
                type="button"
                class="fr-btn-secondary inline-flex h-8 items-center gap-1.5 rounded-lg px-2.5 text-xs font-medium"
                :disabled="configLoading"
                @click="loadConfig"
              >
                <RefreshCw class="h-3.5 w-3.5" :class="{ 'animate-spin': configLoading }" />
                <span>{{ t('refresh') }}</span>
              </button>
            </div>
          </div>

          <div class="mt-4 grid grid-cols-1 gap-2.5 md:grid-cols-2">
            <div
              v-for="item in configSnap.checklist"
              :key="item.id"
              class="flex items-start justify-between gap-3 rounded-xl p-3 text-xs"
              style="background: var(--fr-surface-soft); border: 1px solid var(--fr-line)"
            >
              <div class="flex min-w-0 items-start gap-2.5">
                <CheckCircle2
                  v-if="item.status === 'pass'"
                  class="mt-0.5 h-4 w-4 shrink-0"
                  style="color: var(--fr-success)"
                />
                <AlertTriangle
                  v-else-if="item.status === 'warn'"
                  class="mt-0.5 h-4 w-4 shrink-0"
                  style="color: var(--fr-warning)"
                />
                <XCircle
                  v-else
                  class="mt-0.5 h-4 w-4 shrink-0"
                  style="color: var(--fr-danger)"
                />
                <div class="min-w-0">
                  <div class="font-semibold" style="color: var(--fr-ink)">
                    {{ formatChecklistTitle(item.id) }}
                  </div>
                  <div class="mt-0.5 text-[11px] leading-relaxed" style="color: var(--fr-muted)">
                    {{ item.detail }}
                  </div>
                </div>
              </div>
              <div class="flex shrink-0 flex-col items-end gap-1">
                <span
                  class="rounded-full px-2 py-0.5 text-[10px] font-semibold"
                  :style="{
                    background: checklistTone(item.status).bg,
                    color: checklistTone(item.status).fg,
                  }"
                >
                  {{ checklistTone(item.status).label }}
                </span>
                <span v-if="item.value" class="font-mono text-[10px]" style="color: var(--fr-muted)">
                  {{ item.value }}
                </span>
              </div>
            </div>
          </div>
        </div>

        <p class="text-xs" style="color: var(--fr-muted)">{{ t('configReadonlyHint') }}</p>

        <!-- Grouped Config Cards -->
        <div class="grid grid-cols-1 gap-4 md:grid-cols-2">
          <!-- Runtime -->
          <div class="fr-card p-5">
            <h3 class="text-xs font-semibold uppercase tracking-wide" style="color: var(--fr-muted)">
              {{ t('configRuntime') }}
            </h3>
            <dl class="mt-3 space-y-2.5 text-xs">
              <div class="flex items-center justify-between gap-2">
                <dt style="color: var(--fr-muted)">APP_ENV</dt>
                <dd class="font-mono font-medium">{{ configSnap.runtime.env }}</dd>
              </div>
              <div class="flex items-center justify-between gap-2">
                <dt style="color: var(--fr-muted)">PUBLIC_URL</dt>
                <dd class="flex min-w-0 items-center gap-1.5">
                  <span class="truncate font-mono font-medium">{{ configSnap.runtime.public_url || '—' }}</span>
                  <button
                    v-if="configSnap.runtime.public_url"
                    type="button"
                    class="fr-btn-ghost inline-flex h-6 w-6 shrink-0 items-center justify-center rounded"
                    :aria-label="t('copy')"
                    @click="copyValue(configSnap.runtime.public_url)"
                  >
                    <Copy class="h-3 w-3" />
                  </button>
                </dd>
              </div>
              <div class="flex items-center justify-between gap-2">
                <dt style="color: var(--fr-muted)">HTTP_ADDR</dt>
                <dd class="flex items-center gap-1.5">
                  <span class="font-mono font-medium">{{ configSnap.runtime.http_addr }}</span>
                  <button
                    type="button"
                    class="fr-btn-ghost inline-flex h-6 w-6 shrink-0 items-center justify-center rounded"
                    :aria-label="t('copy')"
                    @click="copyValue(configSnap.runtime.http_addr)"
                  >
                    <Copy class="h-3 w-3" />
                  </button>
                </dd>
              </div>
              <div class="flex items-center justify-between gap-2">
                <dt style="color: var(--fr-muted)">REGISTRATION_MODE</dt>
                <dd class="font-medium">{{ registrationModeLabel(configSnap.runtime.registration_mode) }}</dd>
              </div>
              <div class="flex items-center justify-between gap-2">
                <dt style="color: var(--fr-muted)">{{ t('configShowAdminLink') }}</dt>
                <dd class="font-medium">
                  {{ configSnap.runtime.show_admin_link === false ? t('configHidden') : t('configVisible') }}
                </dd>
              </div>
              <div
                v-if="typeof configSnap.runtime.allowed_emails_count === 'number'"
                class="flex items-center justify-between gap-2"
              >
                <dt style="color: var(--fr-muted)">{{ t('configAllowedEmails') }}</dt>
                <dd class="tabular-nums font-mono font-medium">{{ configSnap.runtime.allowed_emails_count }}</dd>
              </div>
              <div
                :class="
                  configSnap.runtime.allowed_email_domains && configSnap.runtime.allowed_email_domains.length > 0
                    ? 'flex flex-col gap-1.5'
                    : 'flex items-center justify-between gap-2'
                "
              >
                <dt style="color: var(--fr-muted)">{{ t('configAllowedDomains') }}</dt>
                <dd
                  v-if="configSnap.runtime.allowed_email_domains && configSnap.runtime.allowed_email_domains.length > 0"
                  class="flex flex-wrap gap-1.5"
                >
                  <span
                    v-for="domain in configSnap.runtime.allowed_email_domains"
                    :key="domain"
                    class="rounded-md px-2 py-0.5 font-mono text-[11px]"
                    style="background: var(--fr-surface-soft); border: 1px solid var(--fr-line); color: var(--fr-ink)"
                  >
                    {{ domain }}
                  </span>
                </dd>
                <dd v-else class="font-mono font-medium" style="color: var(--fr-muted)">{{ t('none') }}</dd>
              </div>
              <div class="flex items-center justify-between gap-2">
                <dt style="color: var(--fr-muted)">SQLite</dt>
                <dd class="text-right font-mono">{{ configSnap.runtime.db_dsn_kind }}</dd>
              </div>
              <div class="flex items-center justify-between gap-2">
                <dt style="color: var(--fr-muted)">Janitor</dt>
                <dd class="tabular-nums font-mono">{{ configSnap.runtime.janitor_interval_m }} min</dd>
              </div>
            </dl>
          </div>

          <!-- Quotas & Limits -->
          <div class="fr-card p-5">
            <h3 class="text-xs font-semibold uppercase tracking-wide" style="color: var(--fr-muted)">
              {{ t('configQuotas') }}
            </h3>
            <dl class="mt-3 space-y-2.5 text-xs">
              <div class="flex justify-between gap-2">
                <dt style="color: var(--fr-muted)">MAX_USER_STORAGE_BYTES</dt>
                <dd class="tabular-nums font-mono font-medium">{{ formatBytes(configSnap.quotas.max_user_storage_bytes) }}</dd>
              </div>
              <div class="flex justify-between gap-2">
                <dt style="color: var(--fr-muted)">MAX_PAYLOAD_BYTES</dt>
                <dd class="tabular-nums font-mono font-medium">{{ formatBytes(configSnap.quotas.max_payload_bytes) }}</dd>
              </div>
              <div class="flex justify-between gap-2">
                <dt style="color: var(--fr-muted)">MAX_SLOTS_PER_USER</dt>
                <dd class="tabular-nums font-mono font-medium">{{ configSnap.quotas.max_slots_per_user }}</dd>
              </div>
              <div class="flex justify-between gap-2">
                <dt style="color: var(--fr-muted)">MAX_SNAPSHOTS_PER_SLOT</dt>
                <dd class="tabular-nums font-mono font-medium">{{ configSnap.quotas.max_snapshots_per_slot }}</dd>
              </div>
              <div class="flex justify-between gap-2">
                <dt style="color: var(--fr-muted)">MAX_SESSIONS_PER_USER</dt>
                <dd class="tabular-nums font-mono font-medium">{{ configSnap.quotas.max_sessions_per_user }}</dd>
              </div>
              <div class="flex justify-between gap-2">
                <dt style="color: var(--fr-muted)">MAX_USERS</dt>
                <dd class="tabular-nums font-mono font-medium">
                  {{ configSnap.quotas.max_users && configSnap.quotas.max_users > 0 ? configSnap.quotas.max_users : t('unlimited') }}
                </dd>
              </div>
              <div class="flex justify-between gap-2">
                <dt style="color: var(--fr-muted)">MAX_TOTAL_STORAGE_BYTES</dt>
                <dd class="tabular-nums font-mono font-medium">
                  {{
                    configSnap.quotas.max_total_storage_bytes && configSnap.quotas.max_total_storage_bytes > 0
                      ? formatBytes(configSnap.quotas.max_total_storage_bytes)
                      : t('unlimited')
                  }}
                </dd>
              </div>
            </dl>
          </div>

          <!-- Rate Limits -->
          <div class="fr-card p-5">
            <h3 class="text-xs font-semibold uppercase tracking-wide" style="color: var(--fr-muted)">
              {{ t('configRateLimits') }}
            </h3>
            <dl class="mt-3 space-y-2.5 text-xs">
              <div class="flex justify-between gap-2">
                <dt style="color: var(--fr-muted)">Auth IP RPM</dt>
                <dd class="tabular-nums font-mono font-medium">{{ configSnap.rate_limits.auth_ip_rpm }}/min</dd>
              </div>
              <div class="flex justify-between gap-2">
                <dt style="color: var(--fr-muted)">Sync User RPM</dt>
                <dd class="tabular-nums font-mono font-medium">{{ configSnap.rate_limits.sync_user_rpm }}/min</dd>
              </div>
              <div class="flex justify-between gap-2">
                <dt style="color: var(--fr-muted)">OTP Verify RPM</dt>
                <dd class="tabular-nums font-mono font-medium">{{ configSnap.rate_limits.otp_verify_email_rpm }}/min</dd>
              </div>
              <div class="flex justify-between gap-2">
                <dt style="color: var(--fr-muted)">OTP Cooldown</dt>
                <dd class="tabular-nums font-mono font-medium">{{ configSnap.rate_limits.otp_email_cooldown_s }}s</dd>
              </div>
              <div class="flex justify-between gap-2">
                <dt style="color: var(--fr-muted)">OTP Max / Hour</dt>
                <dd class="tabular-nums font-mono font-medium">{{ configSnap.rate_limits.otp_email_max_hour }}/hr</dd>
              </div>
              <div
                v-if="typeof configSnap.rate_limits.global_otp_max_hour === 'number'"
                class="flex justify-between gap-2"
              >
                <dt style="color: var(--fr-muted)">Global OTP / Hour</dt>
                <dd class="tabular-nums font-mono font-medium">{{ configSnap.rate_limits.global_otp_max_hour }}/hr</dd>
              </div>
            </dl>
          </div>

          <!-- Secrets & Network Boundary -->
          <div class="fr-card p-5">
            <h3 class="text-xs font-semibold uppercase tracking-wide" style="color: var(--fr-muted)">
              {{ t('configSecrets') }}
            </h3>
            <dl class="mt-3 space-y-2.5 text-xs">
              <div class="flex justify-between gap-2">
                <dt style="color: var(--fr-muted)">JWT_SECRET</dt>
                <dd
                  class="font-medium"
                  :style="configSnap.secrets.jwt_secret_is_dev ? 'color: var(--fr-warning)' : 'color: var(--fr-success)'"
                >
                  {{ configSnap.secrets.jwt_secret_is_dev ? t('secretDevDefault') : t('secretConfigured') }}
                </dd>
              </div>
              <div class="flex justify-between gap-2">
                <dt style="color: var(--fr-muted)">OTP_PEPPER</dt>
                <dd
                  class="font-medium"
                  :style="configSnap.secrets.otp_pepper_is_dev ? 'color: var(--fr-warning)' : 'color: var(--fr-success)'"
                >
                  {{ configSnap.secrets.otp_pepper_is_dev ? t('secretDevDefault') : t('secretConfigured') }}
                </dd>
              </div>
              <div class="flex justify-between gap-2">
                <dt style="color: var(--fr-muted)">ADMIN_TOKEN</dt>
                <dd class="font-medium" style="color: var(--fr-success)">{{ t('secretConfigured') }}</dd>
              </div>
              <div
                :class="
                  configSnap.network.cors_origins && configSnap.network.cors_origins.length > 0
                    ? 'flex flex-col gap-1.5'
                    : 'flex items-center justify-between gap-2'
                "
              >
                <dt style="color: var(--fr-muted)">CORS Origins</dt>
                <dd
                  v-if="configSnap.network.cors_origins && configSnap.network.cors_origins.length > 0"
                  class="flex flex-wrap gap-1.5"
                >
                  <button
                    v-for="origin in configSnap.network.cors_origins"
                    :key="origin"
                    type="button"
                    class="inline-flex max-w-full items-center gap-1 rounded-md px-2 py-0.5 font-mono text-[11px]"
                    style="background: var(--fr-surface-soft); border: 1px solid var(--fr-line); color: var(--fr-ink)"
                    @click="copyValue(origin)"
                  >
                    <span class="truncate">{{ origin }}</span>
                    <Copy class="h-2.5 w-2.5 shrink-0 opacity-60" />
                  </button>
                </dd>
                <dd v-else class="font-mono font-medium" style="color: var(--fr-muted)">{{ t('none') }}</dd>
              </div>
              <div
                :class="
                  configSnap.network.trusted_proxies && configSnap.network.trusted_proxies.length > 0
                    ? 'flex flex-col gap-1.5'
                    : 'flex items-center justify-between gap-2'
                "
              >
                <dt style="color: var(--fr-muted)">{{ t('configTrustedProxies') }}</dt>
                <dd
                  v-if="configSnap.network.trusted_proxies && configSnap.network.trusted_proxies.length > 0"
                  class="flex flex-wrap gap-1.5"
                >
                  <span
                    v-for="cidr in configSnap.network.trusted_proxies"
                    :key="cidr"
                    class="rounded-md px-2 py-0.5 font-mono text-[11px]"
                    style="background: var(--fr-surface-soft); border: 1px solid var(--fr-line); color: var(--fr-ink)"
                  >
                    {{ cidr }}
                  </span>
                </dd>
                <dd v-else class="font-mono font-medium" style="color: var(--fr-muted)">{{ t('postureDirect') }}</dd>
              </div>
            </dl>
          </div>
        </div>
      </template>
    </section>

    <!-- ==================== TAB 3: MAILER TEST ==================== -->
    <section v-if="activeTab === 'mailer'" class="grid grid-cols-1 gap-5 lg:grid-cols-12">
      <div class="fr-card p-6 lg:col-span-7">
        <h2 class="text-sm font-semibold" style="color: var(--fr-ink)">{{ t('mailerTestTitle') }}</h2>
        <p class="mt-1 text-xs leading-relaxed" style="color: var(--fr-muted)">
          {{ t('mailerTestDesc') }}
        </p>

        <div
          v-if="configSnap"
          class="fr-card-soft mt-4 grid grid-cols-1 gap-3 px-4 py-3 text-xs sm:grid-cols-3"
        >
          <div>
            <div class="text-[11px]" style="color: var(--fr-muted)">{{ t('mailerModeLabel') }}</div>
            <div class="mt-0.5 font-mono font-semibold uppercase" style="color: var(--fr-ink)">
              {{ configSnap.mailer.mode }}
            </div>
          </div>
          <div class="min-w-0 sm:col-span-2">
            <div class="text-[11px]" style="color: var(--fr-muted)">{{ t('mailerFromLabel') }}</div>
            <div class="mt-0.5 truncate font-mono" style="color: var(--fr-ink)">
              {{ configSnap.mailer.from || '—' }}
            </div>
          </div>
        </div>

        <div
          v-if="configSnap && isNonProdMailer"
          class="mt-3 flex items-start gap-2 rounded-xl px-3.5 py-2.5 text-xs leading-relaxed"
          style="background: var(--fr-warning-soft); color: var(--fr-warning)"
        >
          <Info class="mt-0.5 h-4 w-4 shrink-0" />
          <span>{{ t('mailerConsoleNote', { mode: configSnap.mailer.mode }) }}</span>
        </div>

        <form novalidate class="mt-4 space-y-2.5" @submit.prevent="handleSendTestEmail">
          <label for="mailer-test-email" class="block text-xs font-medium" style="color: var(--fr-ink-secondary)">
            {{ t('mailerToLabel') }}
          </label>
          <div class="flex flex-col gap-2.5 sm:flex-row">
            <input
              id="mailer-test-email"
              v-model="testEmail"
              type="email"
              required
              class="fr-input h-10 flex-1 px-3.5 text-sm"
              :placeholder="t('mailerToPlaceholder')"
              @input="emailValidationError = ''"
            />
            <button
              type="submit"
              :disabled="sendingMail || !testEmail.trim()"
              class="fr-btn-primary inline-flex h-10 shrink-0 items-center justify-center gap-1.5 rounded-xl px-5 text-xs font-medium"
            >
              <Send class="h-3.5 w-3.5" />
              <span>{{ sendingMail ? t('mailerSending') : t('mailerSendBtn') }}</span>
            </button>
          </div>
          <p v-if="emailValidationError" class="text-xs" style="color: var(--fr-danger)" role="alert">
            {{ emailValidationError }}
          </p>
        </form>

        <!-- Diagnostic Result Card -->
        <div
          v-if="mailResult"
          class="mt-5 rounded-xl p-4 text-xs"
          :style="
            mailResult.ok
              ? 'background: var(--fr-success-soft); color: var(--fr-success); border: 1px solid color-mix(in srgb, var(--fr-success) 25%, transparent)'
              : 'background: var(--fr-danger-soft); color: var(--fr-danger); border: 1px solid color-mix(in srgb, var(--fr-danger) 25%, transparent)'
          "
          role="status"
        >
          <div class="flex flex-wrap items-center justify-between gap-2">
            <div class="flex items-center gap-2 font-semibold">
              <CheckCircle2 v-if="mailResult.ok" class="h-4 w-4 shrink-0" />
              <AlertCircle v-else class="h-4 w-4 shrink-0" />
              <span>{{ mailResult.text }}</span>
            </div>
            <span
              v-if="typeof mailResult.latencyMs === 'number'"
              class="tabular-nums inline-flex items-center gap-1 rounded-full px-2 py-0.5 font-mono text-[11px] font-semibold"
              style="background: var(--fr-surface); color: var(--fr-ink)"
            >
              <Clock class="h-3 w-3" />
              {{ t('mailerLatency', { ms: mailResult.latencyMs }) }}
            </span>
          </div>

          <div
            v-if="mailResult.diagnostics"
            class="mt-3 rounded-lg p-3"
            style="background: var(--fr-surface); color: var(--fr-ink); border: 1px solid var(--fr-line)"
          >
            <div class="text-[11px] font-semibold uppercase tracking-wide" style="color: var(--fr-muted)">
              {{ t('mailerDiagTitle') }}
            </div>
            <dl class="mt-2 grid grid-cols-2 gap-x-4 gap-y-1.5 font-mono text-[11px]">
              <div>
                <span style="color: var(--fr-muted)">mode: </span>
                <span>{{ mailResult.diagnostics.mode }}</span>
              </div>
              <div>
                <span style="color: var(--fr-muted)">tls: </span>
                <span>{{ mailResult.diagnostics.tls_mode || '—' }}</span>
              </div>
              <div v-if="mailResult.diagnostics.smtp_host">
                <span style="color: var(--fr-muted)">host: </span>
                <span>{{ mailResult.diagnostics.smtp_host }}:{{ mailResult.diagnostics.smtp_port }}</span>
              </div>
              <div>
                <span style="color: var(--fr-muted)">auth: </span>
                <span>{{ mailResult.diagnostics.auth_configured ? t('secretConfigured') : t('secretNotSet') }}</span>
              </div>
            </dl>
          </div>
        </div>
      </div>

      <!-- Troubleshooting Tips Card -->
      <div class="fr-card p-6 lg:col-span-5">
        <div class="flex items-center gap-2">
          <Info class="h-4 w-4" style="color: var(--fr-brand)" />
          <h3 class="text-sm font-semibold" style="color: var(--fr-ink)">
            {{ t('mailerTipsTitle') }}
          </h3>
        </div>
        <ul class="mt-3 space-y-2.5 text-xs leading-relaxed" style="color: var(--fr-muted)">
          <li class="flex items-start gap-2">
            <span class="mt-1.5 h-1.5 w-1.5 shrink-0 rounded-full" style="background: var(--fr-brand)" />
            <span>{{ t('mailerTip1') }}</span>
          </li>
          <li class="flex items-start gap-2">
            <span class="mt-1.5 h-1.5 w-1.5 shrink-0 rounded-full" style="background: var(--fr-brand)" />
            <span>{{ t('mailerTip2') }}</span>
          </li>
          <li class="flex items-start gap-2">
            <span class="mt-1.5 h-1.5 w-1.5 shrink-0 rounded-full" style="background: var(--fr-brand)" />
            <span>{{ t('mailerTip3') }}</span>
          </li>
        </ul>
      </div>
    </section>
  </div>
</template>
