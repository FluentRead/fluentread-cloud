<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue';
import { useRoute, useRouter } from 'vue-router';
import {
  AlertCircle,
  Ban,
  CheckCircle2,
  ChevronDown,
  ChevronRight,
  History,
  Lock,
  LogOut,
  RefreshCw,
  RotateCcw,
  Search,
  ShieldCheck,
  Trash2,
  UserCheck,
  X,
} from 'lucide-vue-next';
import {
  api,
  isAbortError,
  isUnauthorizedError,
  type AdminUserDetail,
  type AdminUserSummary,
  type UserFilter,
} from '@/lib/api';
import { formatBytes, formatTime, usagePercent } from '@/lib/format';
import { useI18n } from '@/lib/i18n';

const { t, locale } = useI18n();
const route = useRoute();
const router = useRouter();

const users = ref<AdminUserSummary[]>([]);
const total = ref(0);
const page = ref(1);
const limit = 15;
const defaultQuota = ref(1048576);
const search = ref('');
const activeFilter = ref<UserFilter>('');
const loading = ref(true);
const listError = ref('');

// Drawer state
const drawerOpen = ref(false);
const selectedUser = ref<AdminUserDetail | null>(null);
const drawerLoading = ref(false);
const drawerError = ref('');
const quotaMbInput = ref('1');
const quotaError = ref('');
const savingQuota = ref(false);
const updatingStatus = ref(false);
const revoking = ref(false);
const revokingSessionId = ref<string | null>(null);
const snapshotsExpanded = ref(false);

// Toast state
const toast = ref('');
let toastTimer: number | undefined;

// Confirmation modal state ('reset' | 'delete' | null)
const confirmAction = ref<'reset' | 'delete' | null>(null);
const confirmEmailInput = ref('');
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

const totalPages = computed(() => Math.max(1, Math.ceil(total.value / limit)));

function isUserSuspended(u: Pick<AdminUserSummary, 'status' | 'disabled_at'>): boolean {
  return u.status === 'suspended' || Boolean(u.disabled_at);
}

const selectedSuspended = computed(() =>
  selectedUser.value ? isUserSuspended(selectedUser.value.user) : false,
);

const confirmEmailMatches = computed(() => {
  if (!selectedUser.value) return false;
  return (
    confirmEmailInput.value.trim().toLowerCase() ===
    selectedUser.value.user.email.toLowerCase()
  );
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
  }, 250);
});

function showToast(msg: string) {
  toast.value = msg;
  window.clearTimeout(toastTimer);
  toastTimer = window.setTimeout(() => {
    toast.value = '';
  }, 3200);
}

function selectFilter(next: UserFilter) {
  if (activeFilter.value === next) return;
  activeFilter.value = next;
  page.value = 1;
  void loadUsers();
}

function goToPage(nextPage: number) {
  if (loading.value || nextPage < 1 || nextPage > totalPages.value) return;
  page.value = nextPage;
  void loadUsers();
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
        page: page.value,
        limit,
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
    if (!preserveExpanded) {
      snapshotsExpanded.value = false;
    }
  }

  try {
    const detail = await api.getUserDetail(userId, ctrl.signal);
    if (seq !== inspectReqSeq || !drawerOpen.value) return;
    selectedUser.value = detail;
    quotaMbInput.value = String(
      Number((detail.user.effective_quota_bytes / (1024 * 1024)).toFixed(4)),
    );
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
  confirmEmailInput.value = '';
  confirmError.value = '';
}

function closeDrawer() {
  inspectReqSeq++;
  inspectAbort?.abort();
  inspectAbort = null;
  drawerOpen.value = false;
  drawerLoading.value = false;
  selectedUser.value = null;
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
    showToast(t('drawerQuotaSaved'));
  } catch (err) {
    if (isUnauthorizedError(err)) return;
    drawerError.value = err instanceof Error && err.message ? err.message : t('errNetwork');
  } finally {
    savingQuota.value = false;
  }
}

