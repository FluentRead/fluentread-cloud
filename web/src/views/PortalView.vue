<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue';
import {
  AlertCircle,
  AlertTriangle,
  BookOpen,
  Check,
  Clock,
  Copy,
  ExternalLink,
  Github,
  HardDrive,
  Laptop,
  Lock,
  RefreshCw,
  Settings2,
  ShieldCheck,
  Sparkles,
  UploadCloud,
  UserCheck,
} from 'lucide-vue-next';
import BrandMark from '@/components/BrandMark.vue';
import ErrorBanner from '@/components/ErrorBanner.vue';
import TopUtilities from '@/components/TopUtilities.vue';
import ZkStrip from '@/components/ZkStrip.vue';
import { api, isAbortError, type PublicInfo } from '@/lib/api';
import { copyTextToClipboard, formatBytes, formatUptime } from '@/lib/format';
import { useI18n } from '@/lib/i18n';
import { useToast } from '@/lib/toast';

const { t, locale } = useI18n();
const toast = useToast();

const info = ref<PublicInfo | null>(null);
const statusState = ref<'loading' | 'online' | 'offline'>('loading');
const loadError = ref('');
const copied = ref(false);
const activeStep = ref(0);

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

const zkPills = computed(() => [t('zkPill1'), t('zkPill2'), t('zkPill3'), t('zkPill4')]);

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
    }, 2000);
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
    <!-- Top Header -->
    <header
      class="sticky top-0 z-20 border-b backdrop-blur-md"
      style="background: color-mix(in srgb, var(--fr-surface) 92%, transparent); border-color: var(--fr-line)"
    >
      <div class="mx-auto flex h-16 max-w-5xl items-center justify-between gap-3 px-4 sm:px-6">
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

        <div class="flex shrink-0 items-center gap-2">
          <a
            :href="docsHref"
            target="_blank"
            rel="noopener noreferrer"
            class="fr-btn-ghost hidden h-9 items-center gap-1.5 rounded-lg px-2.5 text-xs font-medium no-underline sm:inline-flex"
          >
            <BookOpen class="h-3.5 w-3.5" />
            <span>{{ t('portalDocsLink') }}</span>
          </a>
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
    <main class="mx-auto w-full max-w-5xl flex-1 space-y-5 px-4 py-8 sm:px-6 sm:py-10">
      <!-- Offline Error Banner -->
      <ErrorBanner
        v-if="statusState === 'offline'"
        :message="`${t('portalOfflineDesc')} (${loadError})`"
        @retry="loadInfo"
      />

      <!-- Hero Card -->
      <section class="fr-card relative overflow-hidden p-6 sm:p-8">
        <!-- Subtle top brand highlight bar -->
        <div
          class="pointer-events-none absolute inset-x-0 top-0 h-1"
          style="background: var(--fr-brand-gradient)"
        />

        <div class="flex flex-wrap items-center gap-2">
          <!-- Live Status Pill -->
          <span
            v-if="statusState === 'online'"
            class="inline-flex items-center gap-2 rounded-full px-3 py-1 text-xs font-semibold"
            style="background: var(--fr-success-soft); color: var(--fr-success)"
          >
            <span class="relative flex h-2 w-2">
              <span class="fr-dot-ping absolute inline-flex h-full w-full rounded-full" style="background: var(--fr-success-dot)" />
              <span class="relative inline-flex h-2 w-2 rounded-full" style="background: var(--fr-success-dot)" />
            </span>
            {{ t('statusOnline') }}
          </span>
          <span
            v-else-if="statusState === 'offline'"
            class="inline-flex items-center gap-1.5 rounded-full px-3 py-1 text-xs font-semibold"
            style="background: var(--fr-danger-soft); color: var(--fr-danger)"
          >
            <AlertCircle class="h-3.5 w-3.5" />
            {{ t('statusOffline') }}
          </span>
          <span
            v-else
            class="inline-flex items-center gap-1.5 rounded-full px-3 py-1 text-xs font-medium"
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

          <span
            v-if="isDevEnv && info"
            class="inline-flex items-center gap-1 rounded-full px-2.5 py-1 text-xs font-semibold uppercase"
            style="background: var(--fr-warning-soft); color: var(--fr-warning)"
          >
            <AlertTriangle class="h-3 w-3" />
            {{ info.env }}
          </span>

          <span
            v-if="info"
            class="tabular-nums rounded-full px-2.5 py-1 text-xs font-medium"
            style="background: var(--fr-surface-soft); color: var(--fr-muted); border: 1px solid var(--fr-line)"
          >
            v{{ info.version }}
          </span>

          <span
            v-if="info && typeof info.uptime_sec === 'number'"
            class="tabular-nums inline-flex items-center gap-1 rounded-full px-2.5 py-1 text-xs"
            style="background: var(--fr-surface-soft); color: var(--fr-muted); border: 1px solid var(--fr-line)"
          >
            <Clock class="h-3 w-3" />
            {{ t('portalUptime', { uptime: formatUptime(info.uptime_sec, locale) }) }}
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
          <label class="block text-xs font-semibold" style="color: var(--fr-ink-secondary)">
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
              class="fr-btn-primary inline-flex h-11 shrink-0 items-center justify-center gap-2 rounded-xl px-5 text-sm font-medium"
              @click="copyEndpoint"
            >
              <Check v-if="copied" class="h-4 w-4" />
              <Copy v-else class="h-4 w-4" />
              <span>{{ copied ? t('copied') : t('copy') }}</span>
            </button>
          </div>
          <p class="mt-1.5 text-xs" style="color: var(--fr-muted)">
            {{ t('endpointHint') }}
          </p>
        </div>

        <!-- Visual Zero-Knowledge Pipeline -->
        <div class="mt-6">
          <ZkStrip />
        </div>

        <!-- Zero-Knowledge Guarantee Explainer Pills -->
        <div class="mt-4 flex flex-wrap gap-2">
          <span
            v-for="pill in zkPills"
            :key="pill"
            class="inline-flex items-center gap-1.5 rounded-full px-2.5 py-1 text-[11px] font-medium"
            style="background: var(--fr-surface-soft); border: 1px solid var(--fr-line); color: var(--fr-muted)"
          >
            <ShieldCheck class="h-3 w-3" style="color: var(--fr-success)" />
            {{ pill }}
          </span>
        </div>
      </section>

      <!-- Service Capabilities Grid -->
      <section class="grid grid-cols-1 gap-4 sm:grid-cols-2 lg:grid-cols-4">
        <div class="fr-card fr-card-hover flex items-center gap-3.5 p-4">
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

        <div class="fr-card fr-card-hover flex items-center gap-3.5 p-4">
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

        <div class="fr-card fr-card-hover flex items-center gap-3.5 p-4">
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

        <div class="fr-card fr-card-hover flex items-center gap-3.5 p-4">
          <div
            class="flex h-11 w-11 shrink-0 items-center justify-center rounded-xl"
            style="background: var(--fr-purple-soft); color: var(--fr-purple)"
          >
            <UserCheck class="h-5 w-5" />
          </div>
          <div class="min-w-0">
            <div class="text-xs" style="color: var(--fr-muted)">{{ t('limitRegPolicy') }}</div>
            <div class="truncate text-base font-semibold" style="color: var(--fr-ink)">
              {{ info ? registrationLabel : '—' }}
            </div>
          </div>
        </div>
      </section>

      <!-- Interactive 3-Step Visual Guide -->
      <section class="fr-card p-6">
        <div class="flex flex-wrap items-center justify-between gap-2">
          <div>
            <div class="flex items-center gap-2">
              <Sparkles class="h-4 w-4" style="color: var(--fr-brand)" />
              <h2 class="text-sm font-semibold" style="color: var(--fr-ink)">
                {{ t('quickConnectTitle') }}
              </h2>
            </div>
            <p class="mt-0.5 text-xs" style="color: var(--fr-muted)">
              {{ t('quickConnectSub') }}
            </p>
          </div>
          <div class="flex items-center gap-2">
            <a
              :href="docsHref"
              target="_blank"
              rel="noopener noreferrer"
              class="fr-btn-secondary inline-flex h-8 items-center gap-1.5 rounded-lg px-3 text-xs font-medium no-underline"
            >
              <BookOpen class="h-3.5 w-3.5" style="color: var(--fr-brand)" />
              <span>{{ t('portalDocsLink') }}</span>
              <ExternalLink class="h-3 w-3 opacity-70" />
            </a>
            <a
              :href="githubHref"
              target="_blank"
              rel="noopener noreferrer"
              class="fr-btn-secondary inline-flex h-8 items-center gap-1.5 rounded-lg px-3 text-xs font-medium no-underline"
            >
              <Github class="h-3.5 w-3.5" />
              <span>{{ t('portalGithubLink') }}</span>
              <ExternalLink class="h-3 w-3 opacity-70" />
            </a>
          </div>
        </div>

        <div class="mt-5 grid grid-cols-1 gap-3 md:grid-cols-3">
          <button
            v-for="(step, idx) in connectSteps"
            :key="step.title"
            type="button"
            class="flex flex-col rounded-2xl p-4 text-left transition-all"
            :style="
              activeStep === idx
                ? 'background: var(--fr-brand-soft); border: 1px solid var(--fr-brand-border)'
                : 'background: var(--fr-surface-soft); border: 1px solid var(--fr-line)'
            "
            @click="activeStep = idx"
          >
            <div class="flex items-center gap-2.5">
              <span
                class="tabular-nums flex h-6 w-6 shrink-0 items-center justify-center rounded-full text-xs font-semibold"
                :style="
                  activeStep === idx
                    ? 'background: var(--fr-brand); color: var(--fr-on-brand)'
                    : 'background: var(--fr-surface); color: var(--fr-ink); border: 1px solid var(--fr-line-strong)'
                "
              >
                {{ idx + 1 }}
              </span>
              <span
                class="text-xs font-semibold"
                :style="activeStep === idx ? 'color: var(--fr-brand-on-soft)' : 'color: var(--fr-ink)'"
              >
                {{ step.title }}
              </span>
            </div>
            <p class="mt-2.5 text-xs leading-relaxed" style="color: var(--fr-ink-secondary)">
              {{ step.body }}
            </p>
          </button>
        </div>
      </section>
    </main>

    <!-- Clean Footer -->
    <footer class="border-t py-5" style="border-color: var(--fr-line)">
      <div class="mx-auto flex max-w-5xl flex-wrap items-center justify-between gap-2 px-4 text-xs sm:px-6" style="color: var(--fr-muted)">
        <span>{{ t('portalFooterNote') }}</span>
        <div class="flex items-center gap-4">
          <a
            :href="docsHref"
            target="_blank"
            rel="noopener noreferrer"
            class="no-underline transition-colors hover:underline"
            style="color: var(--fr-muted)"
          >
            {{ t('portalDocsLink') }}
          </a>
          <a
            :href="githubHref"
            target="_blank"
            rel="noopener noreferrer"
            class="no-underline transition-colors hover:underline"
            style="color: var(--fr-muted)"
          >
            GitHub
          </a>
        </div>
      </div>
    </footer>
  </div>
</template>
