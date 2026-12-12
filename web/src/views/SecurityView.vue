<script setup lang="ts">
import { onMounted, ref, watch } from 'vue';
import { useRouter } from 'vue-router';
import {
  AlertCircle,
  CheckCircle2,
  Mail,
  RefreshCw,
  Send,
  Settings,
  Shield,
} from 'lucide-vue-next';
import {
  ApiError,
  api,
  type AdminConfigSnapshot,
  type AuditLogEntry,
} from '@/lib/api';
import { formatBytes, formatTime } from '@/lib/format';
import { useI18n } from '@/lib/i18n';

const { t, locale } = useI18n();
const router = useRouter();

type Tab = 'audit' | 'config' | 'mailer';
const activeTab = ref<Tab>('audit');

// Audit state
const auditEntries = ref<AuditLogEntry[]>([]);
const auditTotal = ref(0);
const auditAction = ref('');
const auditLoading = ref(false);

// Config state
const configSnap = ref<AdminConfigSnapshot | null>(null);

// Mailer test state
const testEmail = ref('');
const sendingMail = ref(false);
const mailResult = ref<{ ok: boolean; text: string } | null>(null);

const actionOptions = [
  '',
  'admin_login',
  'admin_logout',
  'admin_quota_update',
  'admin_revoke_sessions',
  'admin_delete_user',
  'admin_gc_run',
  'mailer_test',
  'auth_login',
  'vault_reset',
  'account_delete',
];

async function loadAudit() {
  auditLoading.value = true;
  try {
    const res = await api.listAudit({ action: auditAction.value, page: 1, limit: 40 });
    auditEntries.value = res.entries;
    auditTotal.value = res.total;
  } catch (err) {
    if (err instanceof ApiError && err.status === 401) {
      await router.replace('/admin/login');
    }
  } finally {
    auditLoading.value = false;
  }
}

async function loadConfig() {
  try {
    configSnap.value = await api.getConfig();
  } catch (err) {
    if (err instanceof ApiError && err.status === 401) {
      await router.replace('/admin/login');
    }
  }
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
    mailResult.value = {
      ok: false,
      text: err instanceof Error ? err.message : 'Failed',
    };
  } finally {
    sendingMail.value = false;
  }
}

watch(auditAction, loadAudit);

onMounted(() => {
  void Promise.all([loadAudit(), loadConfig()]);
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
    <section v-if="activeTab === 'audit'" class="fr-card overflow-hidden">
      <div class="flex flex-wrap items-center justify-between gap-3 border-b p-4" style="border-color: var(--fr-line)">
        <div class="flex items-center gap-2">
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

      <div v-if="auditEntries.length === 0" class="p-10 text-center text-xs" style="color: var(--fr-muted)">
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
              :style="
                entry.status === 'ok'
                  ? 'background: var(--fr-success-soft); color: var(--fr-success)'
                  : 'background: var(--fr-danger-soft); color: var(--fr-danger)'
              "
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
    </section>

    <!-- TAB 2: Read-Only Sanitized Runtime Config -->
    <section v-if="activeTab === 'config' && configSnap" class="space-y-4">
      <p class="text-xs" style="color: var(--fr-muted)">{{ t('configReadonlyHint') }}</p>

      <div class="grid grid-cols-1 gap-4 md:grid-cols-2">
        <div class="fr-card p-5">
          <h3 class="text-xs font-semibold uppercase tracking-wide" style="color: var(--fr-muted)">
            {{ t('configRuntime') }}
          </h3>
          <dl class="mt-3 space-y-2 text-xs">
            <div class="flex justify-between gap-2">
              <dt style="color: var(--fr-muted)">APP_ENV</dt>
              <dd class="font-mono font-medium">{{ configSnap.runtime.env }}</dd>
            </div>
            <div class="flex justify-between gap-2">
              <dt style="color: var(--fr-muted)">HTTP_ADDR</dt>
              <dd class="font-mono font-medium">{{ configSnap.runtime.http_addr }}</dd>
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

        <div class="fr-card p-5">
          <h3 class="text-xs font-semibold uppercase tracking-wide" style="color: var(--fr-muted)">
            {{ t('configQuotas') }}
          </h3>
          <dl class="mt-3 space-y-2 text-xs">
            <div class="flex justify-between gap-2">
              <dt style="color: var(--fr-muted)">MAX_USER_STORAGE_BYTES</dt>
              <dd class="tabular-nums font-mono font-medium">{{ formatBytes(configSnap.quotas.max_user_storage_bytes) }}</dd>
            </div>
            <div class="flex justify-between gap-2">
              <dt style="color: var(--fr-muted)">MAX_PAYLOAD_BYTES</dt>
              <dd class="tabular-nums font-mono font-medium">{{ formatBytes(configSnap.quotas.max_payload_bytes) }}</dd>
            </div>
            <div class="flex justify-between gap-2">
              <dt style="color: var(--fr-muted)">MAX_SNAPSHOTS_PER_SLOT</dt>
              <dd class="tabular-nums font-mono font-medium">{{ configSnap.quotas.max_snapshots_per_slot }}</dd>
            </div>
            <div class="flex justify-between gap-2">
              <dt style="color: var(--fr-muted)">MAX_SESSIONS_PER_USER</dt>
              <dd class="tabular-nums font-mono font-medium">{{ configSnap.quotas.max_sessions_per_user }}</dd>
            </div>
          </dl>
        </div>

        <div class="fr-card p-5">
          <h3 class="text-xs font-semibold uppercase tracking-wide" style="color: var(--fr-muted)">
            {{ t('configRateLimits') }}
          </h3>
          <dl class="mt-3 space-y-2 text-xs">
            <div class="flex justify-between gap-2">
              <dt style="color: var(--fr-muted)">Auth IP RPM</dt>
              <dd class="tabular-nums font-mono font-medium">{{ configSnap.rate_limits.auth_ip_rpm }}/min</dd>
            </div>
            <div class="flex justify-between gap-2">
              <dt style="color: var(--fr-muted)">Sync User RPM</dt>
              <dd class="tabular-nums font-mono font-medium">{{ configSnap.rate_limits.sync_user_rpm }}/min</dd>
            </div>
            <div class="flex justify-between gap-2">
              <dt style="color: var(--fr-muted)">OTP Cooldown</dt>
              <dd class="tabular-nums font-mono font-medium">{{ configSnap.rate_limits.otp_email_cooldown_s }}s</dd>
            </div>
            <div class="flex justify-between gap-2">
              <dt style="color: var(--fr-muted)">OTP Max / Hour</dt>
              <dd class="tabular-nums font-mono font-medium">{{ configSnap.rate_limits.otp_email_max_hour }}/hr</dd>
            </div>
          </dl>
        </div>

        <div class="fr-card p-5">
          <h3 class="text-xs font-semibold uppercase tracking-wide" style="color: var(--fr-muted)">
            {{ t('configSecrets') }}
          </h3>
          <dl class="mt-3 space-y-2 text-xs">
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
            <div class="flex justify-between gap-2">
              <dt style="color: var(--fr-muted)">CORS Origins</dt>
              <dd class="tabular-nums font-mono">{{ configSnap.network.cors_origins.length }}</dd>
            </div>
          </dl>
        </div>
      </div>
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