function submitCustomQuota() {
  quotaError.value = '';
  const mb = Number.parseFloat(quotaMbInput.value);
  if (!Number.isFinite(mb) || mb < 0.0625 || mb > 1024) {
    quotaError.value = t('drawerQuotaRangeErr');
    return;
  }
  void saveQuota(Math.round(mb * 1024 * 1024));
}

async function toggleUserStatus() {
  if (!selectedUser.value || updatingStatus.value) return;
  updatingStatus.value = true;
  drawerError.value = '';
  const targetId = selectedUser.value.user.id;
  const nextStatus = selectedSuspended.value ? 'active' : 'suspended';
  try {
    await api.updateUserStatus(targetId, nextStatus);
    await Promise.all([inspectUser(targetId, true), loadUsers()]);
    showToast(nextStatus === 'suspended' ? t('drawerSuspendedToast') : t('drawerEnabledToast'));
  } catch (err) {
    if (isUnauthorizedError(err)) return;
    drawerError.value = err instanceof Error && err.message ? err.message : t('errNetwork');
  } finally {
    updatingStatus.value = false;
  }
}

async function revokeSingleSession(sessionId: string) {
  if (!selectedUser.value || revoking.value || revokingSessionId.value) return;
  revokingSessionId.value = sessionId;
  drawerError.value = '';
  const targetId = selectedUser.value.user.id;
  try {
    await api.revokeUserSession(targetId, sessionId);
    await Promise.all([inspectUser(targetId, true), loadUsers()]);
    showToast(t('drawerSessionRevokedToast'));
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
    showToast(t('drawerRevokedToast'));
  } catch (err) {
    if (isUnauthorizedError(err)) return;
    drawerError.value = err instanceof Error && err.message ? err.message : t('errNetwork');
  } finally {
    revoking.value = false;
  }
}

function openConfirmModal(action: 'reset' | 'delete') {
  confirmAction.value = action;
  confirmEmailInput.value = '';
  confirmError.value = '';
}

async function executeConfirmedAction() {
  if (!selectedUser.value || !confirmAction.value || confirmBusy.value || !confirmEmailMatches.value) {
    return;
  }
  confirmBusy.value = true;
  confirmError.value = '';
  const targetId = selectedUser.value.user.id;
  const email = selectedUser.value.user.email;
  try {
    if (confirmAction.value === 'reset') {
      await api.resetUserVault(targetId, email);
      closeConfirmModal();
      await Promise.all([inspectUser(targetId, false), loadUsers()]);
      showToast(t('resetVaultToast'));
    } else {
      await api.deleteUser(targetId);
      closeDrawer();
      await loadUsers();
      showToast(t('deletedToast'));
    }
  } catch (err) {
    if (isUnauthorizedError(err)) return;
    confirmError.value = err instanceof Error && err.message ? err.message : t('errNetwork');
  } finally {
    confirmBusy.value = false;
  }
}

function handleKeydown(e: KeyboardEvent) {
  if (e.key !== 'Escape') return;
  if (confirmAction.value) {
    closeConfirmModal();
  } else if (drawerOpen.value) {
    closeDrawer();
  }
}

function quotaColor(pct: number): string {
  if (pct >= 90) return 'var(--fr-danger)';
  if (pct >= 75) return 'var(--fr-warning)';
  return 'var(--fr-brand)';
}

onMounted(async () => {
  window.addEventListener('keydown', handleKeydown);
  await loadUsers();
  const inspectId = typeof route.query.inspect === 'string' ? route.query.inspect : '';
  if (inspectId) {
    await inspectUser(inspectId);
  }
});

onUnmounted(() => {
  window.removeEventListener('keydown', handleKeydown);
  window.clearTimeout(searchTimer);
  window.clearTimeout(toastTimer);
  listAbort?.abort();
  inspectAbort?.abort();
});
</script>

