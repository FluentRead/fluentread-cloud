<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue';
import BrandMark from '@/components/BrandMark.vue';
import ErrorBanner from '@/components/ErrorBanner.vue';
import FrIcon from '@/components/FrIcon.vue';
import TopUtilities from '@/components/TopUtilities.vue';
import ZkStrip from '@/components/ZkStrip.vue';
import { api, isAbortError, type PublicInfo } from '@/lib/api';
import { copyTextToClipboard, formatBytes } from '@/lib/format';
import { useI18n } from '@/lib/i18n';
import { useToast } from '@/lib/toast';

const { t } = useI18n();
const toast = useToast();

const info = ref<PublicInfo | null>(null);
const statusState = ref<'loading' | 'online' | 'offline'>('loading');
const loadError = ref('');
const copied = ref(false);
const paramsOpen = ref(false);

let copyTimer: number | undefined;
let fetchAbort: AbortController | null = null;
let fetchSeq = 0;

const endpointUrl = computed(() => {
  if (info.value?.public_url) return info.value.public_url;
  if (typeof window !== 'undefined') return window.location.origin;
  return 'https://cloud.example.com';
});

const showAdminFooterLink = computed(() =>
  Boolean(info.value?.admin_enabled && info.value?.show_admin_link === true),
);

const registrationLabel = computed(() => {
  const mode = info.value?.registration_mode;
  if (!mode || mode === 'open') return t('regModeOpen');
  if (mode === 'allowlist') return t('regModeAllowlist');
  if (mode === 'closed') return t('regModeClosed');
  return mode;
});

const docsHref = computed(() => info.value?.docs_url || 'https://fluentread.github.io/fluentread-cloud/');
const githubHref = computed(() => info.value?.homepage_url || 'https://github.com/FluentRead/fluentread-cloud');

const connectSteps = computed(() => [
  { title: t('step1Title'), body: t('step1') },
  { title: t('step2Title'), body: t('step2') },
  { title: t('step3Title'), body: t('step3') },
]);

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

