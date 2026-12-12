<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue';
import {
  AlertCircle,
  AlertTriangle,
  Check,
  Copy,
  HardDrive,
  Laptop,
  Lock,
  RefreshCw,
  Settings2,
  ShieldCheck,
  UploadCloud,
  UserCheck,
} from 'lucide-vue-next';
import BrandMark from '@/components/BrandMark.vue';
import TopUtilities from '@/components/TopUtilities.vue';
import ZkStrip from '@/components/ZkStrip.vue';
import { api, isAbortError, type PublicInfo } from '@/lib/api';
import { formatBytes } from '@/lib/format';
import { useI18n } from '@/lib/i18n';

const { t } = useI18n();
const info = ref<PublicInfo | null>(null);
const statusState = ref<'loading' | 'online' | 'offline'>('loading');
const loadError = ref('');
const copied = ref(false);
const copyError = ref(false);

let copyTimer: number | undefined;
let fetchAbort: AbortController | null = null;
let fetchSeq = 0;

const endpointUrl = computed(() => {
  if (info.value?.public_url) return info.value.public_url;
  if (typeof window !== 'undefined') return window.location.origin;
  return 'https://cloud.example.com';
});

const showAdminLink = computed(() => {
  if (!info.value?.admin_enabled) return false;
  return info.value.show_admin_link !== false;
});

const isDevEnv = computed(() => Boolean(info.value && info.value.env !== 'prod'));

const registrationBadge = computed(() => {
  const mode = info.value?.registration_mode;
  if (!mode || mode === 'open') return '';
  if (mode === 'allowlist') return t('regModeAllowlist');
  if (mode === 'closed') return t('regModeClosed');
  return mode;
});

async function loadInfo() {
  const seq = ++fetchSeq;
  fetchAbort?.abort();
  const ctrl = new AbortController();
  fetchAbort = ctrl;

  statusState.value = 'loading';
  loadError.value = '';
  try {
    const res = await api.getPublicInfo(ctrl.signal);
    if (seq !== fetchSeq) return;
    info.value = res;
    statusState.value = 'online';
  } catch (err) {
    if (seq !== fetchSeq || isAbortError(err)) return;
    statusState.value = 'offline';
    loadError.value = err instanceof Error && err.message ? err.message : t('errNetwork');
  }
}

function fallbackCopyText(text: string): boolean {
  if (typeof document === 'undefined') return false;
  const textarea = document.createElement('textarea');
  textarea.value = text;
  textarea.setAttribute('readonly', '');
  textarea.style.position = 'fixed';
  textarea.style.top = '-9999px';
  textarea.style.left = '-9999px';
  textarea.style.opacity = '0';
  document.body.appendChild(textarea);
  textarea.focus();
  textarea.select();
  let ok = false;
  try {
    ok = document.execCommand('copy');
  } catch {
    ok = false;
  } finally {
    document.body.removeChild(textarea);
  }
  return ok;
}

async function copyEndpoint() {
  const text = endpointUrl.value;
  let ok = false;
  try {
    if (typeof navigator !== 'undefined' && navigator.clipboard?.writeText) {
      await navigator.clipboard.writeText(text);
      ok = true;
    } else {
      ok = fallbackCopyText(text);
    }
  } catch {
    ok = fallbackCopyText(text);
  }

  window.clearTimeout(copyTimer);
  copied.value = ok;
  copyError.value = !ok;
  copyTimer = window.setTimeout(() => {
    copied.value = false;
    copyError.value = false;
  }, 1800);
}

onMounted(() => {
  void loadInfo();
});

onUnmounted(() => {
  fetchAbort?.abort();
  window.clearTimeout(copyTimer);
});
</script>

