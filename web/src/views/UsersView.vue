<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue';
import { useRoute, useRouter } from 'vue-router';
import ConfirmModal from '@/components/ConfirmModal.vue';
import EmptyState from '@/components/EmptyState.vue';
import ErrorBanner from '@/components/ErrorBanner.vue';
import FrIcon from '@/components/FrIcon.vue';
import PaginationBar from '@/components/PaginationBar.vue';
import SkeletonBlock from '@/components/SkeletonBlock.vue';
import {
  api,
  isAbortError,
  isUnauthorizedError,
  type AdminUserDetail,
  type AdminUserSummary,
  type UserFilter,
  type UserSort,
} from '@/lib/api';
import {
  copyTextToClipboard,
  formatBytes,
  formatRelativeTime,
  formatTime,
  usagePercent,
} from '@/lib/format';
import { useI18n } from '@/lib/i18n';
import { usePrivacyMask } from '@/lib/privacy';
import { useKeyboardShortcuts } from '@/lib/shortcuts';
import { useToast } from '@/lib/toast';

const { t, locale, formatAuditAction } = useI18n();
const { privacyMask, maskEmail, maskId, maskText } = usePrivacyMask();
const toast = useToast();
const route = useRoute();
const router = useRouter();

type QuotaUnit = 'KB' | 'MB';
type ConfirmKind = 'suspend' | 'unsuspend' | 'reset' | 'delete';

const users = ref<AdminUserSummary[]>([]);
const total = ref(0);
const page = ref(1);
const limit = ref(15);
const defaultQuota = ref(500 * 1024);
const search = ref('');
const searchInputRef = ref<HTMLInputElement | null>(null);
const activeFilter = ref<UserFilter>('');
const activeSort = ref<UserSort>('storage_desc');
const loading = ref(true);
const listError = ref('');

// Drawer state
const drawerOpen = ref(false);
const selectedUser = ref<AdminUserDetail | null>(null);
const drawerLoading = ref(false);
const drawerError = ref('');
const drawerRevealEmail = ref(false);
const expandedSlot = ref<string | null>(null);

// Unit-aware quota input (never shows ugly 0.4883 MB)
const quotaValueInput = ref('500');
const quotaUnit = ref<QuotaUnit>('KB');
const quotaError = ref('');
const savingQuota = ref(false);
const revoking = ref(false);
const revokingSessionId = ref<string | null>(null);
const snapshotsExpanded = ref(false);

// Confirmation modal state
const confirmAction = ref<ConfirmKind | null>(null);
const confirmBusy = ref(false);
const confirmError = ref('');

// Request sequencing & abort controllers
let listReqSeq = 0;
let listAbort: AbortController | null = null;
let inspectReqSeq = 0;
let inspectAbort: AbortController | null = null;
let searchTimer: number | undefined;

const filterOptions = computed<Array<{ value: UserFilter; label: string }>>(() => [
  { value: '', label: t('filterAll') },
  { value: 'active', label: t('filterActive') },
  { value: 'suspended', label: t('filterSuspended') },
  { value: 'near_quota', label: t('filterNearQuota') },
  { value: 'uninit', label: t('filterUninit') },
]);

const sortOptions = computed<Array<{ value: UserSort; label: string }>>(() => [
  { value: 'storage_desc', label: t('sortStorageDesc') },
  { value: 'storage_asc', label: t('sortStorageAsc') },
  { value: 'last_active_desc', label: t('sortLastActiveDesc') },
  { value: 'created_desc', label: t('sortCreatedDesc') },
  { value: 'snapshots_desc', label: t('sortSnapshotsDesc') },
]);

const quotaPresets: Array<{ label: string; bytes: number; value: string; unit: QuotaUnit }> = [
  { label: '500 KB', bytes: 500 * 1024, value: '500', unit: 'KB' },
  { label: '1 MB', bytes: 1024 * 1024, value: '1', unit: 'MB' },
  { label: '2 MB', bytes: 2 * 1024 * 1024, value: '2', unit: 'MB' },
  { label: '5 MB', bytes: 5 * 1024 * 1024, value: '5', unit: 'MB' },
  { label: '10 MB', bytes: 10 * 1024 * 1024, value: '10', unit: 'MB' },
  { label: '25 MB', bytes: 25 * 1024 * 1024, value: '25', unit: 'MB' },
];

function syncQuotaInputsFromBytes(bytes: number) {
  const mb = bytes / (1024 * 1024);
  if (bytes >= 1024 * 1024 && Number.isInteger(mb)) {
    quotaUnit.value = 'MB';
    quotaValueInput.value = String(mb);
  } else if (bytes >= 1024 * 1024 && Math.abs(mb * 10 - Math.round(mb * 10)) < 1e-6) {
    quotaUnit.value = 'MB';
    quotaValueInput.value = String(Number(mb.toFixed(1)));
  } else {
    quotaUnit.value = 'KB';
    quotaValueInput.value = String(Math.round(bytes / 1024));
  }
}

function switchQuotaUnit(nextUnit: QuotaUnit) {
  if (quotaUnit.value === nextUnit) return;
  const parsed = Number.parseFloat(quotaValueInput.value);
  if (Number.isFinite(parsed) && parsed > 0) {
    if (nextUnit === 'MB') {
      const converted = parsed / 1024;
      quotaValueInput.value = String(Number(converted.toFixed(converted >= 1 ? 1 : 2)));
    } else {
      quotaValueInput.value = String(Math.round(parsed * 1024));
    }
  }
  quotaUnit.value = nextUnit;
  quotaError.value = '';
}

function isUserSuspended(u: Pick<AdminUserSummary, 'status' | 'disabled_at'>): boolean {
  return u.status === 'suspended' || Boolean(u.disabled_at);
}

const selectedSuspended = computed(() =>
  selectedUser.value ? isUserSuspended(selectedUser.value.user) : false,
);

const drawerEffectiveMasked = computed(() => privacyMask.value && !drawerRevealEmail.value);