async function copyEndpoint() {
  const ok = await copyTextToClipboard(endpointUrl.value);
  window.clearTimeout(copyTimer);
  if (ok) {
    copied.value = true;
    toast.success(t('copiedValue'));
    copyTimer = window.setTimeout(() => {
      copied.value = false;
    }, 1800);
  } else {
    toast.error(t('copyFailed'));
  }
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
  <div class="flex min-h-screen flex-col" style="background: var(--fr-canvas); color: var(--fr-ink)">
    <!-- Calm Header (Strictly Extension User Facing — No Admin Button) -->
    <header class="border-b" style="background: var(--fr-surface); border-color: var(--fr-line)">
      <div class="mx-auto flex h-15 max-w-3xl items-center justify-between gap-3 px-4 sm:px-6">
        <div class="flex min-w-0 items-center gap-2.5">
          <BrandMark size="sm" />
          <div class="min-w-0">
            <div class="truncate text-sm font-semibold tracking-tight" style="color: var(--fr-ink)">
              {{ info?.site_name || 'FluentRead Cloud' }}
            </div>
            <div class="truncate text-[11px]" style="color: var(--fr-muted)">
              {{ t('brandSub') }}
            </div>
          </div>
        </div>

        <TopUtilities />
      </div>
    </header>

    <!-- Single-Focus Centered Content -->
    <main class="mx-auto w-full max-w-3xl flex-1 space-y-4 px-4 py-8 sm:px-6 sm:py-10">
      <ErrorBanner
        v-if="statusState === 'offline'"
        :message="`${t('portalOfflineDesc')} (${loadError})`"
        @retry="loadInfo"
      />

      <!-- Primary Node Card: Live Status + Endpoint Copy + Compact 3-Node E2EE Flow -->
      <section class="fr-card space-y-5 p-5 sm:p-6">
        <div class="flex flex-wrap items-center justify-between gap-2">
          <h1 class="text-lg font-semibold tracking-tight" style="color: var(--fr-ink)">
            {{ t('portalTitle') }}
          </h1>
          <span
            v-if="statusState === 'online'"
            class="inline-flex items-center gap-2 rounded-full px-2.5 py-1 text-xs font-medium"
            style="background: var(--fr-success-soft); color: var(--fr-success)"
          >
            <span
              class="h-2 w-2 rounded-full"
              style="background: var(--fr-success-dot); box-shadow: var(--fr-success-ring)"
            />
            {{ t('statusOnline') }}
          </span>
          <span
            v-else-if="statusState === 'offline'"
            class="inline-flex items-center gap-1.5 rounded-full px-2.5 py-1 text-xs font-medium"
            style="background: var(--fr-danger-soft); color: var(--fr-danger)"
          >
            <FrIcon name="alert-circle" :size="13" />
            {{ t('statusOffline') }}
          </span>
          <span
            v-else
            class="inline-flex items-center gap-1.5 rounded-full px-2.5 py-1 text-xs font-medium"
            style="background: var(--fr-surface-soft); color: var(--fr-muted)"
          >
            <FrIcon name="refresh" :size="13" class="fr-spin" />
            {{ t('statusChecking') }}
          </span>
        </div>

        <!-- Copyable Endpoint -->
        <div>
          <label class="block text-xs font-medium" style="color: var(--fr-muted)">
            {{ t('endpointLabel') }}
          </label>
          <div class="mt-1.5 flex flex-col gap-2 sm:flex-row">
            <div
              class="flex h-10 flex-1 items-center overflow-x-auto rounded-lg px-3 font-mono text-[13px] select-all"
              style="background: var(--fr-surface-soft); border: 1px solid var(--fr-line); color: var(--fr-ink)"
            >
              {{ endpointUrl }}
            </div>
            <button
              type="button"
              class="fr-btn-primary inline-flex h-10 shrink-0 items-center justify-center gap-1.5 px-4 text-xs font-medium"
              @click="copyEndpoint"
            >
              <FrIcon :name="copied ? 'check' : 'copy'" :size="14" />
              <span>{{ copied ? t('copied') : t('copy') }}</span>
            </button>
          </div>
        </div>

        <!-- Compact 3-Node E2EE Pipeline + ? Crypto Tooltip -->
        <ZkStrip />
      </section>

      <!-- 2-Column Transparent Privacy Boundary -->
      <section class="fr-card p-5 sm:p-6">
        <div class="flex items-center gap-2">
          <FrIcon name="shield" :size="16" style="color: var(--fr-brand)" />
          <h2 class="text-sm font-semibold" style="color: var(--fr-ink)">
            {{ t('portalBoundaryTitle') }}
          </h2>
        </div>

        <div class="mt-4 grid grid-cols-1 gap-3 sm:grid-cols-2">
          <div class="fr-card-soft p-3.5">
            <div class="flex items-center gap-2 text-xs font-semibold" style="color: var(--fr-ink)">
              <FrIcon name="server" :size="14" style="color: var(--fr-muted)" />
              <span>{{ t('portalServerSeesTitle') }}</span>
            </div>
            <p class="mt-1.5 text-xs leading-relaxed" style="color: var(--fr-muted)">
              {{ t('portalServerSeesBody') }}
            </p>
          </div>

          <div class="fr-card-soft p-3.5">
            <div class="flex items-center gap-2 text-xs font-semibold" style="color: var(--fr-ink)">
              <FrIcon name="eye-off" :size="14" style="color: var(--fr-brand)" />
              <span>{{ t('portalServerNeverTitle') }}</span>
            </div>
            <p class="mt-1.5 text-xs leading-relaxed" style="color: var(--fr-muted)">
              {{ t('portalServerNeverBody') }}
            </p>
          </div>
        </div>
      </section>

      <!-- 3-Step Extension Guide -->
      <section class="fr-card p-5 sm:p-6">
        <h2 class="text-sm font-semibold" style="color: var(--fr-ink)">
          {{ t('quickConnectTitle') }}
        </h2>

        <ol class="mt-4 grid grid-cols-1 gap-3 sm:grid-cols-3">
          <li
            v-for="(step, idx) in connectSteps"
            :key="step.title"
            class="fr-card-soft p-3.5"
          >
            <div class="flex items-center gap-2">
              <span
                class="tabular-nums flex h-5 w-5 shrink-0 items-center justify-center rounded-full text-[11px] font-semibold"
                style="background: var(--fr-brand-soft); color: var(--fr-brand-on-soft)"
              >
                {{ idx + 1 }}
              </span>
              <span class="text-xs font-semibold" style="color: var(--fr-ink)">{{ step.title }}</span>
            </div>
            <p class="mt-2 text-xs leading-relaxed" style="color: var(--fr-muted)">
              {{ step.body }}
            </p>
          </li>
        </ol>
      </section>

      <!-- Single-Line Collapsible Node Parameters Disclosure (Collapsed by Default) -->
      <section class="fr-card overflow-hidden">
        <button
          type="button"
          class="flex w-full items-center justify-between px-5 py-3.5 text-left text-xs font-medium"
          style="color: var(--fr-muted)"
          :aria-expanded="paramsOpen"
          @click="paramsOpen = !paramsOpen"
        >
          <span class="flex items-center gap-2">
            <FrIcon name="sliders" :size="14" />
            <span style="color: var(--fr-ink)">{{ t('portalNodeParams') }}</span>
            <span v-if="info && !paramsOpen" class="tabular-nums hidden text-[11px] sm:inline">
              {{ formatBytes(info.limits.max_user_storage_bytes) }} · {{ registrationLabel }}
            </span>
          </span>
          <FrIcon :name="paramsOpen ? 'chevron-down' : 'chevron-right'" :size="14" />
        </button>

        <div
          v-if="paramsOpen && info"
          class="grid grid-cols-2 gap-3 border-t px-5 py-4 text-xs sm:grid-cols-4"
          style="border-color: var(--fr-line)"
        >
          <div>
            <div class="text-[11px]" style="color: var(--fr-muted)">{{ t('limitStorage') }}</div>
            <div class="tabular-nums mt-0.5 font-medium" style="color: var(--fr-ink)">
              {{ formatBytes(info.limits.max_user_storage_bytes) }}
            </div>
          </div>
          <div>
            <div class="text-[11px]" style="color: var(--fr-muted)">{{ t('limitPayload') }}</div>
            <div class="tabular-nums mt-0.5 font-medium" style="color: var(--fr-ink)">
              {{ formatBytes(info.limits.max_payload_bytes) }}
            </div>
          </div>
          <div>
            <div class="text-[11px]" style="color: var(--fr-muted)">{{ t('limitDevices') }}</div>
            <div class="tabular-nums mt-0.5 font-medium" style="color: var(--fr-ink)">
              {{ info.limits.max_sessions_per_user }} {{ t('devicesUnit') }}
            </div>
          </div>
          <div>
            <div class="text-[11px]" style="color: var(--fr-muted)">{{ t('limitRegPolicy') }}</div>
            <div class="mt-0.5 font-medium" style="color: var(--fr-ink)">
              {{ registrationLabel }}
            </div>
          </div>
        </div>
      </section>
    </main>

    <!-- Quiet Minimal Footer (Admin Link ONLY when show_admin_link === true) -->
    <footer class="border-t py-4" style="border-color: var(--fr-line)">
      <div class="mx-auto flex max-w-3xl flex-wrap items-center justify-between gap-2 px-4 text-xs sm:px-6" style="color: var(--fr-muted)">
        <span>{{ t('portalFooterNote') }}</span>
        <div class="flex items-center gap-4">
          <a
            :href="docsHref"
            target="_blank"
            rel="noopener noreferrer"
            class="no-underline hover:underline"
            style="color: var(--fr-muted)"
          >
            {{ t('portalDocsLink') }}
          </a>
          <a
            :href="githubHref"
            target="_blank"
            rel="noopener noreferrer"
            class="no-underline hover:underline"
            style="color: var(--fr-muted)"
          >
            {{ t('portalGithubLink') }}
          </a>
          <router-link
            v-if="showAdminFooterLink"
            to="/admin"
            data-testid="portal-footer-admin-link"
            class="no-underline hover:underline"
            style="color: var(--fr-muted)"
          >
            {{ t('adminConsole') }}
          </router-link>
        </div>
      </div>
    </footer>
  </div>
</template>
