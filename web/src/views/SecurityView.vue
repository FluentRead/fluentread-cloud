<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue';
import {
  AlertCircle,
  CheckCircle2,
  Info,
  Mail,
  RefreshCw,
  Send,
  Settings,
  Shield,
} from 'lucide-vue-next';
import {
  api,
  isAbortError,
  isUnauthorizedError,
  type AdminConfigSnapshot,
  type AuditLogEntry,
} from '@/lib/api';
import { formatBytes, formatTime } from '@/lib/format';
import { useI18n } from '@/lib/i18n';

const { t, locale } = useI18n();

type Tab = 'audit' | 'config' | 'mailer';
const activeTab = ref<Tab>('audit');

// Audit state
const auditEntries = ref<AuditLogEntry[]>([]);
const auditTotal = ref(0);
const auditPage = ref(1);
const auditLimit = 30;
const auditAction = ref('');
const auditStatus = ref('');
const auditLoading = ref(false);
const auditError = ref('');

// Config state
const configSnap = ref<AdminConfigSnapshot | null>(null);
const configLoading = ref(false);
const configError = ref('');

// Mailer test state
const testEmail = ref('');
const sendingMail = ref(false);
const mailResult = ref<{ ok: boolean; text: string } | null>(null);

// Request guards & abort controllers
let auditSeq = 0;
let auditAbort: AbortController | null = null;
let configSeq = 0;
let configAbort: AbortController | null = null;

const actionOptions = [
  '',
  'admin_login',
  'admin_logout',
  'admin_quota_update',
  'admin_suspend_user',
  'admin_unsuspend_user',
  'admin_revoke_session',
  'admin_revoke_sessions',
  'admin_reset_vault',
  'admin_delete_user',
  'admin_gc_run',
  'admin_wal_checkpoint',
  'admin_db_backup',
  'mailer_test',
  'auth_login',
  'otp_max_attempts',
  'refresh_token_reuse',
  'vault_init',
  'key_rewrap',
  'vault_reset',
  'account_delete',
];

const auditTotalPages = computed(() => Math.max(1, Math.ceil(auditTotal.value / auditLimit)));

const isNonProdMailer = computed(() => {
  const mode = configSnap.value?.mailer.mode;
  return mode === 'console' || mode === 'stub';
});

function auditStatusStyle(status: string): string {
  if (status === 'ok') {
    return 'background: var(--fr-success-soft); color: var(--fr-success)';
  }
  if (status === 'rate_limited') {
    return 'background: var(--fr-warning-soft); color: var(--fr-warning)';
  }
  return 'background: var(--fr-danger-soft); color: var(--fr-danger)';
}

function registrationModeLabel(mode?: string): string {
  if (!mode || mode === 'open') return t('regModeOpen');
  if (mode === 'allowlist') return t('regModeAllowlist');
  if (mode === 'closed') return t('regModeClosed');
  return mode;
}

