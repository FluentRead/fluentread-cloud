<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue';
import { useRoute, useRouter } from 'vue-router';
import {
  CheckCircle2,
  ChevronRight,
  Lock,
  LogOut,
  RefreshCw,
  Search,
  ShieldCheck,
  Trash2,
  X,
} from 'lucide-vue-next';
import {
  ApiError,
  api,
  type AdminUserDetail,
  type AdminUserSummary,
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
const loading = ref(true);

const selectedUser = ref<AdminUserDetail | null>(null);
const drawerLoading = ref(false);
const quotaMbInput = ref('1');
const savingQuota = ref(false);
const revoking = ref(false);
const toast = ref('');

const deleteModalOpen = ref(false);
const deleteConfirmInput = ref('');
const deleting = ref(false);

const totalPages = computed(() => Math.max(1, Math.ceil(total.value / limit)));

let searchTimer: number | undefined;
watch(search, () => {
  window.clearTimeout(searchTimer);
  searchTimer = window.setTimeout(() => {
    page.value = 1;
    loadUsers();
  }, 250);
});

function showToast(msg: string) {
  toast.value = msg;
  window.setTimeout(() => {
    if (toast.value === msg) toast.value = '';
  }, 3000);
}

async function loadUsers() {
  loading.value = true;
  try {
    const res = await api.listUsers({ q: search.value.trim(), page: page.value, limit });
    users.value = res.users;
    total.value = res.total;
    defaultQuota.value = res.default_quota;
  } catch (err) {
    if (err instanceof ApiError && err.status === 401) {
      await router.replace('/admin/login');
    }
  } finally {
    loading.value = false;
  }
}

async function inspectUser(userId: string) {
  drawerLoading.value = true;
  try {
    const detail = await api.getUserDetail(userId);
    selectedUser.value = detail;
    quotaMbInput.value = String(Number((detail.user.effective_quota_bytes / (1024 * 1024)).toFixed(2)));
  } catch (err) {
    if (err instanceof ApiError && err.status === 401) {
      await router.replace('/admin/login');
    }
  } finally {
    drawerLoading.value = false;
  }
}

async function saveQuota(quotaBytes: number | null) {
  if (!selectedUser.value || savingQuota.value) return;
  savingQuota.value = true;
  try {
    await api.updateUserQuota(selectedUser.value.user.id, quotaBytes);
    await Promise.all([inspectUser(selectedUser.value.user.id), loadUsers()]);
    showToast(t('drawerQuotaSaved'));
  } finally {
    savingQuota.value = false;
  }
}

function submitCustomQuota() {
  const mb = Number.parseFloat(quotaMbInput.value);
  if (!Number.isFinite(mb) || mb < 0.0625 || mb > 1024) return;
  void saveQuota(Math.round(mb * 1024 * 1024));
}

async function revokeSessions() {
  if (!selectedUser.value || revoking.value) return;
  revoking.value = true;
  try {
    await api.revokeUserSessions(selectedUser.value.user.id);
    await Promise.all([inspectUser(selectedUser.value.user.id), loadUsers()]);
    showToast(t('drawerRevokedToast'));
  } finally {
    revoking.value = false;
  }
}

async function confirmDeleteUser() {
  if (!selectedUser.value || deleting.value) return;
  if (deleteConfirmInput.value.trim().toLowerCase() !== selectedUser.value.user.email.toLowerCase()) return;
  deleting.value = true;
  try {
    await api.deleteUser(selectedUser.value.user.id);
    deleteModalOpen.value = false;
    deleteConfirmInput.value = '';
    selectedUser.value = null;
    await loadUsers();
    showToast(t('deletedToast'));
  } finally {
    deleting.value = false;
  }
}

function quotaColor(pct: number): string {
  if (pct >= 90) return 'var(--fr-danger)';
  if (pct >= 75) return 'var(--fr-warning)';
  return 'var(--fr-brand)';
}

onMounted(async () => {
  await loadUsers();
  const inspectId = typeof route.query.inspect === 'string' ? route.query.inspect : '';
  if (inspectId) {
    await inspectUser(inspectId);
  }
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

    <!-- Search & Action Bar -->
    <div class="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
      <div class="relative flex-1 sm:max-w-sm">
        <Search class="pointer-events-none absolute top-1/2 left-3 h-4 w-4 -translate-y-1/2" style="color: var(--fr-muted)" />
        <input
          v-model="search"
          type="search"
          class="fr-input h-10 w-full pr-3 pl-9 text-sm"
          :placeholder="t('usersSearchPlaceholder')"
        />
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
                <div class="font-medium" style="color: var(--fr-ink)">{{ u.email }}</div>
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
            :disabled="page <= 1"
            @click="page--; loadUsers()"
          >
            {{ t('prevPage') }}
          </button>
          <button
            type="button"
            class="fr-btn-secondary h-8 rounded-lg px-3 text-xs font-medium disabled:opacity-40"
            :disabled="page >= totalPages"
            @click="page++; loadUsers()"
          >
            {{ t('nextPage') }}
          </button>
        </div>
      </div>
    </div>

    <!-- Slide-Over User Inspector Drawer -->
    <div v-if="selectedUser || drawerLoading" class="fixed inset-0 z-50 flex justify-end bg-black/40" @click.self="selectedUser = null">
      <div
        class="flex h-full w-full max-w-lg flex-col overflow-y-auto border-l p-6"
        style="background: var(--fr-surface); border-color: var(--fr-line); box-shadow: var(--fr-shadow-lg)"
      >
        <div class="flex items-center justify-between">
          <h2 class="text-base font-semibold" style="color: var(--fr-ink)">{{ t('drawerTitle') }}</h2>
          <button
            type="button"
            class="fr-btn-secondary inline-flex h-8 w-8 items-center justify-center rounded-lg"
            :aria-label="t('close')"
            @click="selectedUser = null"
          >
            <X class="h-4 w-4" />
          </button>
        </div>

        <div v-if="drawerLoading && !selectedUser" class="py-12 text-center text-xs" style="color: var(--fr-muted)">
          {{ t('loading') }}
        </div>

        <div v-else-if="selectedUser" class="mt-4 space-y-5">
          <!-- Account Identity -->
          <div>
            <div class="text-sm font-semibold" style="color: var(--fr-ink)">{{ selectedUser.user.email }}</div>
            <div class="mt-0.5 font-mono text-xs" style="color: var(--fr-muted)">{{ selectedUser.user.id }}</div>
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
            <div class="flex items-center justify-between">
              <span class="text-xs font-semibold" style="color: var(--fr-ink)">{{ t('drawerQuotaTitle') }}</span>
              <span class="tabular-nums text-xs" style="color: var(--fr-muted)">
                {{ formatBytes(selectedUser.user.total_bytes) }} / {{ formatBytes(selectedUser.user.effective_quota_bytes) }}
              </span>
            </div>
            <div class="flex flex-wrap gap-1.5">
              <button
                v-for="mb in [1, 2, 5, 10]"
                :key="mb"
                type="button"
                class="fr-btn-secondary h-7 rounded-lg px-2.5 text-xs font-medium"
                @click="quotaMbInput = String(mb); saveQuota(mb * 1024 * 1024)"
              >
                {{ mb }} MB
              </button>
              <button
                v-if="selectedUser.user.custom_quota_bytes !== null"
                type="button"
                class="fr-btn-secondary h-7 rounded-lg px-2.5 text-xs font-medium"
                style="color: var(--fr-brand-strong)"
                @click="saveQuota(null)"
              >
                {{ t('drawerQuotaReset') }} ({{ formatBytes(defaultQuota) }})
              </button>
            </div>
            <form class="flex items-center gap-2" @submit.prevent="submitCustomQuota">
              <input
                v-model="quotaMbInput"
                type="number"
                step="0.25"
                min="0.0625"
                max="1024"
                class="fr-input h-9 w-28 px-2.5 font-mono text-xs"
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
          </div>

          <!-- Vault KDF Metadata -->
          <div v-if="selectedUser.user.vault_initialized" class="fr-card-soft space-y-1.5 p-4 text-xs">
            <div class="font-semibold" style="color: var(--fr-ink)">{{ t('drawerVaultMeta') }}</div>
            <div class="flex justify-between">
              <span style="color: var(--fr-muted)">Vault ID</span>
              <span class="font-mono">{{ selectedUser.vault_id }}</span>
            </div>
            <div class="flex justify-between">
              <span style="color: var(--fr-muted)">KDF</span>
              <span class="tabular-nums font-mono">{{ selectedUser.kdf_alg }} ({{ selectedUser.kdf_iterations.toLocaleString() }})</span>
            </div>
            <div class="flex justify-between">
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

          <!-- Active Sessions -->
          <div class="space-y-2">
            <div class="flex items-center justify-between">
              <span class="text-xs font-semibold" style="color: var(--fr-ink)">
                {{ t('drawerSessionsTitle') }} ({{ selectedUser.sessions.length }})
              </span>
              <button
                v-if="selectedUser.sessions.length > 0"
                type="button"
                :disabled="revoking"
                class="fr-btn-secondary inline-flex h-7 items-center gap-1 rounded-lg px-2.5 text-xs font-medium"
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
                class="flex items-center justify-between rounded-xl px-3 py-2 text-xs"
                style="background: var(--fr-surface-soft); border: 1px solid var(--fr-line)"
              >
                <div class="min-w-0">
                  <div class="truncate font-medium">{{ sess.device_name || 'Browser' }}</div>
                  <div class="text-[11px]" style="color: var(--fr-muted)">{{ sess.platform || 'extension' }}</div>
                </div>
                <span class="tabular-nums shrink-0 text-[11px]" style="color: var(--fr-muted)">
                  {{ formatTime(sess.last_used_at, locale, '') }}
                </span>
              </div>
            </div>
          </div>

          <!-- Danger Zone -->
          <div
            class="rounded-xl p-4"
            style="background: var(--fr-danger-soft); border: 1px solid color-mix(in srgb, var(--fr-danger) 24%, transparent)"
          >
            <div class="text-xs font-semibold" style="color: var(--fr-danger)">{{ t('drawerDangerTitle') }}</div>
            <p class="mt-1 text-xs leading-relaxed" style="color: var(--fr-muted)">
              {{ t('drawerDangerDesc') }}
            </p>
            <button
              type="button"
              class="fr-btn-danger mt-3 inline-flex h-9 items-center gap-1.5 rounded-lg px-3.5 text-xs font-medium"
              @click="deleteConfirmInput = ''; deleteModalOpen = true"
            >
              <Trash2 class="h-3.5 w-3.5" />
              <span>{{ t('drawerDeleteBtn') }}</span>
            </button>
          </div>
        </div>
      </div>
    </div>

    <!-- Typed-Email Delete Confirmation Modal -->
    <div
      v-if="deleteModalOpen && selectedUser"
      class="fixed inset-0 z-50 flex items-center justify-center bg-black/50 p-4"
      @click.self="deleteModalOpen = false"
    >
      <div class="fr-card w-full max-w-md p-6" style="box-shadow: var(--fr-shadow-lg)">
        <h3 class="text-base font-semibold" style="color: var(--fr-danger)">{{ t('deleteModalTitle') }}</h3>
        <p class="mt-2 text-xs leading-relaxed" style="color: var(--fr-muted)">
          {{ t('deleteModalPrompt', { email: selectedUser.user.email }) }}
        </p>
        <input
          v-model="deleteConfirmInput"
          type="email"
          class="fr-input mt-3 h-10 w-full px-3 text-sm"
          :placeholder="selectedUser.user.email"
        />
        <div class="mt-4 flex justify-end gap-2">
          <button
            type="button"
            class="fr-btn-secondary h-9 rounded-lg px-3.5 text-xs font-medium"
            @click="deleteModalOpen = false"
          >
            {{ t('cancel') }}
          </button>
          <button
            type="button"
            :disabled="deleting || deleteConfirmInput.trim().toLowerCase() !== selectedUser.user.email.toLowerCase()"
            class="fr-btn-danger h-9 rounded-lg px-3.5 text-xs font-medium disabled:opacity-40"
            @click="confirmDeleteUser"
          >
            {{ t('deleteModalConfirm') }}
          </button>
        </div>
      </div>
    </div>
  </div>
</template>
