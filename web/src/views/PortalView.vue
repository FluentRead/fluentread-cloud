<script setup lang="ts">
import { computed, onMounted, ref } from 'vue';
import {
  Check,
  Copy,
  HardDrive,
  Laptop,
  Lock,
  Settings2,
  ShieldCheck,
  UploadCloud,
} from 'lucide-vue-next';
import BrandMark from '@/components/BrandMark.vue';
import TopUtilities from '@/components/TopUtilities.vue';
import ZkStrip from '@/components/ZkStrip.vue';
import { api, type PublicInfo } from '@/lib/api';
import { formatBytes } from '@/lib/format';
import { useI18n } from '@/lib/i18n';

const { t } = useI18n();
const info = ref<PublicInfo | null>(null);
const copied = ref(false);

const endpointUrl = computed(() => {
  if (info.value?.public_url) return info.value.public_url;
  if (typeof window !== 'undefined') return window.location.origin;
  return 'https://cloud.example.com';
});

async function copyEndpoint() {
  try {
    await navigator.clipboard.writeText(endpointUrl.value);
    copied.value = true;
    window.setTimeout(() => {
      copied.value = false;
    }, 1800);
  } catch {
    // fallback ignored
  }
}

onMounted(async () => {
  try {
    info.value = await api.getPublicInfo();
  } catch {
    // keep graceful fallback
  }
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
        <div class="flex items-center gap-2.5">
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

        <div class="flex items-center gap-2">
          <router-link
            v-if="info?.admin_enabled"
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
      <!-- Hero Card -->
      <section class="fr-card p-6 sm:p-8">
        <div class="flex flex-wrap items-center gap-2">
          <span
            class="inline-flex items-center gap-1.5 rounded-full px-2.5 py-1 text-xs font-medium"
            style="background: var(--fr-success-soft); color: var(--fr-success)"
          >
            <span class="h-2 w-2 rounded-full" style="background: var(--fr-success-dot)" />
            {{ t('statusOnline') }}
          </span>
          <span
            class="inline-flex items-center gap-1 rounded-full px-2.5 py-1 text-xs font-medium"
            style="background: var(--fr-brand-soft); color: var(--fr-brand-on-soft)"
          >
            <Lock class="h-3 w-3" />
            {{ t('zkBadge') }}
          </span>
          <span
            v-if="info"
            class="tabular-nums rounded-full px-2.5 py-1 text-xs font-medium"
            style="background: var(--fr-surface-soft); color: var(--fr-muted); border: 1px solid var(--fr-line)"
          >
            v{{ info.version }} · {{ info.env }}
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
          <p class="mt-1.5 text-xs" style="color: var(--fr-muted)">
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
              {{ formatBytes(info?.limits.max_user_storage_bytes ?? 1048576) }}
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
              {{ formatBytes(info?.limits.max_payload_bytes ?? 1048576) }}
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
              {{ info?.limits.max_sessions_per_user ?? 10 }} {{ t('devicesUnit') }}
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