const confirmModalConfig = computed(() => {
  const email = selectedUser.value?.user.email ?? '';
  switch (confirmAction.value) {
    case 'suspend':
      return {
        title: t('suspendModalTitle'),
        description: t('suspendModalDesc'),
        confirmLabel: t('suspendModalConfirm'),
        tone: 'danger' as const,
        requireTypedText: undefined,
      };
    case 'unsuspend':
      return {
        title: t('unsuspendModalTitle'),
        description: t('unsuspendModalDesc'),
        confirmLabel: t('unsuspendModalConfirm'),
        tone: 'warning' as const,
        requireTypedText: undefined,
      };
    case 'reset':
      return {
        title: t('resetModalTitle'),
        description: t('resetModalPrompt', { email }),
        confirmLabel: t('resetModalConfirm'),
        tone: 'warning' as const,
        requireTypedText: email,
      };
    case 'delete':
      return {
        title: t('deleteModalTitle'),
        description: t('deleteModalPrompt', { email }),
        confirmLabel: t('deleteModalConfirm'),
        tone: 'danger' as const,
        requireTypedText: email,
      };
    default:
      return null;
  }
});

watch(search, (val) => {
  window.clearTimeout(searchTimer);
  if (!val) {
    page.value = 1;
    void loadUsers();
    return;
  }
  searchTimer = window.setTimeout(() => {
    page.value = 1;
    void loadUsers();
  }, 240);
});

watch(activeSort, () => {
  page.value = 1;
  void loadUsers();
});

function selectFilter(next: UserFilter) {
  if (activeFilter.value === next) return;
  activeFilter.value = next;
  page.value = 1;
  void loadUsers();
}

function handlePageChange(nextPage: number) {
  page.value = nextPage;
  void loadUsers();
}

function handleLimitChange(nextLimit: number) {
  limit.value = nextLimit;
  page.value = 1;
  void loadUsers();
}

function resetFilters() {
  search.value = '';
  activeFilter.value = '';
  activeSort.value = 'storage_desc';
  page.value = 1;
  void loadUsers();
}

function userUsagePct(u: AdminUserSummary): number {
  if (typeof u.quota_utilization_pct === 'number' && Number.isFinite(u.quota_utilization_pct)) {
    return Math.min(100, Math.round(u.quota_utilization_pct));
  }
  return usagePercent(u.total_bytes, u.effective_quota_bytes);
}

function quotaColor(pct: number): string {
  if (pct >= 90) return 'var(--fr-danger)';
  if (pct >= 75) return 'var(--fr-warning)';
  return 'var(--fr-brand)';
}

function auditBadgeStyle(status: string): string {
  if (status === 'ok') return 'background: var(--fr-success-soft); color: var(--fr-success)';
  if (status === 'warn' || status === 'rate_limited') return 'background: var(--fr-warning-soft); color: var(--fr-warning)';
  return 'background: var(--fr-danger-soft); color: var(--fr-danger)';
}

async function copyId(id: string) {
  const ok = await copyTextToClipboard(id);
  if (ok) toast.success(t('copiedValue'));
}

async function loadUsers() {
  const seq = ++listReqSeq;
  listAbort?.abort();
  const ctrl = new AbortController();
  listAbort = ctrl;

  loading.value = true;
  listError.value = '';
  try {
    const res = await api.listUsers(
      {
        q: search.value.trim(),
        filter: activeFilter.value || undefined,
        sort: activeSort.value,
        page: page.value,
        limit: limit.value,
      },
      ctrl.signal,
    );
    if (seq !== listReqSeq) return;
    users.value = res.users;
    total.value = res.total;
    defaultQuota.value = res.default_quota;
  } catch (err) {
    if (seq !== listReqSeq || isAbortError(err) || isUnauthorizedError(err)) return;
    listError.value = err instanceof Error && err.message ? err.message : t('errNetwork');
  } finally {
    if (seq === listReqSeq) {
      loading.value = false;
    }
  }
}

async function inspectUser(userId: string, preserveExpanded = false) {
  const seq = ++inspectReqSeq;
  inspectAbort?.abort();
  const ctrl = new AbortController();
  inspectAbort = ctrl;

  const switchingUser = selectedUser.value?.user.id !== userId;
  drawerOpen.value = true;
  drawerLoading.value = true;
  drawerError.value = '';
  quotaError.value = '';
  if (switchingUser) {
    selectedUser.value = null;
    drawerRevealEmail.value = false;
    expandedSlot.value = null;
    if (!preserveExpanded) {
      snapshotsExpanded.value = false;
    }
  }

  try {
    const detail = await api.getUserDetail(userId, ctrl.signal);
    if (seq !== inspectReqSeq || !drawerOpen.value) return;
    selectedUser.value = detail;
    syncQuotaInputsFromBytes(detail.user.effective_quota_bytes);
    if (!preserveExpanded && switchingUser) {
      snapshotsExpanded.value = detail.snapshots.length > 0 && detail.snapshots.length <= 5;
    }
  } catch (err) {
    if (seq !== inspectReqSeq || isAbortError(err) || isUnauthorizedError(err)) return;
    drawerError.value = err instanceof Error && err.message ? err.message : t('errNetwork');
  } finally {
    if (seq === inspectReqSeq) {
      drawerLoading.value = false;
    }
  }
}

function closeConfirmModal() {
  confirmAction.value = null;
  confirmError.value = '';
}

function closeDrawer() {
  inspectReqSeq++;
  inspectAbort?.abort();
  inspectAbort = null;
  drawerOpen.value = false;
  drawerLoading.value = false;
  selectedUser.value = null;
  drawerRevealEmail.value = false;
  expandedSlot.value = null;
  drawerError.value = '';
  quotaError.value = '';
  snapshotsExpanded.value = false;
  closeConfirmModal();

  if (route.query.inspect !== undefined) {
    const nextQuery = { ...route.query };
    delete nextQuery.inspect;
    void router.replace({ query: nextQuery });
  }
}

async function saveQuota(quotaBytes: number | null) {
  if (!selectedUser.value || savingQuota.value) return;
  savingQuota.value = true;
  drawerError.value = '';
  quotaError.value = '';
  const targetId = selectedUser.value.user.id;
  try {
    await api.updateUserQuota(targetId, quotaBytes);
    await Promise.all([inspectUser(targetId, true), loadUsers()]);
    toast.success(t('drawerQuotaSaved'));
  } catch (err) {
    if (isUnauthorizedError(err)) return;
    drawerError.value = err instanceof Error && err.message ? err.message : t('errNetwork');
  } finally {
    savingQuota.value = false;
  }
}

function applyPreset(preset: { bytes: number; value: string; unit: QuotaUnit }) {
  quotaValueInput.value = preset.value;
  quotaUnit.value = preset.unit;
  void saveQuota(preset.bytes);
}