<template>
  <div class="min-h-screen" style="background: var(--fr-canvas); color: var(--fr-ink)">
    <!-- Top Header -->
    <header
      class="border-b"
      style="background: var(--fr-surface); border-color: var(--fr-line)"
    >
      <div class="mx-auto flex h-16 max-w-4xl items-center justify-between px-4 sm:px-6">
        <div class="flex min-w-0 items-center gap-2.5">
          <BrandMark size="sm" />
          <div class="min-w-0">
            <div class="truncate text-sm font-semibold" style="color: var(--fr-ink)">
              {{ info?.site_name || 'FluentRead Cloud' }}
            </div>
            <div class="truncate text-[11px]" style="color: var(--fr-muted)">
              {{ t('brandSub') }}
            </div>
          </div>
        </div>

        <div class="flex shrink-0 items-center gap-2">
          <router-link
            v-if="showAdminLink"
            to="/admin"
            class="fr-btn-secondary inline-flex h-9 items-center gap-1.5 rounded-lg px-3 text-xs font-medium no-underline"
          >
            <Settings2 class="h-3.5 w-3.5" style="color: var(--fr-brand)" />
            <span>{{ t('adminConsole') }}</span>
          </router-link>
          <TopUtilities />
        </div>
      </div>
    </header>

    <!-- Main Centered Portal -->
    <main class="mx-auto max-w-4xl space-y-5 px-4 py-8 sm:px-6 sm:py-10">
      <!-- Offline Error Banner -->
      <div
        v-if="statusState === 'offline'"
        class="flex flex-wrap items-center justify-between gap-3 rounded-2xl px-4 py-3 text-xs"
        style="background: var(--fr-danger-soft); color: var(--fr-danger); border: 1px solid color-mix(in srgb, var(--fr-danger) 24%, transparent)"
        role="alert"
      >
        <div class="flex items-center gap-2">
          <AlertCircle class="h-4 w-4 shrink-0" />
          <span>{{ t('portalOfflineDesc') }} ({{ loadError }})</span>
        </div>
        <button
          type="button"
          class="fr-btn-secondary inline-flex h-8 items-center gap-1.5 rounded-lg px-3 text-xs font-medium"
          @click="loadInfo"
        >
          <RefreshCw class="h-3.5 w-3.5" />
          <span>{{ t('retry') }}</span>
        </button>
      </div>

      <!-- Hero Card -->
      <section class="fr-card p-6 sm:p-8">
        <div class="flex flex-wrap items-center gap-2">
          <!-- Honest Status Pill -->
          <span
            v-if="statusState === 'online'"
            class="inline-flex items-center gap-1.5 rounded-full px-2.5 py-1 text-xs font-medium"
            style="background: var(--fr-success-soft); color: var(--fr-success)"
          >
            <span class="h-2 w-2 rounded-full" style="background: var(--fr-success-dot)" />
            {{ t('statusOnline') }}
          </span>
          <span
            v-else-if="statusState === 'offline'"
            class="inline-flex items-center gap-1.5 rounded-full px-2.5 py-1 text-xs font-medium"
            style="background: var(--fr-danger-soft); color: var(--fr-danger)"
          >
            <AlertCircle class="h-3 w-3" />
            {{ t('statusOffline') }}
          </span>
          <span
            v-else
            class="inline-flex items-center gap-1.5 rounded-full px-2.5 py-1 text-xs font-medium"
            style="background: var(--fr-surface-soft); color: var(--fr-muted); border: 1px solid var(--fr-line)"
          >
            <RefreshCw class="h-3 w-3 animate-spin" />
            {{ t('statusChecking') }}
          </span>

          <span
            class="inline-flex items-center gap-1 rounded-full px-2.5 py-1 text-xs font-medium"
            style="background: var(--fr-brand-soft); color: var(--fr-brand-on-soft)"
          >
            <Lock class="h-3 w-3" />
            {{ t('zkBadge') }}
          </span>

          <!-- Clear Amber DEV Badge (hidden in prod) -->
          <span
            v-if="isDevEnv && info"
            class="inline-flex items-center gap-1 rounded-full px-2.5 py-1 text-xs font-semibold uppercase"
            style="background: var(--fr-warning-soft); color: var(--fr-warning)"
          >
            <AlertTriangle class="h-3 w-3" />
            {{ info.env }}
          </span>

          <!-- Compact Registration Policy Badge when restricted -->
          <span
            v-if="registrationBadge"
            class="inline-flex items-center gap-1 rounded-full px-2.5 py-1 text-xs font-medium"
            style="background: var(--fr-info-soft); color: var(--fr-info)"
          >
            <UserCheck class="h-3 w-3" />
            {{ registrationBadge }}
          </span>

          <!-- Clean Version Pill (no redundant "· prod" clutter) -->
          <span
            v-if="info"
            class="tabular-nums rounded-full px-2.5 py-1 text-xs font-medium"
            style="background: var(--fr-surface-soft); color: var(--fr-muted); border: 1px solid var(--fr-line)"
          >
            v{{ info.version }}
          </span>
        </div>

        <h1 class="mt-4 text-2xl font-semibold tracking-tight sm:text-3xl" style="color: var(--fr-ink)">
          {{ t('portalTitle') }}
        </h1>
        <p class="mt-2 max-w-2xl text-sm leading-relaxed" style="color: var(--fr-muted)">
          {{ t('portalDesc') }}
        </p>

        <!-- Copyable Endpoint -->
        <div class="mt-6">
          <label class="block text-xs font-medium" style="color: var(--fr-muted)">
            {{ t('endpointLabel') }}
          </label>
          <div class="mt-1.5 flex flex-col gap-2 sm:flex-row">
            <div
              class="flex h-11 flex-1 items-center overflow-x-auto rounded-xl px-3.5 font-mono text-sm select-all"
              style="background: var(--fr-surface-soft); border: 1px solid var(--fr-line); color: var(--fr-ink)"
            >
              {{ endpointUrl }}
            </div>
            <button
              type="button"
              class="fr-btn-primary inline-flex h-11 shrink-0 items-center justify-center gap-2 rounded-xl px-4 text-sm font-medium"
              @click="copyEndpoint"
            >
              <Check v-if="copied" class="h-4 w-4" />
              <Copy v-else class="h-4 w-4" />
              <span>{{ copied ? t('copied') : t('copy') }}</span>
            </button>
          </div>
          <p v-if="copyError" class="mt-1.5 text-xs" style="color: var(--fr-danger)" role="status">
            {{ t('copyFailed') }}
          </p>
          <p v-else class="mt-1.5 text-xs" style="color: var(--fr-muted)">
            {{ t('endpointHint') }}
          </p>
        </div>

        <!-- Visual Zero-Knowledge Pipeline -->
        <div class="mt-6">
          <ZkStrip />
        </div>
      </section>

      <!-- Quota & Limits Squircle Tiles -->
      <section class="grid grid-cols-1 gap-4 sm:grid-cols-3">
        <div class="fr-card flex items-center gap-3.5 p-4">
          <div
            class="flex h-11 w-11 shrink-0 items-center justify-center rounded-xl"
            style="background: var(--fr-brand-soft); color: var(--fr-brand)"
          >
            <HardDrive class="h-5 w-5" />
          </div>
          <div class="min-w-0">
            <div class="text-xs" style="color: var(--fr-muted)">{{ t('limitStorage') }}</div>
            <div class="tabular-nums text-lg font-semibold" style="color: var(--fr-ink)">
              {{ info ? formatBytes(info.limits.max_user_storage_bytes) : '—' }}
            </div>
          </div>
        </div>

        <div class="fr-card flex items-center gap-3.5 p-4">
          <div
            class="flex h-11 w-11 shrink-0 items-center justify-center rounded-xl"
            style="background: var(--fr-info-soft); color: var(--fr-info)"
          >
            <UploadCloud class="h-5 w-5" />
          </div>
          <div class="min-w-0">
            <div class="text-xs" style="color: var(--fr-muted)">{{ t('limitPayload') }}</div>
            <div class="tabular-nums text-lg font-semibold" style="color: var(--fr-ink)">
              {{ info ? formatBytes(info.limits.max_payload_bytes) : '—' }}
            </div>
          </div>
        </div>

        <div class="fr-card flex items-center gap-3.5 p-4">
          <div
            class="flex h-11 w-11 shrink-0 items-center justify-center rounded-xl"
            style="background: var(--fr-success-soft); color: var(--fr-success)"
          >
            <Laptop class="h-5 w-5" />
          </div>
          <div class="min-w-0">
            <div class="text-xs" style="color: var(--fr-muted)">{{ t('limitDevices') }}</div>
            <div class="tabular-nums text-lg font-semibold" style="color: var(--fr-ink)">
              {{ info ? `${info.limits.max_sessions_per_user} ${t('devicesUnit')}` : '—' }}
            </div>
          </div>
        </div>
      </section>

      <!-- Quick Connect 3 Steps -->
      <section class="fr-card p-6">
        <div class="flex items-center gap-2">
          <ShieldCheck class="h-4 w-4" style="color: var(--fr-brand)" />
          <h2 class="text-sm font-semibold" style="color: var(--fr-ink)">
            {{ t('quickConnectTitle') }}
          </h2>
        </div>

        <ol class="mt-4 space-y-3">
          <li
            v-for="(stepKey, idx) in ['step1', 'step2', 'step3']"
            :key="stepKey"
            class="flex items-start gap-3 text-sm"
          >
            <span
              class="tabular-nums flex h-6 w-6 shrink-0 items-center justify-center rounded-full text-xs font-semibold"
              style="background: var(--fr-brand-soft); color: var(--fr-brand-on-soft)"
            >
              {{ idx + 1 }}
            </span>
            <span class="pt-0.5 leading-relaxed" style="color: var(--fr-ink)">
              {{ t(stepKey) }}
            </span>
          </li>
        </ol>
      </section>
    </main>
  </div>
</template>