<template>
  <div class="space-y-4">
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

    <!-- List Error Banner -->
    <div
      v-if="listError"
      class="flex flex-wrap items-center justify-between gap-3 rounded-2xl px-4 py-3 text-xs"
      style="background: var(--fr-danger-soft); color: var(--fr-danger); border: 1px solid color-mix(in srgb, var(--fr-danger) 24%, transparent)"
      role="alert"
    >
      <div class="flex items-center gap-2">
        <AlertCircle class="h-4 w-4 shrink-0" />
        <span>{{ t('errLoadFailed', { msg: listError }) }}</span>
      </div>
      <button
        type="button"
        class="fr-btn-secondary inline-flex h-8 items-center gap-1.5 rounded-lg px-3 text-xs font-medium"
        :disabled="loading"
        @click="loadUsers"
      >
        <RefreshCw class="h-3.5 w-3.5" :class="{ 'animate-spin': loading }" />
        <span>{{ t('retry') }}</span>
      </button>
    </div>

    <!-- Search & Action Bar -->
    <div class="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
      <div class="relative flex-1 sm:max-w-sm">
        <Search class="pointer-events-none absolute top-1/2 left-3 h-4 w-4 -translate-y-1/2" style="color: var(--fr-muted)" />
        <input
          v-model="search"
          type="text"
          class="fr-input h-10 w-full pr-9 pl-9 text-sm"
          :placeholder="t('usersSearchPlaceholder')"
        />
        <button
          v-if="search"
          type="button"
          class="absolute top-1/2 right-2 inline-flex h-6 w-6 -translate-y-1/2 items-center justify-center rounded-md transition-opacity hover:opacity-80"
          style="color: var(--fr-muted)"
          :aria-label="t('clearSearch')"
          :title="t('clearSearch')"
          @click="search = ''"
        >
          <X class="h-3.5 w-3.5" />
        </button>
      </div>
      <div class="flex items-center gap-2.5">
        <span class="tabular-nums text-xs" style="color: var(--fr-muted)">
          {{ t('usersCount', { n: total }) }}
        </span>
        <button
          type="button"
          class="fr-btn-secondary inline-flex h-9 items-center gap-1.5 rounded-lg px-3 text-xs font-medium"
          :disabled="loading"
          @click="loadUsers"
        >
          <RefreshCw class="h-3.5 w-3.5" :class="{ 'animate-spin': loading }" />
          <span>{{ t('refresh') }}</span>
        </button>
      </div>
    </div>

    <!-- Minimalist Filter Pills -->
    <div class="flex flex-wrap items-center gap-1.5" role="group" aria-label="Filter accounts">
      <button
        v-for="opt in filterOptions"
        :key="opt.value"
        type="button"
        class="h-8 rounded-lg px-3 text-xs font-medium transition-colors"
        :style="
          activeFilter === opt.value
            ? 'background: var(--fr-brand-soft); color: var(--fr-brand-on-soft); border: 1px solid var(--fr-brand-border)'
            : 'background: var(--fr-surface); color: var(--fr-muted); border: 1px solid var(--fr-line)'
        "
        @click="selectFilter(opt.value)"
      >
        {{ opt.label }}
      </button>
    </div>

    <!-- Users Table Card -->
    <div class="fr-card overflow-hidden">
      <div class="overflow-x-auto">
        <table class="w-full border-collapse text-left text-sm">
          <thead>
            <tr class="border-b text-xs" style="background: var(--fr-surface-soft); border-color: var(--fr-line); color: var(--fr-muted)">
              <th class="px-4 py-3 font-medium">{{ t('colAccount') }}</th>
              <th class="px-4 py-3 font-medium">{{ t('colVault') }}</th>
              <th class="px-4 py-3 font-medium">{{ t('colStorage') }}</th>
              <th class="px-4 py-3 font-medium">{{ t('colSessions') }}</th>
              <th class="px-4 py-3 font-medium">{{ t('colLastSync') }}</th>
              <th class="px-4 py-3 text-right font-medium">{{ t('colActions') }}</th>
            </tr>
          </thead>
          <tbody class="fr-divide">
            <tr v-if="loading && users.length === 0">
              <td colspan="6" class="px-4 py-10 text-center text-xs" style="color: var(--fr-muted)">
                {{ t('loading') }}
              </td>
            </tr>
            <tr v-else-if="users.length === 0">
              <td colspan="6" class="px-4 py-10 text-center text-xs" style="color: var(--fr-muted)">
                {{ t('noData') }}
              </td>
            </tr>
            <tr
              v-for="u in users"
              :key="u.id"
              class="transition-colors hover:opacity-95"
              style="border-color: var(--fr-line)"
            >
              <td class="px-4 py-3">
                <div class="flex flex-wrap items-center gap-1.5">
                  <span class="font-medium" style="color: var(--fr-ink)">{{ u.email }}</span>
                  <span
                    v-if="isUserSuspended(u)"
                    class="inline-flex items-center gap-1 rounded-full px-1.5 py-0.5 text-[10px] font-semibold"
                    style="background: var(--fr-danger-soft); color: var(--fr-danger)"
                  >
                    <Ban class="h-2.5 w-2.5" />
                    {{ t('statusSuspended') }}
                  </span>
                </div>
                <div class="font-mono text-[11px]" style="color: var(--fr-muted)">{{ u.id.slice(0, 8) }}</div>
              </td>
              <td class="px-4 py-3">
                <span
                  v-if="u.vault_initialized"
                  class="inline-flex items-center gap-1 rounded-full px-2 py-0.5 text-xs font-medium"
                  style="background: var(--fr-success-soft); color: var(--fr-success)"
                >
                  <Lock class="h-3 w-3" /> {{ t('vaultReady') }} v{{ u.vault_version }}
                </span>
                <span
                  v-else
                  class="inline-flex items-center rounded-full px-2 py-0.5 text-xs font-medium"
                  style="background: var(--fr-surface-soft); color: var(--fr-muted)"
                >
                  {{ t('vaultEmpty') }}
                </span>
              </td>
              <td class="px-4 py-3">
                <div class="w-40">
                  <div class="flex items-center justify-between text-xs">
                    <span class="tabular-nums font-medium" style="color: var(--fr-ink)">
                      {{ formatBytes(u.total_bytes) }}
                    </span>
                    <span class="tabular-nums text-[11px]" style="color: var(--fr-muted)">
                      / {{ formatBytes(u.effective_quota_bytes) }}
                      <span
                        v-if="u.custom_quota_bytes"
                        class="ml-1 rounded px-1 py-0.5 text-[10px]"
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
                        width: `${Math.max(u.total_bytes > 0 ? 3 : 0, usagePercent(u.total_bytes, u.effective_quota_bytes))}%`,
                        background: quotaColor(usagePercent(u.total_bytes, u.effective_quota_bytes)),
                      }"
                    />
                  </div>
                </div>
              </td>
              <td class="tabular-nums px-4 py-3 text-xs" style="color: var(--fr-ink)">
                {{ u.active_sessions }}
              </td>
              <td class="tabular-nums px-4 py-3 text-xs" style="color: var(--fr-muted)">
                {{ formatTime(u.last_sync_at, locale, t('never')) }}
              </td>
              <td class="px-4 py-3 text-right">
                <button
                  type="button"
                  class="fr-btn-secondary inline-flex h-8 items-center gap-1 rounded-lg px-2.5 text-xs font-medium"
                  @click="inspectUser(u.id)"
                >
                  <span>{{ t('inspect') }}</span>
                  <ChevronRight class="h-3.5 w-3.5" />
                </button>
              </td>
            </tr>
          </tbody>
        </table>
      </div>

      <!-- Pagination -->
      <div
        v-if="totalPages > 1"
        class="flex items-center justify-between border-t px-4 py-3 text-xs"
        style="border-color: var(--fr-line); color: var(--fr-muted)"
      >
        <span class="tabular-nums">{{ t('pageInfo', { page, total: totalPages }) }}</span>
        <div class="flex items-center gap-2">
          <button
            type="button"
            class="fr-btn-secondary h-8 rounded-lg px-3 text-xs font-medium disabled:opacity-40"
            :disabled="loading || page <= 1"
            @click="goToPage(page - 1)"
          >
            {{ t('prevPage') }}
          </button>
          <button
            type="button"
            class="fr-btn-secondary h-8 rounded-lg px-3 text-xs font-medium disabled:opacity-40"
            :disabled="loading || page >= totalPages"
            @click="goToPage(page + 1)"
          >
            {{ t('nextPage') }}
          </button>
        </div>
      </div>
    </div>

    <!-- Slide-Over User Inspector Drawer -->
    <div
      v-if="drawerOpen"
      class="fixed inset-0 z-50 flex justify-end bg-black/40"
      @click.self="closeDrawer"
    >
      <div
        role="dialog"
        aria-modal="true"
        aria-labelledby="user-drawer-title"
        class="flex h-full w-full max-w-lg flex-col overflow-y-auto border-l p-6"
        style="background: var(--fr-surface); border-color: var(--fr-line); box-shadow: var(--fr-shadow-lg)"
      >
        <div class="flex items-center justify-between">
          <h2 id="user-drawer-title" class="text-base font-semibold" style="color: var(--fr-ink)">
            {{ t('drawerTitle') }}
          </h2>
          <button
            type="button"
            class="fr-btn-secondary inline-flex h-8 w-8 items-center justify-center rounded-lg"
            :aria-label="t('close')"
            @click="closeDrawer"
          >
            <X class="h-4 w-4" />
          </button>
        </div>

        <!-- Drawer Inline Error -->
        <div
          v-if="drawerError"
          class="mt-4 flex items-start justify-between gap-2 rounded-xl px-3.5 py-2.5 text-xs"
          style="background: var(--fr-danger-soft); color: var(--fr-danger)"
          role="alert"
        >
          <div class="flex items-start gap-2">
            <AlertCircle class="mt-0.5 h-4 w-4 shrink-0" />
            <span>{{ t('errActionFailed', { msg: drawerError }) }}</span>
          </div>
          <button
            type="button"
            class="shrink-0 rounded p-0.5 opacity-80 hover:opacity-100"
            :aria-label="t('close')"
            @click="drawerError = ''"
          >
            <X class="h-3.5 w-3.5" />
          </button>
        </div>

        <div v-if="drawerLoading && !selectedUser" class="py-12 text-center text-xs" style="color: var(--fr-muted)">
          {{ t('loading') }}
        </div>

        <div v-else-if="selectedUser" class="mt-4 space-y-5">
          <!-- Account Identity & Status Toggle -->
          <div class="flex items-start justify-between gap-3">
            <div class="min-w-0">
              <div class="flex flex-wrap items-center gap-2">
                <span class="truncate text-sm font-semibold" style="color: var(--fr-ink)">
                  {{ selectedUser.user.email }}
                </span>
                <span
                  v-if="selectedSuspended"
                  class="inline-flex items-center gap-1 rounded-full px-2 py-0.5 text-[11px] font-medium"
                  style="background: var(--fr-danger-soft); color: var(--fr-danger)"
                >
                  <Ban class="h-3 w-3" />
                  {{ t('statusSuspended') }}
                </span>
                <span
                  v-else
                  class="inline-flex items-center gap-1 rounded-full px-2 py-0.5 text-[11px] font-medium"
                  style="background: var(--fr-success-soft); color: var(--fr-success)"
                >
                  <UserCheck class="h-3 w-3" />
                  {{ t('statusActive') }}
                </span>
              </div>
              <div class="mt-0.5 font-mono text-xs" style="color: var(--fr-muted)">
                {{ selectedUser.user.id }}
              </div>
            </div>

            <button
              type="button"
              :disabled="updatingStatus"
              :class="selectedSuspended ? 'fr-btn-secondary' : 'fr-btn-danger'"
              class="inline-flex h-8 shrink-0 items-center gap-1.5 rounded-lg px-2.5 text-xs font-medium disabled:opacity-40"
              @click="toggleUserStatus"
            >
              <UserCheck v-if="selectedSuspended" class="h-3.5 w-3.5" style="color: var(--fr-success)" />
              <Ban v-else class="h-3.5 w-3.5" />
              <span>{{ selectedSuspended ? t('drawerEnableBtn') : t('drawerSuspendBtn') }}</span>
            </button>
          </div>

          <!-- Zero-Knowledge Banner -->
          <div
            class="flex items-start gap-2 rounded-xl p-3 text-xs leading-relaxed"
            style="background: var(--fr-success-soft); color: var(--fr-success)"
          >
            <ShieldCheck class="mt-0.5 h-4 w-4 shrink-0" />
            <span>{{ t('drawerZkBanner') }}</span>
          </div>

          <!-- Per-User Quota Editor -->
          <div class="fr-card-soft space-y-3 p-4">
            <div class="flex items-start justify-between gap-2">
              <span class="text-xs font-semibold" style="color: var(--fr-ink)">{{ t('drawerQuotaTitle') }}</span>
              <div class="text-right">
                <div class="tabular-nums text-xs font-medium" style="color: var(--fr-ink)">
                  {{ formatBytes(selectedUser.user.total_bytes) }} / {{ formatBytes(selectedUser.user.effective_quota_bytes) }}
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
            <div class="flex flex-wrap gap-1.5">
              <button
                type="button"
                :disabled="savingQuota"
                class="fr-btn-secondary h-7 rounded-lg px-2.5 text-xs font-medium disabled:opacity-40"
                @click="quotaMbInput = '0.49'; saveQuota(500 * 1024)"
              >
                500 KB
              </button>
              <button
                v-for="mb in [1, 2, 5, 10]"
                :key="mb"
                type="button"
                :disabled="savingQuota"
                class="fr-btn-secondary h-7 rounded-lg px-2.5 text-xs font-medium disabled:opacity-40"
                @click="quotaMbInput = String(mb); saveQuota(mb * 1024 * 1024)"
              >
                {{ mb }} MB
              </button>
              <button
                v-if="selectedUser.user.custom_quota_bytes !== null"
                type="button"
                :disabled="savingQuota"
                class="fr-btn-secondary h-7 rounded-lg px-2.5 text-xs font-medium disabled:opacity-40"
                style="color: var(--fr-brand-strong)"
                @click="saveQuota(null)"
              >
                {{ t('drawerQuotaReset') }} ({{ formatBytes(defaultQuota) }})
              </button>
            </div>
            <form novalidate class="flex items-center gap-2" @submit.prevent="submitCustomQuota">
              <input
                v-model="quotaMbInput"
                type="number"
                step="any"
                min="0.0625"
                max="1024"
                :disabled="savingQuota"
                class="fr-input h-9 w-28 px-2.5 font-mono text-xs disabled:opacity-50"
              />
              <span class="text-xs" style="color: var(--fr-muted)">MB</span>
              <button
                type="submit"
                :disabled="savingQuota"
                class="fr-btn-primary ml-auto inline-flex h-9 items-center rounded-lg px-3.5 text-xs font-medium"
              >
                {{ t('save') }}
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

          <!-- Slots -->
          <div class="space-y-2">
            <div class="text-xs font-semibold" style="color: var(--fr-ink)">
              {{ t('drawerSlotsTitle') }} ({{ selectedUser.slots.length }})
            </div>
            <div v-if="selectedUser.slots.length === 0" class="text-xs" style="color: var(--fr-muted)">
              {{ t('noData') }}
            </div>
            <div v-else class="space-y-1.5">
              <div
                v-for="slot in selectedUser.slots"
                :key="slot.slot"
                class="flex items-center justify-between rounded-xl px-3 py-2 text-xs"
                style="background: var(--fr-surface-soft); border: 1px solid var(--fr-line)"
              >
                <span class="font-mono font-medium">{{ slot.slot }}</span>
                <span class="tabular-nums" style="color: var(--fr-muted)">
                  r{{ slot.revision }} · {{ formatBytes(slot.byte_size) }} · {{ formatTime(slot.updated_at, locale, '') }}
                </span>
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
                <History class="h-3.5 w-3.5" style="color: var(--fr-muted)" />
                <span>{{ t('drawerSnapshotsTitle') }} ({{ selectedUser.snapshots.length }})</span>
              </span>
              <span class="inline-flex items-center gap-1.5 font-normal" style="color: var(--fr-muted)">
                <span class="tabular-nums text-[11px]">{{ formatBytes(selectedUser.user.snapshot_bytes) }}</span>
                <ChevronDown v-if="snapshotsExpanded" class="h-3.5 w-3.5" />
                <ChevronRight v-else class="h-3.5 w-3.5" />
              </span>
            </button>

            <div v-if="snapshotsExpanded">
              <div v-if="selectedUser.snapshots.length === 0" class="text-xs" style="color: var(--fr-muted)">
                {{ t('noData') }}
              </div>
              <div v-else class="max-h-56 space-y-1.5 overflow-y-auto pr-0.5">
                <div
                  v-for="snap in selectedUser.snapshots"
                  :key="snap.id"
                  class="flex items-center justify-between gap-2 rounded-xl px-3 py-2 text-xs"
                  style="background: var(--fr-surface-soft); border: 1px solid var(--fr-line)"
                >
                  <div class="min-w-0">
                    <div class="flex items-center gap-1.5">
                      <span class="font-mono font-medium" style="color: var(--fr-ink)">{{ snap.slot }}</span>
                      <span
                        class="tabular-nums rounded px-1 py-0.5 font-mono text-[10px]"
                        style="background: var(--fr-surface); color: var(--fr-muted); border: 1px solid var(--fr-line)"
                      >
                        r{{ snap.revision }}
                      </span>
                    </div>
                    <div class="mt-0.5 truncate font-mono text-[10px]" style="color: var(--fr-muted)">
                      #{{ snap.sha256_prefix }}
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

          <!-- Active Sessions -->
          <div class="space-y-2">
            <div class="flex items-center justify-between">
              <span class="text-xs font-semibold" style="color: var(--fr-ink)">
                {{ t('drawerSessionsTitle') }} ({{ selectedUser.sessions.length }})
              </span>
              <button
                v-if="selectedUser.sessions.length > 0"
                type="button"
                :disabled="revoking || Boolean(revokingSessionId)"
                class="fr-btn-secondary inline-flex h-7 items-center gap-1 rounded-lg px-2.5 text-xs font-medium disabled:opacity-40"
                @click="revokeSessions"
              >
                <LogOut class="h-3 w-3" />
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
                class="flex items-center justify-between gap-2 rounded-xl px-3 py-2 text-xs"
                style="background: var(--fr-surface-soft); border: 1px solid var(--fr-line)"
              >
                <div class="min-w-0">
                  <div class="truncate font-medium" style="color: var(--fr-ink)">
                    {{ sess.device_name || 'Browser' }}
                  </div>
                  <div class="text-[11px]" style="color: var(--fr-muted)">
                    {{ sess.platform || 'extension' }} · {{ formatTime(sess.last_used_at, locale, '') }}
                  </div>
                </div>
                <button
                  type="button"
                  :disabled="revoking || revokingSessionId === sess.id"
                  class="fr-btn-secondary inline-flex h-7 w-7 shrink-0 items-center justify-center rounded-lg disabled:opacity-40"
                  :title="t('drawerRevokeSession')"
                  :aria-label="t('drawerRevokeSession')"
                  @click="revokeSingleSession(sess.id)"
                >
                  <X class="h-3.5 w-3.5" style="color: var(--fr-muted)" />
                </button>
              </div>
            </div>
          </div>

          <!-- Danger Zone -->
          <div
            class="space-y-3 rounded-xl p-4"
            style="background: var(--fr-danger-soft); border: 1px solid color-mix(in srgb, var(--fr-danger) 24%, transparent)"
          >
            <div class="text-xs font-semibold" style="color: var(--fr-danger)">{{ t('drawerDangerTitle') }}</div>

            <!-- Reset Vault -->
            <div class="flex flex-col gap-2 sm:flex-row sm:items-center sm:justify-between">
              <p class="text-xs leading-relaxed" style="color: var(--fr-muted)">
                {{ t('drawerResetVaultDesc') }}
              </p>
              <button
                type="button"
                class="fr-btn-secondary inline-flex h-9 shrink-0 items-center justify-center gap-1.5 rounded-lg px-3 text-xs font-medium"
                @click="openConfirmModal('reset')"
              >
                <RotateCcw class="h-3.5 w-3.5" style="color: var(--fr-warning)" />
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
                  class="fr-btn-danger inline-flex h-9 shrink-0 items-center justify-center gap-1.5 rounded-lg px-3 text-xs font-medium"
                  @click="openConfirmModal('delete')"
                >
                  <Trash2 class="h-3.5 w-3.5" />
                  <span>{{ t('drawerDeleteBtn') }}</span>
                </button>
              </div>
            </div>
          </div>
        </div>
      </div>
    </div>

    <!-- Typed-Email Confirmation Modal (Reset Vault / Delete Account) -->
    <div
      v-if="confirmAction && selectedUser"
      class="fixed inset-0 z-50 flex items-center justify-center bg-black/50 p-4"
      @click.self="closeConfirmModal"
    >
      <div
        role="dialog"
        aria-modal="true"
        aria-labelledby="confirm-modal-title"
        class="fr-card w-full max-w-md p-6"
        style="box-shadow: var(--fr-shadow-lg)"
      >
        <h3
          id="confirm-modal-title"
          class="text-base font-semibold"
          :style="confirmAction === 'delete' ? 'color: var(--fr-danger)' : 'color: var(--fr-warning)'"
        >
          {{ confirmAction === 'delete' ? t('deleteModalTitle') : t('resetModalTitle') }}
        </h3>
        <p class="mt-2 text-xs leading-relaxed" style="color: var(--fr-muted)">
          {{
            confirmAction === 'delete'
              ? t('deleteModalPrompt', { email: selectedUser.user.email })
              : t('resetModalPrompt', { email: selectedUser.user.email })
          }}
        </p>
        <input
          v-model="confirmEmailInput"
          type="email"
          class="fr-input mt-3 h-10 w-full px-3 text-sm"
          :placeholder="selectedUser.user.email"
        />
        <div
          v-if="confirmError"
          class="mt-3 flex items-center gap-2 rounded-xl px-3 py-2 text-xs"
          style="background: var(--fr-danger-soft); color: var(--fr-danger)"
          role="alert"
        >
          <AlertCircle class="h-4 w-4 shrink-0" />
          <span>{{ t('errActionFailed', { msg: confirmError }) }}</span>
        </div>
        <div class="mt-4 flex justify-end gap-2">
          <button
            type="button"
            class="fr-btn-secondary h-9 rounded-lg px-3.5 text-xs font-medium"
            :disabled="confirmBusy"
            @click="closeConfirmModal"
          >
            {{ t('cancel') }}
          </button>
          <button
            type="button"
            :disabled="confirmBusy || !confirmEmailMatches"
            class="fr-btn-danger h-9 rounded-lg px-3.5 text-xs font-medium disabled:opacity-40"
            @click="executeConfirmedAction"
          >
            {{ confirmAction === 'delete' ? t('deleteModalConfirm') : t('resetModalConfirm') }}
          </button>
        </div>
      </div>
    </div>
  </div>
</template>