function submitCustomQuota() {
  quotaError.value = '';
  const parsed = Number.parseFloat(quotaValueInput.value);
  if (!Number.isFinite(parsed) || parsed <= 0) {
    quotaError.value = t('drawerQuotaRangeErr');
    return;
  }
  const bytes = Math.round(parsed * (quotaUnit.value === 'MB' ? 1024 * 1024 : 1024));
  if (bytes < 64 * 1024 || bytes > 1024 * 1024 * 1024) {
    quotaError.value = t('drawerQuotaRangeErr');
    return;
  }
  void saveQuota(bytes);
}

async function revokeSingleSession(sessionId: string) {
  if (!selectedUser.value || revoking.value || revokingSessionId.value) return;
  revokingSessionId.value = sessionId;
  drawerError.value = '';
  const targetId = selectedUser.value.user.id;
  try {
    await api.revokeUserSession(targetId, sessionId);
    await Promise.all([inspectUser(targetId, true), loadUsers()]);
    toast.success(t('drawerSessionRevokedToast'));
  } catch (err) {
    if (isUnauthorizedError(err)) return;
    drawerError.value = err instanceof Error && err.message ? err.message : t('errNetwork');
  } finally {
    revokingSessionId.value = null;
  }
}

async function revokeSessions() {
  if (!selectedUser.value || revoking.value) return;
  revoking.value = true;
  drawerError.value = '';
  const targetId = selectedUser.value.user.id;
  try {
    await api.revokeUserSessions(targetId);
    await Promise.all([inspectUser(targetId, true), loadUsers()]);
    toast.success(t('drawerRevokedToast'));
  } catch (err) {
    if (isUnauthorizedError(err)) return;
    drawerError.value = err instanceof Error && err.message ? err.message : t('errNetwork');
  } finally {
    revoking.value = false;
  }
}

function openConfirmModal(action: ConfirmKind) {
  confirmAction.value = action;
  confirmError.value = '';
}

async function executeConfirmedAction(reason: string) {
  if (!selectedUser.value || !confirmAction.value || confirmBusy.value) return;
  confirmBusy.value = true;
  confirmError.value = '';
  const targetId = selectedUser.value.user.id;
  const email = selectedUser.value.user.email;
  try {
    if (confirmAction.value === 'suspend') {
      await api.updateUserStatus(targetId, 'suspended', reason);
      closeConfirmModal();
      await Promise.all([inspectUser(targetId, true), loadUsers()]);
      toast.success(t('drawerSuspendedToast'));
    } else if (confirmAction.value === 'unsuspend') {
      await api.updateUserStatus(targetId, 'active', reason);
      closeConfirmModal();
      await Promise.all([inspectUser(targetId, true), loadUsers()]);
      toast.success(t('drawerEnabledToast'));
    } else if (confirmAction.value === 'reset') {
      await api.resetUserVault(targetId, email, reason);
      closeConfirmModal();
      await Promise.all([inspectUser(targetId, false), loadUsers()]);
      toast.success(t('resetVaultToast'));
    } else {
      await api.deleteUser(targetId, reason);
      closeDrawer();
      await loadUsers();
      toast.success(t('deletedToast'));
    }
  } catch (err) {
    if (isUnauthorizedError(err)) return;
    confirmError.value = err instanceof Error && err.message ? err.message : t('errNetwork');
  } finally {
    confirmBusy.value = false;
  }
}

useKeyboardShortcuts({
  onSearch: () => searchInputRef.value?.focus(),
  onRefresh: () => void loadUsers(),
  onEscape: () => {
    if (confirmAction.value) {
      closeConfirmModal();
    } else if (drawerOpen.value) {
      closeDrawer();
    }
  },
});

onMounted(async () => {
  await loadUsers();
  const inspectId = typeof route.query.inspect === 'string' ? route.query.inspect : '';
  if (inspectId) {
    await inspectUser(inspectId);
  }
});

onUnmounted(() => {
  window.clearTimeout(searchTimer);
  listAbort?.abort();
  inspectAbort?.abort();
});
</script>

