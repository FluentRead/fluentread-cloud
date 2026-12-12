<script setup lang="ts">
import { ArrowRight, CloudOff, KeyRound, Lock } from 'lucide-vue-next';
import { useI18n } from '@/lib/i18n';

const { t } = useI18n();
</script>

<template>
  <div class="fr-card-soft px-4 py-4 sm:px-6">
    <div class="flex flex-col items-center justify-between gap-3 sm:flex-row sm:gap-2">
      <!-- Step 1: Local Salt & Key -->
      <div class="flex items-center gap-3">
        <div
          class="flex h-10 w-10 shrink-0 items-center justify-center rounded-xl"
          style="background: var(--fr-surface); border: 1px solid var(--fr-line); color: var(--fr-ink)"
        >
          <KeyRound class="h-4 w-4" style="color: var(--fr-brand)" />
        </div>
        <div class="min-w-0">
          <div class="text-xs font-semibold" style="color: var(--fr-ink)">{{ t('zkStep1Title') }}</div>
          <div class="text-[11px]" style="color: var(--fr-muted)">{{ t('zkStep1Sub') }}</div>
        </div>
      </div>

      <ArrowRight class="zk-arrow-pulse hidden h-4 w-4 shrink-0 sm:block" style="color: var(--fr-muted)" />

      <!-- Step 2: Ciphertext -->
      <div class="flex items-center gap-3">
        <div
          class="flex h-10 w-10 shrink-0 items-center justify-center rounded-xl"
          style="background: var(--fr-brand-soft); border: 1px solid var(--fr-brand-border); color: var(--fr-brand)"
        >
          <Lock class="h-4 w-4" />
        </div>
        <div class="min-w-0">
          <div class="text-xs font-semibold" style="color: var(--fr-ink)">{{ t('zkStep2Title') }}</div>
          <div class="text-[11px]" style="color: var(--fr-muted)">{{ t('zkStep2Sub') }}</div>
        </div>
      </div>

      <ArrowRight class="zk-arrow-pulse hidden h-4 w-4 shrink-0 sm:block" style="color: var(--fr-muted)" />

      <!-- Step 3: Blind Cloud -->
      <div class="flex items-center gap-3">
        <div
          class="flex h-10 w-10 shrink-0 items-center justify-center rounded-xl"
          style="background: var(--fr-surface); border: 1px solid var(--fr-line); color: var(--fr-muted)"
        >
          <CloudOff class="h-4 w-4" />
        </div>
        <div class="min-w-0">
          <div class="text-xs font-semibold" style="color: var(--fr-ink)">{{ t('zkStep3Title') }}</div>
          <div class="text-[11px]" style="color: var(--fr-muted)">{{ t('zkStep3Sub') }}</div>
        </div>
      </div>
    </div>
  </div>
</template>