async function loadAudit() {
  const seq = ++auditSeq;
  auditAbort?.abort();
  const ctrl = new AbortController();
  auditAbort = ctrl;

  auditLoading.value = true;
  auditError.value = '';
  try {
    const res = await api.listAudit(
      {
        action: auditAction.value || undefined,
        status: auditStatus.value || undefined,
        page: auditPage.value,
        limit: auditLimit,
      },
      ctrl.signal,
    );
    if (seq !== auditSeq) return;
    auditEntries.value = res.entries;
    auditTotal.value = res.total;
  } catch (err) {
    if (seq !== auditSeq || isAbortError(err) || isUnauthorizedError(err)) return;
    auditError.value = err instanceof Error && err.message ? err.message : t('errNetwork');
  } finally {
    if (seq === auditSeq) {
      auditLoading.value = false;
    }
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

function goAuditPage(nextPage: number) {
  if (auditLoading.value || nextPage < 1 || nextPage > auditTotalPages.value) return;
  auditPage.value = nextPage;
  void loadAudit();
}

async function handleSendTestEmail() {
  if (!testEmail.value.trim() || sendingMail.value) return;
  sendingMail.value = true;
  mailResult.value = null;
  try {
    const res = await api.sendTestEmail(testEmail.value.trim());
    mailResult.value = {
      ok: true,
      text: t('mailerSentOk', { mode: res.mailer_mode }),
    };
    await loadAudit();
  } catch (err) {
    if (isUnauthorizedError(err)) return;
    mailResult.value = {
      ok: false,
      text: err instanceof Error && err.message ? err.message : t('errNetwork'),
    };
  } finally {
    sendingMail.value = false;
  }
}

watch([auditAction, auditStatus], () => {
  auditPage.value = 1;
  void loadAudit();
});

onMounted(() => {
  void Promise.all([loadAudit(), loadConfig()]);
});

onUnmounted(() => {
  auditAbort?.abort();
  configAbort?.abort();
});
</script>

<template>
  <div class="space-y-5">
    <!-- Segmented Tabs -->
    <div
      class="inline-flex rounded-xl p-1"
      style="background: var(--fr-surface); border: 1px solid var(--fr-line)"
      role="tablist"
    >
      <button
        type="button"
        role="tab"
        :aria-selected="activeTab === 'audit'"
        class="inline-flex h-9 items-center gap-1.5 rounded-lg px-3.5 text-xs font-medium"
        :style="
          activeTab === 'audit'
            ? 'background: var(--fr-brand-soft); color: var(--fr-brand-on-soft)'
            : 'color: var(--fr-muted)'
        "
        @click="activeTab = 'audit'"
      >
        <Shield class="h-3.5 w-3.5" />
        <span>{{ t('tabAudit') }}</span>
      </button>
      <button
        type="button"
        role="tab"
        :aria-selected="activeTab === 'config'"
        class="inline-flex h-9 items-center gap-1.5 rounded-lg px-3.5 text-xs font-medium"
        :style="
          activeTab === 'config'
            ? 'background: var(--fr-brand-soft); color: var(--fr-brand-on-soft)'
            : 'color: var(--fr-muted)'
        "
        @click="activeTab = 'config'"
      >
        <Settings class="h-3.5 w-3.5" />
        <span>{{ t('tabConfig') }}</span>
      </button>
      <button
        type="button"
        role="tab"
        :aria-selected="activeTab === 'mailer'"
        class="inline-flex h-9 items-center gap-1.5 rounded-lg px-3.5 text-xs font-medium"
        :style="
          activeTab === 'mailer'
            ? 'background: var(--fr-brand-soft); color: var(--fr-brand-on-soft)'
            : 'color: var(--fr-muted)'
        "
        @click="activeTab = 'mailer'"
      >
        <Mail class="h-3.5 w-3.5" />
        <span>{{ t('tabMailer') }}</span>
      </button>
    </div>

    <!-- TAB 1: Audit Log -->
    <section v-if="activeTab === 'audit'" class="space-y-4">
      <div
        v-if="auditError"
        class="flex flex-wrap items-center justify-between gap-3 rounded-2xl px-4 py-3 text-xs"
        style="background: var(--fr-danger-soft); color: var(--fr-danger); border: 1px solid color-mix(in srgb, var(--fr-danger) 24%, transparent)"
        role="alert"
      >
        <div class="flex items-center gap-2">
          <AlertCircle class="h-4 w-4 shrink-0" />
          <span>{{ t('errLoadFailed', { msg: auditError }) }}</span>
        </div>
        <button
          type="button"
          class="fr-btn-secondary inline-flex h-8 items-center gap-1.5 rounded-lg px-3 text-xs font-medium"
          :disabled="auditLoading"
          @click="loadAudit"
        >
          <RefreshCw class="h-3.5 w-3.5" :class="{ 'animate-spin': auditLoading }" />
          <span>{{ t('retry') }}</span>
        </button>
      </div>

      <div class="fr-card overflow-hidden">
        <div class="flex flex-wrap items-center justify-between gap-3 border-b p-4" style="border-color: var(--fr-line)">
          <div class="flex flex-wrap items-center gap-2">
            <select
              v-model="auditAction"
              class="fr-input h-9 px-3 text-xs font-medium"
              aria-label="Filter audit action"
            >
              <option value="">{{ t('auditFilterAll') }}</option>
              <option v-for="act in actionOptions.slice(1)" :key="act" :value="act">
                {{ act }}
              </option>
            </select>
            <select
              v-model="auditStatus"
              class="fr-input h-9 px-3 text-xs font-medium"
              aria-label="Filter audit status"
            >
              <option value="">{{ t('auditStatusAll') }}</option>
              <option value="ok">{{ t('auditStatusOk') }}</option>
              <option value="failed">{{ t('auditStatusFailed') }}</option>
              <option value="rate_limited">{{ t('auditStatusRateLimited') }}</option>
            </select>
            <span class="tabular-nums text-xs" style="color: var(--fr-muted)">({{ auditTotal }})</span>
          </div>
          <button
            type="button"
            class="fr-btn-secondary inline-flex h-9 items-center gap-1.5 rounded-lg px-3 text-xs font-medium"
            :disabled="auditLoading"
            @click="loadAudit"
          >
            <RefreshCw class="h-3.5 w-3.5" :class="{ 'animate-spin': auditLoading }" />
            <span>{{ t('refresh') }}</span>
          </button>
        </div>

        <div v-if="auditLoading && auditEntries.length === 0" class="p-10 text-center text-xs" style="color: var(--fr-muted)">
          {{ t('loading') }}
        </div>

        <div v-else-if="auditEntries.length === 0" class="p-10 text-center text-xs" style="color: var(--fr-muted)">
          {{ t('auditEmpty') }}
        </div>

        <ul v-else class="fr-divide">
          <li
            v-for="entry in auditEntries"
            :key="entry.id"
            class="flex flex-col gap-1.5 px-4 py-3 text-xs sm:flex-row sm:items-center sm:justify-between"
          >
            <div class="flex flex-wrap items-center gap-2">
              <span
                class="rounded-md px-1.5 py-0.5 font-mono text-[11px] font-medium"
                :style="auditStatusStyle(entry.status)"
              >
                {{ entry.status }}
              </span>
              <span
                class="rounded-md px-1.5 py-0.5 font-mono text-[11px]"
                style="background: var(--fr-surface-soft); color: var(--fr-muted)"
              >
                {{ entry.actor }}
              </span>
              <span class="font-mono font-semibold" style="color: var(--fr-ink)">{{ entry.action }}</span>
              <span v-if="entry.target" class="font-mono" style="color: var(--fr-muted)">{{ entry.target }}</span>
              <span v-if="entry.detail" style="color: var(--fr-muted)">— {{ entry.detail }}</span>
            </div>
            <span class="tabular-nums shrink-0 text-[11px]" style="color: var(--fr-muted)">
              {{ formatTime(entry.created_at, locale, '') }}
            </span>
          </li>
        </ul>

        <!-- Audit Log Pagination -->
        <div
          v-if="auditTotalPages > 1"
          class="flex items-center justify-between border-t px-4 py-3 text-xs"
          style="border-color: var(--fr-line); color: var(--fr-muted)"
        >
          <span class="tabular-nums">{{ t('pageInfo', { page: auditPage, total: auditTotalPages }) }}</span>
          <div class="flex items-center gap-2">
            <button
              type="button"
              class="fr-btn-secondary h-8 rounded-lg px-3 text-xs font-medium disabled:opacity-40"
              :disabled="auditLoading || auditPage <= 1"
              @click="goAuditPage(auditPage - 1)"
            >
              {{ t('prevPage') }}
            </button>
            <button
              type="button"
              class="fr-btn-secondary h-8 rounded-lg px-3 text-xs font-medium disabled:opacity-40"
              :disabled="auditLoading || auditPage >= auditTotalPages"
              @click="goAuditPage(auditPage + 1)"
            >
              {{ t('nextPage') }}
            </button>
          </div>
        </div>
      </div>
    </section>

    <!-- TAB 2: Read-Only Sanitized Runtime Config -->
    <section v-if="activeTab === 'config'" class="space-y-4">
      <div
        v-if="configError"
        class="flex flex-wrap items-center justify-between gap-3 rounded-2xl px-4 py-3 text-xs"
        style="background: var(--fr-danger-soft); color: var(--fr-danger); border: 1px solid color-mix(in srgb, var(--fr-danger) 24%, transparent)"
        role="alert"
      >
        <div class="flex items-center gap-2">
          <AlertCircle class="h-4 w-4 shrink-0" />
          <span>{{ t('errLoadFailed', { msg: configError }) }}</span>
        </div>
        <button
          type="button"
          class="fr-btn-secondary inline-flex h-8 items-center gap-1.5 rounded-lg px-3 text-xs font-medium"
          :disabled="configLoading"
          @click="loadConfig"
        >
          <RefreshCw class="h-3.5 w-3.5" :class="{ 'animate-spin': configLoading }" />
          <span>{{ t('retry') }}</span>
        </button>
      </div>

      <div v-if="configLoading && !configSnap" class="fr-card p-10 text-center text-xs" style="color: var(--fr-muted)">
        {{ t('loading') }}
      </div>

      <template v-else-if="configSnap">
        <div class="flex items-center justify-between gap-2">
          <p class="text-xs" style="color: var(--fr-muted)">{{ t('configReadonlyHint') }}</p>
          <button
            type="button"
            class="fr-btn-secondary inline-flex h-8 shrink-0 items-center gap-1.5 rounded-lg px-2.5 text-xs font-medium"
            :disabled="configLoading"
            @click="loadConfig"
          >
            <RefreshCw class="h-3.5 w-3.5" :class="{ 'animate-spin': configLoading }" />
            <span>{{ t('refresh') }}</span>
          </button>
        </div>

        <div class="grid grid-cols-1 gap-4 md:grid-cols-2">
          <!-- Runtime -->
          <div class="fr-card p-5">
            <h3 class="text-xs font-semibold uppercase tracking-wide" style="color: var(--fr-muted)">
              {{ t('configRuntime') }}
            </h3>
            <dl class="mt-3 space-y-2.5 text-xs">
              <div class="flex justify-between gap-2">
                <dt style="color: var(--fr-muted)">APP_ENV</dt>
                <dd class="font-mono font-medium">{{ configSnap.runtime.env }}</dd>
              </div>
              <div class="flex justify-between gap-2">
                <dt style="color: var(--fr-muted)">PUBLIC_URL</dt>
                <dd class="truncate font-mono font-medium">{{ configSnap.runtime.public_url || '—' }}</dd>
              </div>
              <div class="flex justify-between gap-2">
                <dt style="color: var(--fr-muted)">HTTP_ADDR</dt>
                <dd class="font-mono font-medium">{{ configSnap.runtime.http_addr }}</dd>
              </div>
              <div class="flex justify-between gap-2">
                <dt style="color: var(--fr-muted)">REGISTRATION_MODE</dt>
                <dd class="font-medium">{{ registrationModeLabel(configSnap.runtime.registration_mode) }}</dd>
              </div>
              <div class="flex justify-between gap-2">
                <dt style="color: var(--fr-muted)">{{ t('configShowAdminLink') }}</dt>
                <dd class="font-medium">
                  {{ configSnap.runtime.show_admin_link === false ? t('configHidden') : t('configVisible') }}
                </dd>
              </div>
              <div
                v-if="typeof configSnap.runtime.allowed_emails_count === 'number'"
                class="flex justify-between gap-2"
              >
                <dt style="color: var(--fr-muted)">{{ t('configAllowedEmails') }}</dt>
                <dd class="tabular-nums font-mono font-medium">{{ configSnap.runtime.allowed_emails_count }}</dd>
              </div>
              <div class="flex flex-col gap-1.5">
                <dt style="color: var(--fr-muted)">{{ t('configAllowedDomains') }}</dt>
                <dd class="flex flex-wrap gap-1.5">
                  <template v-if="configSnap.runtime.allowed_email_domains && configSnap.runtime.allowed_email_domains.length > 0">
                    <span
                      v-for="domain in configSnap.runtime.allowed_email_domains"
                      :key="domain"
                      class="rounded-md px-2 py-0.5 font-mono text-[11px]"
                      style="background: var(--fr-surface-soft); border: 1px solid var(--fr-line); color: var(--fr-ink)"
                    >
                      {{ domain }}
                    </span>
                  </template>
                  <span v-else class="font-mono text-[11px]" style="color: var(--fr-muted)">{{ t('none') }}</span>
                </dd>
              </div>
              <div class="flex justify-between gap-2">
                <dt style="color: var(--fr-muted)">SQLite</dt>
                <dd class="text-right font-mono">{{ configSnap.runtime.db_dsn_kind }}</dd>
              </div>
              <div class="flex justify-between gap-2">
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
              <div class="flex flex-col gap-1.5">
                <dt style="color: var(--fr-muted)">CORS Origins</dt>
                <dd class="flex flex-wrap gap-1.5">
                  <template v-if="configSnap.network.cors_origins && configSnap.network.cors_origins.length > 0">
                    <span
                      v-for="origin in configSnap.network.cors_origins"
                      :key="origin"
                      class="max-w-full truncate rounded-md px-2 py-0.5 font-mono text-[11px]"
                      style="background: var(--fr-surface-soft); border: 1px solid var(--fr-line); color: var(--fr-ink)"
                    >
                      {{ origin }}
                    </span>
                  </template>
                  <span v-else class="font-mono text-[11px]" style="color: var(--fr-muted)">{{ t('none') }}</span>
                </dd>
              </div>
              <div class="flex flex-col gap-1.5">
                <dt style="color: var(--fr-muted)">{{ t('configTrustedProxies') }}</dt>
                <dd class="flex flex-wrap gap-1.5">
                  <template v-if="configSnap.network.trusted_proxies && configSnap.network.trusted_proxies.length > 0">
                    <span
                      v-for="cidr in configSnap.network.trusted_proxies"
                      :key="cidr"
                      class="rounded-md px-2 py-0.5 font-mono text-[11px]"
                      style="background: var(--fr-surface-soft); border: 1px solid var(--fr-line); color: var(--fr-ink)"
                    >
                      {{ cidr }}
                    </span>
                  </template>
                  <span v-else class="font-mono text-[11px]" style="color: var(--fr-muted)">{{ t('postureDirect') }}</span>
                </dd>
              </div>
            </dl>
          </div>
        </div>
      </template>
    </section>

    <!-- TAB 3: Test Mailer -->
    <section v-if="activeTab === 'mailer'" class="fr-card max-w-xl p-6">
      <h2 class="text-sm font-semibold">{{ t('mailerTestTitle') }}</h2>
      <p class="mt-1 text-xs leading-relaxed" style="color: var(--fr-muted)">
        {{ t('mailerTestDesc') }}
      </p>

      <div
        v-if="configSnap"
        class="fr-card-soft mt-4 flex flex-wrap gap-x-6 gap-y-2 px-4 py-3 text-xs"
      >
        <div>
          <span style="color: var(--fr-muted)">{{ t('mailerModeLabel') }}: </span>
          <span class="font-mono font-semibold uppercase">{{ configSnap.mailer.mode }}</span>
        </div>
        <div class="min-w-0 truncate">
          <span style="color: var(--fr-muted)">{{ t('mailerFromLabel') }}: </span>
          <span class="font-mono">{{ configSnap.mailer.from }}</span>
        </div>
      </div>

      <!-- Subtle note for console / stub mailer -->
      <div
        v-if="configSnap && isNonProdMailer"
        class="mt-3 flex items-start gap-2 rounded-xl px-3.5 py-2.5 text-xs leading-relaxed"
        style="background: var(--fr-warning-soft); color: var(--fr-warning)"
      >
        <Info class="mt-0.5 h-4 w-4 shrink-0" />
        <span>{{ t('mailerConsoleNote', { mode: configSnap.mailer.mode }) }}</span>
      </div>

      <form class="mt-4 flex flex-col gap-2.5 sm:flex-row" @submit.prevent="handleSendTestEmail">
        <input
          v-model="testEmail"
          type="email"
          required
          class="fr-input h-10 flex-1 px-3.5 text-sm"
          :placeholder="t('mailerToPlaceholder')"
        />
        <button
          type="submit"
          :disabled="sendingMail || !testEmail.trim()"
          class="fr-btn-primary inline-flex h-10 shrink-0 items-center justify-center gap-1.5 rounded-xl px-4 text-xs font-medium"
        >
          <Send class="h-3.5 w-3.5" />
          <span>{{ sendingMail ? t('mailerSending') : t('mailerSendBtn') }}</span>
        </button>
      </form>

      <div
        v-if="mailResult"
        class="mt-4 flex items-center gap-2 rounded-xl px-3.5 py-2.5 text-xs font-medium"
        :style="
          mailResult.ok
            ? 'background: var(--fr-success-soft); color: var(--fr-success)'
            : 'background: var(--fr-danger-soft); color: var(--fr-danger)'
        "
        role="status"
      >
        <CheckCircle2 v-if="mailResult.ok" class="h-4 w-4 shrink-0" />
        <AlertCircle v-else class="h-4 w-4 shrink-0" />
        <span>{{ mailResult.text }}</span>
      </div>
    </section>
  </div>
</template>