<template>
  <div class="space-y-4">
    <ErrorBanner
      v-if="listError"
      :message="t('errLoadFailed', { msg: listError })"
      :retrying="loading"
      @retry="loadUsers"
    />

    <!-- Search, Sort & Filter Toolbar -->
    <div class="fr-card p-4">
      <div class="flex flex-col gap-3 lg:flex-row lg:items-center lg:justify-between">
        <div class="flex flex-1 flex-col gap-2 sm:flex-row sm:items-center">
          <div class="relative flex-1 sm:max-w-sm">
            <FrIcon name="search" :size="15" class="pointer-events-none absolute top-1/2 left-3 -translate-y-1/2" style="color: var(--fr-muted)" />
            <input
              ref="searchInputRef"
              v-model="search"
              type="text"
              class="fr-input h-9 w-full pr-8 pl-9 text-xs"
              :placeholder="t('usersSearchPlaceholder')"
            />
            <button
              v-if="search"
              type="button"
              class="fr-btn-ghost absolute top-1/2 right-1.5 inline-flex h-6 w-6 -translate-y-1/2 items-center justify-center"
              :aria-label="t('clearSearch')"
              @click="search = ''"
            >
              <FrIcon name="close" :size="13" />
            </button>
          </div>

          <div class="relative flex items-center">
            <FrIcon name="arrow-up-down" :size="13" class="pointer-events-none absolute left-2.5" style="color: var(--fr-muted)" />
            <select
              v-model="activeSort"
              class="fr-input h-9 w-full pr-3 pl-8 text-xs font-medium sm:w-auto"
              :aria-label="t('sortLabel')"
            >
              <option v-for="opt in sortOptions" :key="opt.value" :value="opt.value">
                {{ opt.label }}
              </option>
            </select>
          </div>
        </div>

        <div class="flex items-center justify-between gap-2.5 lg:justify-end">
          <span class="tabular-nums text-xs" style="color: var(--fr-muted)">
            {{ t('usersCount', { n: total }) }}
          </span>
          <button
            type="button"
            class="fr-btn-secondary inline-flex h-8 items-center gap-1.5 px-3 text-xs font-medium"
            :disabled="loading"
            @click="loadUsers"
          >
            <FrIcon name="refresh" :size="13" :class="{ 'fr-spin': loading }" />
            <span>{{ t('refresh') }}</span>
          </button>
        </div>
      </div>

      <div class="mt-3 flex flex-wrap items-center gap-1.5" role="group" aria-label="Filter accounts">
        <button
          v-for="opt in filterOptions"
          :key="opt.value"
          type="button"
          class="h-7 rounded-lg px-2.5 text-xs font-medium"
          :style="
            activeFilter === opt.value
              ? 'background: var(--fr-brand-soft); color: var(--fr-brand-on-soft); border: 1px solid var(--fr-brand-border)'
              : 'background: var(--fr-surface-soft); color: var(--fr-muted); border: 1px solid var(--fr-line)'
          "
          @click="selectFilter(opt.value)"
        >
          {{ opt.label }}
        </button>
      </div>
    </div>

    <!-- Users Data Table / Mobile Cards -->
    <div class="fr-card overflow-hidden">
      <div v-if="loading && users.length === 0" class="space-y-3 p-5">
        <SkeletonBlock v-for="i in 5" :key="i" height="2.5rem" />
      </div>

      <EmptyState
        v-else-if="users.length === 0"
        icon-name="users"
        :title="t('usersEmptyTitle')"
        :description="t('usersEmptyDesc')"
      >
        <template v-if="search || activeFilter" #action>
          <button
            type="button"
            class="fr-btn-secondary h-8 px-3 text-xs font-medium"
            @click="resetFilters"
          >
            {{ t('resetFilters') }}
          </button>
        </template>
      </EmptyState>

      <template v-else>
        <!-- Desktop Table -->
        <div class="hidden overflow-x-auto md:block">
          <table class="w-full border-collapse text-left text-[13px]">
            <thead>
              <tr class="border-b text-xs" style="background: var(--fr-surface-soft); border-color: var(--fr-line); color: var(--fr-muted)">
                <th class="px-4 py-2.5 font-medium">{{ t('colAccount') }}</th>
                <th class="px-4 py-2.5 font-medium">{{ t('colVault') }}</th>
                <th class="px-4 py-2.5 font-medium">{{ t('colStorage') }}</th>
                <th class="px-4 py-2.5 font-medium">{{ t('colSnapshots') }}</th>
                <th class="px-4 py-2.5 font-medium">{{ t('colSessions') }}</th>
                <th class="px-4 py-2.5 font-medium">{{ t('colLastActive') }}</th>
                <th class="px-4 py-2.5 text-right font-medium">{{ t('colActions') }}</th>
              </tr>
            </thead>
            <tbody class="fr-divide">
              <tr
                v-for="u in users"
                :key="u.id"
                class="fr-row-hover cursor-pointer"
                @click="inspectUser(u.id)"
              >
                <td class="px-4 py-3">
                  <div class="flex flex-wrap items-center gap-1.5">
                    <span class="font-medium" style="color: var(--fr-ink)">{{ maskEmail(u.email) }}</span>
                    <span
                      v-if="isUserSuspended(u)"
                      class="rounded px-1.5 py-0.5 text-[11px] font-medium"
                      style="background: var(--fr-danger-soft); color: var(--fr-danger)"
                    >
                      {{ t('statusSuspended') }}
                    </span>
                  </div>
                  <div class="mt-0.5 font-mono text-[11px]" style="color: var(--fr-muted)">
                    {{ maskId(u.id) }}
                  </div>
                </td>
                <td class="px-4 py-3">
                  <span
                    v-if="u.vault_initialized"
                    class="inline-flex items-center gap-1 rounded-full px-2 py-0.5 text-xs font-medium"
                    style="background: var(--fr-success-soft); color: var(--fr-success)"
                  >
                    <FrIcon name="lock" :size="11" /> {{ t('vaultReady') }} v{{ u.vault_version }}
                  </span>
                  <span
                    v-else
                    class="inline-flex items-center rounded-full px-2 py-0.5 text-xs"
                    style="background: var(--fr-surface-soft); color: var(--fr-muted)"
                  >
                    {{ t('vaultEmpty') }}
                  </span>
                </td>
                <td class="px-4 py-3">
                  <div class="w-44">
                    <div class="flex items-center justify-between gap-1 text-xs">
                      <span class="tabular-nums font-medium" style="color: var(--fr-ink)">
                        {{ formatBytes(u.total_bytes) }}
                      </span>
                      <span class="tabular-nums text-[11px]" style="color: var(--fr-muted)">
                        {{ userUsagePct(u) }}% · {{ formatBytes(u.effective_quota_bytes) }}
                        <span
                          v-if="u.custom_quota_bytes"
                          class="ml-1 rounded px-1 py-0.5 text-[11px]"
                          style="background: var(--fr-brand-soft); color: var(--fr-brand-on-soft)"
                        >
                          {{ t('quotaCustom') }}
                        </span>
                      </span>
                    </div>
                    <div class="mt-1.5 h-1.5 w-full overflow-hidden rounded-full" style="background: var(--fr-line)">
                      <div
                        class="h-full rounded-full"
                        :style="{
                          width: `${Math.max(u.total_bytes > 0 ? 3 : 0, userUsagePct(u))}%`,
                          background: quotaColor(userUsagePct(u)),
                        }"
                      />
                    </div>
                  </div>
                </td>
                <td class="tabular-nums px-4 py-3 font-mono text-xs" style="color: var(--fr-muted)">
                  <span style="color: var(--fr-ink)">{{ u.snapshot_count }}</span> / {{ u.slot_count }}
                </td>
                <td class="tabular-nums px-4 py-3 text-xs font-medium" style="color: var(--fr-ink)">
                  {{ u.active_sessions }}
                </td>
                <td class="tabular-nums px-4 py-3 text-xs" style="color: var(--fr-muted)">
                  {{ formatRelativeTime(u.last_active_at || u.last_sync_at, locale, t('never')) }}
                </td>
                <td class="px-4 py-3 text-right" @click.stop>
                  <button
                    type="button"
                    class="fr-btn-secondary inline-flex h-7 items-center gap-1 px-2.5 text-xs font-medium"
                    @click="inspectUser(u.id)"
                  >
                    <span>{{ t('inspect') }}</span>
                    <FrIcon name="chevron-right" :size="12" />
                  </button>
                </td>
              </tr>
            </tbody>
          </table>
        </div>

        <!-- Mobile Cards -->
        <div class="fr-divide md:hidden">
          <button
            v-for="u in users"
            :key="u.id"
            type="button"
            class="fr-row-hover block w-full p-4 text-left"
            @click="inspectUser(u.id)"
          >
            <div class="flex items-start justify-between gap-2">
              <div class="min-w-0">
                <div class="truncate text-sm font-medium" style="color: var(--fr-ink)">{{ maskEmail(u.email) }}</div>
                <div class="mt-0.5 font-mono text-[11px]" style="color: var(--fr-muted)">{{ maskId(u.id) }}</div>
              </div>
              <span
                v-if="isUserSuspended(u)"
                class="shrink-0 rounded px-1.5 py-0.5 text-[11px] font-medium"
                style="background: var(--fr-danger-soft); color: var(--fr-danger)"
              >
                {{ t('statusSuspended') }}
              </span>
              <span
                v-else-if="u.vault_initialized"
                class="shrink-0 rounded-full px-2 py-0.5 text-[11px] font-medium"
                style="background: var(--fr-success-soft); color: var(--fr-success)"
              >
                v{{ u.vault_version }}
              </span>
            </div>
            <div class="mt-2.5">
              <div class="tabular-nums flex items-center justify-between text-xs">
                <span style="color: var(--fr-ink)">{{ formatBytes(u.total_bytes) }} / {{ formatBytes(u.effective_quota_bytes) }}</span>
                <span style="color: var(--fr-muted)">{{ userUsagePct(u) }}%</span>
              </div>
              <div class="mt-1 h-1.5 w-full overflow-hidden rounded-full" style="background: var(--fr-line)">
                <div
                  class="h-full rounded-full"
                  :style="{
                    width: `${Math.max(u.total_bytes > 0 ? 3 : 0, userUsagePct(u))}%`,
                    background: quotaColor(userUsagePct(u)),
                  }"
                />
              </div>
            </div>
          </button>
        </div>

        <PaginationBar
          :page="page"
          :limit="limit"
          :total="total"
          :loading="loading"
          :page-sizes="[15, 30, 50]"
          @update:page="handlePageChange"
          @update:limit="handleLimitChange"
        />
      </template>
    </div>

    <!-- Slide-Over User Inspector Drawer -->
    <div
      v-if="drawerOpen"
      class="fixed inset-0 z-50 flex justify-end bg-black/45"
      @click.self="closeDrawer"
    >
      <div
        role="dialog"
        aria-modal="true"
        aria-labelledby="user-drawer-title"
        class="flex h-full w-full max-w-xl flex-col overflow-y-auto border-l p-5 sm:p-6"
        style="background: var(--fr-surface); border-color: var(--fr-line); box-shadow: var(--fr-shadow-lg)"
      >
        <div class="flex items-center justify-between">
          <h2 id="user-drawer-title" class="text-[15px] font-semibold" style="color: var(--fr-ink)">
            {{ t('drawerTitle') }}
          </h2>
          <button
            type="button"
            class="fr-btn-secondary inline-flex h-8 w-8 items-center justify-center"
            :aria-label="t('close')"
            @click="closeDrawer"
          >
            <FrIcon name="close" :size="15" />
          </button>
        </div>

        <div
          v-if="drawerError"
          class="mt-4 flex items-start justify-between gap-2 rounded-lg px-3 py-2.5 text-xs"
          style="background: var(--fr-danger-soft); color: var(--fr-danger)"
          role="alert"
        >
          <div class="flex items-start gap-2">
            <FrIcon name="alert-circle" :size="14" class="mt-0.5 shrink-0" />
            <span>{{ t('errActionFailed', { msg: drawerError }) }}</span>
          </div>
          <button type="button" class="fr-btn-ghost h-5 w-5" :aria-label="t('close')" @click="drawerError = ''">
            <FrIcon name="close" :size="12" />
          </button>
        </div>

        <div v-if="drawerLoading && !selectedUser" class="mt-6 space-y-4">
          <SkeletonBlock height="2.75rem" />
          <SkeletonBlock height="6rem" />
          <SkeletonBlock height="7rem" />
        </div>

        <div v-else-if="selectedUser" class="mt-4 space-y-5">
          <!-- Identity, Per-User Reveal Eye Toggle & Suspend/Restore -->
          <div class="flex items-start justify-between gap-3">
            <div class="min-w-0">
              <div class="flex flex-wrap items-center gap-1.5">
                <span class="truncate text-sm font-semibold" style="color: var(--fr-ink)">
                  {{ maskEmail(selectedUser.user.email, drawerEffectiveMasked) }}
                </span>
                <button
                  v-if="privacyMask"
                  type="button"
                  data-testid="drawer-reveal-email"
                  class="fr-btn-ghost inline-flex h-6 w-6 items-center justify-center"
                  :title="drawerRevealEmail ? t('hideEmail') : t('revealEmail')"
                  :aria-label="drawerRevealEmail ? t('hideEmail') : t('revealEmail')"
                  @click="drawerRevealEmail = !drawerRevealEmail"
                >
                  <FrIcon :name="drawerRevealEmail ? 'eye-off' : 'eye'" :size="13" />
                </button>
                <span
                  class="rounded-full px-2 py-0.5 text-[11px] font-medium"
                  :style="
                    selectedSuspended
                      ? 'background: var(--fr-danger-soft); color: var(--fr-danger)'
                      : 'background: var(--fr-success-soft); color: var(--fr-success)'
                  "
                >
                  {{ selectedSuspended ? t('statusSuspended') : t('statusActive') }}
                </span>
              </div>
              <div class="mt-1 flex flex-wrap items-center gap-2 text-xs" style="color: var(--fr-muted)">
                <button
                  type="button"
                  class="inline-flex items-center gap-1 rounded px-1.5 py-0.5 font-mono text-[11px]"
                  style="background: var(--fr-surface-soft); color: var(--fr-muted)"
                  @click="copyId(selectedUser.user.id)"
                >
                  <span>{{ maskId(selectedUser.user.id, drawerEffectiveMasked) }}</span>
                  <FrIcon name="copy" :size="11" />
                </button>
                <span class="tabular-nums text-[11px]">
                  {{ t('drawerCreatedAt', { time: formatTime(selectedUser.user.created_at, locale, '') }) }}
                </span>
              </div>
            </div>

            <button
              type="button"
              :class="selectedSuspended ? 'fr-btn-secondary' : 'fr-btn-danger'"
              class="inline-flex h-8 shrink-0 items-center gap-1.5 px-2.5 text-xs font-medium"
              @click="openConfirmModal(selectedSuspended ? 'unsuspend' : 'suspend')"
            >
              <FrIcon :name="selectedSuspended ? 'user-check' : 'ban'" :size="13" />
              <span>{{ selectedSuspended ? t('drawerEnableBtn') : t('drawerSuspendBtn') }}</span>
            </button>
          </div>

          <!-- Unit-Aware Quota Editor (500 KB stays 500 KB — never 0.4883 MB) -->
          <div class="fr-card-soft space-y-3 p-4">
            <div class="flex items-start justify-between gap-2">
              <span class="text-xs font-semibold" style="color: var(--fr-ink)">{{ t('drawerQuotaTitle') }}</span>
              <div class="text-right">
                <div class="tabular-nums text-xs font-semibold" style="color: var(--fr-ink)">
                  {{ formatBytes(selectedUser.user.total_bytes) }} / {{ formatBytes(selectedUser.user.effective_quota_bytes) }}
                  <span class="ml-1 font-normal" style="color: var(--fr-muted)">({{ userUsagePct(selectedUser.user) }}%)</span>
                </div>
                <div class="tabular-nums text-[11px]" style="color: var(--fr-muted)">
                  {{
                    t('drawerQuotaSplit', {
                      active: formatBytes(selectedUser.user.active_bytes),
                      snap: formatBytes(selectedUser.user.snapshot_bytes),
                    })
                  }}
                </div>
              </div>
            </div>

            <div class="h-1.5 w-full overflow-hidden rounded-full" style="background: var(--fr-line)">
              <div
                class="h-full rounded-full"
                :style="{
                  width: `${Math.max(selectedUser.user.total_bytes > 0 ? 3 : 0, userUsagePct(selectedUser.user))}%`,
                  background: quotaColor(userUsagePct(selectedUser.user)),
                }"
              />
            </div>

            <!-- Presets -->
            <div class="flex flex-wrap gap-1.5">
              <button
                v-for="preset in quotaPresets"
                :key="preset.label"
                type="button"
                :disabled="savingQuota"
                class="h-7 rounded-lg px-2.5 text-xs font-medium"
                :style="
                  selectedUser.user.effective_quota_bytes === preset.bytes
                    ? 'background: var(--fr-brand-soft); color: var(--fr-brand-on-soft); border: 1px solid var(--fr-brand-border)'
                    : 'background: var(--fr-surface); color: var(--fr-ink); border: 1px solid var(--fr-line)'
                "
                @click="applyPreset(preset)"
              >
                {{ preset.label }}
              </button>
              <button
                v-if="selectedUser.user.custom_quota_bytes !== null"
                type="button"
                :disabled="savingQuota"
                class="fr-btn-secondary h-7 px-2.5 text-xs font-medium"
                style="color: var(--fr-brand-strong)"
                @click="saveQuota(null)"
              >
                {{ t('drawerQuotaReset') }} ({{ formatBytes(defaultQuota) }})
              </button>
            </div>

            <!-- Clean Value + KB/MB Unit Switch -->
            <form novalidate class="flex items-center gap-2" @submit.prevent="submitCustomQuota">
              <input
                v-model="quotaValueInput"
                data-testid="quota-value-input"
                type="number"
                step="any"
                min="1"
                :disabled="savingQuota"
                class="fr-input h-8 w-28 px-2.5 font-mono text-xs"
              />
              <div
                class="inline-flex rounded-lg p-0.5"
                style="background: var(--fr-surface); border: 1px solid var(--fr-line)"
                role="group"
                aria-label="Quota unit"
              >
                <button
                  type="button"
                  class="h-7 rounded-[6px] px-2 text-xs font-medium"
                  :style="
                    quotaUnit === 'KB'
                      ? 'background: var(--fr-brand-soft); color: var(--fr-brand-on-soft)'
                      : 'color: var(--fr-muted)'
                  "
                  @click="switchQuotaUnit('KB')"
                >
                  KB
                </button>
                <button
                  type="button"
                  class="h-7 rounded-[6px] px-2 text-xs font-medium"
                  :style="
                    quotaUnit === 'MB'
                      ? 'background: var(--fr-brand-soft); color: var(--fr-brand-on-soft)'
                      : 'color: var(--fr-muted)'
                  "
                  @click="switchQuotaUnit('MB')"
                >
                  MB
                </button>
              </div>
              <button
                type="submit"
                :disabled="savingQuota"
                class="fr-btn-primary ml-auto inline-flex h-8 items-center px-3.5 text-xs font-medium"
              >
                {{ savingQuota ? t('working') : t('save') }}
              </button>
            </form>
            <p v-if="quotaError" class="text-xs" style="color: var(--fr-danger)" role="alert">
              {{ quotaError }}
            </p>
          </div>

          <!-- Vault KDF Metadata -->
          <div v-if="selectedUser.user.vault_initialized" class="fr-card-soft space-y-1.5 p-4 text-xs">
            <div class="font-semibold" style="color: var(--fr-ink)">{{ t('drawerVaultMeta') }}</div>
            <div class="flex justify-between gap-2">
              <span style="color: var(--fr-muted)">Vault ID</span>
              <span class="truncate font-mono">{{ selectedUser.vault_id }}</span>
            </div>
            <div class="flex justify-between gap-2">
              <span style="color: var(--fr-muted)">KDF</span>
              <span class="tabular-nums font-mono">{{ selectedUser.kdf_alg }} ({{ selectedUser.kdf_iterations.toLocaleString() }})</span>
            </div>
            <div class="flex justify-between gap-2">
              <span style="color: var(--fr-muted)">Version / KeyWrap</span>
              <span class="tabular-nums font-mono">v{{ selectedUser.user.vault_version }} / kw{{ selectedUser.key_wrap_version }}</span>
            </div>
          </div>

          <!-- Encrypted Slots & Zero-Knowledge Envelope Inspector -->
          <div class="space-y-2">
            <div class="flex items-center justify-between gap-2">
              <span class="text-xs font-semibold" style="color: var(--fr-ink)">
                {{ t('drawerSlotsTitle') }} ({{ selectedUser.slots.length }})
              </span>
              <span v-if="selectedUser.slots.length > 0" class="text-[11px]" style="color: var(--fr-muted)">
                {{ t('drawerSlotsHint') }}
              </span>
            </div>
            <div v-if="selectedUser.slots.length === 0" class="text-xs" style="color: var(--fr-muted)">
              {{ t('noData') }}
            </div>
            <div v-else class="space-y-1.5">
              <div
                v-for="slot in selectedUser.slots"
                :key="slot.slot"
                class="overflow-hidden rounded-[10px]"
                style="background: var(--fr-surface-soft); border: 1px solid var(--fr-line)"
              >
                <button
                  type="button"
                  :data-testid="`slot-envelope-${slot.slot}`"
                  class="flex w-full items-center justify-between gap-2 px-3 py-2.5 text-left text-xs"
                  :aria-expanded="expandedSlot === slot.slot"
                  @click="expandedSlot = expandedSlot === slot.slot ? null : slot.slot"
                >
                  <span class="flex items-center gap-1.5 font-mono font-medium" style="color: var(--fr-ink)">
                    <FrIcon :name="expandedSlot === slot.slot ? 'chevron-down' : 'chevron-right'" :size="12" style="color: var(--fr-muted)" />
                    <span>{{ slot.slot }}</span>
                  </span>
                  <span class="tabular-nums font-mono text-[11px]" style="color: var(--fr-muted)">
                    r{{ slot.revision }} · {{ formatBytes(slot.byte_size) }} · {{ formatTime(slot.updated_at, locale, '') }}
                  </span>
                </button>

                <!-- Cryptographic Envelope Proof Panel -->
                <div
                  v-if="expandedSlot === slot.slot"
                  data-testid="zk-envelope-panel"
                  class="space-y-2.5 border-t px-3.5 py-3 text-xs"
                  style="background: var(--fr-surface); border-color: var(--fr-line)"
                >
                  <div class="flex flex-wrap items-center justify-between gap-2">
                    <span
                      class="inline-flex items-center gap-1 rounded-full px-2 py-0.5 text-[11px] font-medium"
                      style="background: var(--fr-success-soft); color: var(--fr-success)"
                    >
                      <FrIcon name="shield" :size="11" />
                      {{ t('envelopeOpaqueBadge') }}
                    </span>
                    <span class="tabular-nums font-mono text-[11px]" style="color: var(--fr-muted)">
                      {{ t('envelopeSchema') }} v{{ slot.schema_version ?? 1 }} · r{{ slot.revision }}
                    </span>
                  </div>

                  <dl class="grid grid-cols-1 gap-1.5 text-[11px] sm:grid-cols-2">
                    <div class="flex justify-between gap-2 sm:block">
                      <dt style="color: var(--fr-muted)">{{ t('envelopeFingerprint') }}</dt>
                      <dd class="mt-0.5 font-mono font-medium" style="color: var(--fr-ink)">
                        {{ slot.cipher_fingerprint || '—' }}
                      </dd>
                    </div>
                    <div class="flex justify-between gap-2 sm:block">
                      <dt style="color: var(--fr-muted)">{{ t('envelopeSha256') }}</dt>
                      <dd class="mt-0.5 font-mono font-medium" style="color: var(--fr-ink)">
                        {{ slot.sha256_prefix ? `#${slot.sha256_prefix}` : '—' }}
                      </dd>
                    </div>
                    <div class="sm:col-span-2">
                      <dt style="color: var(--fr-muted)">{{ t('envelopeEtag') }}</dt>
                      <dd class="mt-0.5 truncate font-mono" style="color: var(--fr-ink)">
                        {{ slot.etag || '—' }}
                      </dd>
                    </div>
                  </dl>

                  <p class="flex items-start gap-1.5 text-[11px] leading-relaxed" style="color: var(--fr-muted)">
                    <FrIcon name="lock" :size="12" class="mt-0.5 shrink-0" style="color: var(--fr-brand)" />
                    <span>{{ t('envelopeNotice') }}</span>
                  </p>
                </div>
              </div>
            </div>
          </div>

          <!-- Archived Snapshots (Collapsible) -->
          <div class="space-y-2">
            <button
              type="button"
              class="flex w-full items-center justify-between text-left text-xs font-semibold"
              style="color: var(--fr-ink)"
              :aria-expanded="snapshotsExpanded"
              @click="snapshotsExpanded = !snapshotsExpanded"
            >
              <span class="inline-flex items-center gap-1.5">
                <FrIcon name="history" :size="13" style="color: var(--fr-muted)" />
                <span>{{ t('drawerSnapshotsTitle') }} ({{ selectedUser.snapshots.length }})</span>
              </span>
              <span class="inline-flex items-center gap-1.5 font-normal" style="color: var(--fr-muted)">
                <span class="tabular-nums text-[11px]">{{ formatBytes(selectedUser.user.snapshot_bytes) }}</span>
                <FrIcon :name="snapshotsExpanded ? 'chevron-down' : 'chevron-right'" :size="13" />
              </span>
            </button>

            <div v-if="snapshotsExpanded">
              <div v-if="selectedUser.snapshots.length === 0" class="text-xs" style="color: var(--fr-muted)">
                {{ t('noData') }}
              </div>
              <div v-else class="max-h-52 space-y-1.5 overflow-y-auto pr-0.5">
                <div
                  v-for="snap in selectedUser.snapshots"
                  :key="snap.id"
                  class="flex items-center justify-between gap-2 rounded-lg px-3 py-2 text-xs"
                  style="background: var(--fr-surface-soft); border: 1px solid var(--fr-line)"
                >
                  <div class="min-w-0">
                    <div class="flex items-center gap-1.5">
                      <span class="font-mono font-medium" style="color: var(--fr-ink)">{{ snap.slot }}</span>
                      <span class="tabular-nums font-mono text-[11px]" style="color: var(--fr-muted)">r{{ snap.revision }}</span>
                    </div>
                    <div class="mt-0.5 truncate font-mono text-[11px]" style="color: var(--fr-muted)">
                      #{{ snap.sha256_prefix }}<span v-if="snap.cipher_fingerprint"> · {{ snap.cipher_fingerprint }}</span>
                    </div>
                  </div>
                  <div class="tabular-nums shrink-0 text-right text-[11px]" style="color: var(--fr-muted)">
                    <div>{{ formatBytes(snap.byte_size) }}</div>
                    <div>{{ formatTime(snap.created_at, locale, '') }}</div>
                  </div>
                </div>
              </div>
            </div>
          </div>

          <!-- Active Device Sessions -->
          <div class="space-y-2">
            <div class="flex items-center justify-between">
              <span class="text-xs font-semibold" style="color: var(--fr-ink)">
                {{ t('drawerSessionsTitle') }} ({{ selectedUser.sessions.length }})
              </span>
              <button
                v-if="selectedUser.sessions.length > 0"
                type="button"
                :disabled="revoking || Boolean(revokingSessionId)"
                class="fr-btn-secondary inline-flex h-7 items-center gap-1 px-2.5 text-xs font-medium"
                @click="revokeSessions"
              >
                <FrIcon name="log-out" :size="12" />
                <span>{{ t('drawerRevokeAll') }}</span>
              </button>
            </div>
            <div v-if="selectedUser.sessions.length === 0" class="text-xs" style="color: var(--fr-muted)">
              {{ t('noData') }}
            </div>
            <div v-else class="space-y-1.5">
              <div
                v-for="sess in selectedUser.sessions"
                :key="sess.id"
                class="flex items-center justify-between gap-2 rounded-lg px-3 py-2 text-xs"
                style="background: var(--fr-surface-soft); border: 1px solid var(--fr-line)"
              >
                <div class="min-w-0">
                  <div class="truncate font-medium" style="color: var(--fr-ink)">
                    {{ sess.device_name || 'Browser' }}
                  </div>
                  <div class="tabular-nums text-[11px]" style="color: var(--fr-muted)">
                    {{ sess.platform || 'extension' }} · {{ formatTime(sess.last_used_at, locale, '') }}
                  </div>
                </div>
                <button
                  type="button"
                  :disabled="revoking || revokingSessionId === sess.id"
                  class="fr-btn-secondary inline-flex h-7 w-7 shrink-0 items-center justify-center"
                  :title="t('drawerRevokeSession')"
                  :aria-label="t('drawerRevokeSession')"
                  @click="revokeSingleSession(sess.id)"
                >
                  <FrIcon name="close" :size="13" style="color: var(--fr-muted)" />
                </button>
              </div>
            </div>
          </div>

          <!-- Recent Audit Activity -->
          <div class="space-y-2">
            <div class="text-xs font-semibold" style="color: var(--fr-ink)">
              {{ t('drawerRecentAuditTitle') }} ({{ selectedUser.recent_audit?.length ?? 0 }})
            </div>
            <div
              v-if="!selectedUser.recent_audit || selectedUser.recent_audit.length === 0"
              class="rounded-lg px-3 py-4 text-center text-xs"
              style="background: var(--fr-surface-soft); color: var(--fr-muted)"
            >
              {{ t('drawerRecentAuditEmpty') }}
            </div>
            <div v-else class="max-h-52 space-y-1.5 overflow-y-auto pr-0.5">
              <div
                v-for="ev in selectedUser.recent_audit"
                :key="ev.id"
                class="rounded-lg px-3 py-2 text-xs"
                style="background: var(--fr-surface-soft); border: 1px solid var(--fr-line)"
              >
                <div class="flex items-center justify-between gap-2">
                  <div class="flex min-w-0 items-center gap-1.5">
                    <span
                      class="shrink-0 rounded px-1.5 py-0.5 font-mono text-[11px] font-medium"
                      :style="auditBadgeStyle(ev.status)"
                    >
                      {{ ev.status }}
                    </span>
                    <span class="truncate font-medium" style="color: var(--fr-ink)">
                      {{ formatAuditAction(ev.action) }}
                    </span>
                  </div>
                  <span class="tabular-nums shrink-0 text-[11px]" style="color: var(--fr-muted)">
                    {{ formatTime(ev.created_at, locale, '') }}
                  </span>
                </div>
                <div v-if="ev.detail" class="mt-1 truncate font-mono text-[11px]" style="color: var(--fr-muted)">
                  {{ maskText(ev.detail, drawerEffectiveMasked) }}
                </div>
              </div>
            </div>
          </div>

          <!-- Danger Zone -->
          <div
            class="space-y-3 rounded-[10px] p-4"
            style="background: var(--fr-danger-soft); border: 1px solid color-mix(in srgb, var(--fr-danger) 24%, transparent)"
          >
            <div class="text-xs font-semibold" style="color: var(--fr-danger)">{{ t('drawerDangerTitle') }}</div>

            <div class="flex flex-col gap-2 sm:flex-row sm:items-center sm:justify-between">
              <p class="text-xs leading-relaxed" style="color: var(--fr-muted)">
                {{ t('drawerResetVaultDesc') }}
              </p>
              <button
                type="button"
                class="fr-btn-secondary inline-flex h-8 shrink-0 items-center justify-center gap-1.5 px-3 text-xs font-medium"
                @click="openConfirmModal('reset')"
              >
                <FrIcon name="rotate-ccw" :size="13" />
                <span>{{ t('drawerResetVaultBtn') }}</span>
              </button>
            </div>

            <div class="border-t pt-3" style="border-color: color-mix(in srgb, var(--fr-danger) 20%, transparent)">
              <div class="flex flex-col gap-2 sm:flex-row sm:items-center sm:justify-between">
                <p class="text-xs leading-relaxed" style="color: var(--fr-muted)">
                  {{ t('drawerDangerDesc') }}
                </p>
                <button
                  type="button"
                  class="fr-btn-danger inline-flex h-8 shrink-0 items-center justify-center gap-1.5 px-3 text-xs font-medium"
                  @click="openConfirmModal('delete')"
                >
                  <FrIcon name="trash" :size="13" />
                  <span>{{ t('drawerDeleteBtn') }}</span>
                </button>
              </div>
            </div>
          </div>
        </div>
      </div>
    </div>

    <!-- Confirmation Modal with Operator Reason -->
    <ConfirmModal
      v-if="confirmModalConfig"
      :open="Boolean(confirmAction && selectedUser)"
      :title="confirmModalConfig.title"
      :description="confirmModalConfig.description"
      :confirm-label="confirmModalConfig.confirmLabel"
      :tone="confirmModalConfig.tone"
      :require-typed-text="confirmModalConfig.requireTypedText"
      :show-reason="true"
      :busy="confirmBusy"
      :error="confirmError ? t('errActionFailed', { msg: confirmError }) : ''"
      @close="closeConfirmModal"
      @confirm="executeConfirmedAction"
    />
  </div>
</template>
