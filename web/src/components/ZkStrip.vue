<script setup lang="ts">
import { ref } from 'vue';
import FrIcon from '@/components/FrIcon.vue';
import { useI18n } from '@/lib/i18n';

const { t } = useI18n();
const showCryptoTip = ref(false);
</script>

<template>
  <div class="fr-card-soft relative px-4 py-3.5 sm:px-5">
    <div class="flex flex-col items-start justify-between gap-3 sm:flex-row sm:items-center sm:gap-2">
      <!-- Node 1: Local Encryption -->
      <div class="flex items-center gap-2.5">
        <span
          class="flex h-8 w-8 shrink-0 items-center justify-center rounded-lg"
          style="background: var(--fr-surface); border: 1px solid var(--fr-line); color: var(--fr-ink)"
        >
          <FrIcon name="key" :size="15" />
        </span>
        <span class="text-xs font-medium" style="color: var(--fr-ink)">{{ t('zkNode1') }}</span>
      </div>

      <FrIcon name="arrow-right" :size="14" class="zk-arrow-pulse hidden shrink-0 sm:inline-block" style="color: var(--fr-muted)" />

      <!-- Node 2: Ciphertext Transit -->
      <div class="flex items-center gap-2.5">
        <span
          class="flex h-8 w-8 shrink-0 items-center justify-center rounded-lg"
          style="background: var(--fr-brand-soft); border: 1px solid var(--fr-brand-border); color: var(--fr-brand)"
        >
          <FrIcon name="lock" :size="15" />
        </span>
        <span class="text-xs font-medium" style="color: var(--fr-ink)">{{ t('zkNode2') }}</span>
      </div>

      <FrIcon name="arrow-right" :size="14" class="zk-arrow-pulse hidden shrink-0 sm:inline-block" style="color: var(--fr-muted)" />

      <!-- Node 3: Blind Cloud -->
      <div class="flex items-center gap-2.5">
        <span
          class="flex h-8 w-8 shrink-0 items-center justify-center rounded-lg"
          style="background: var(--fr-surface); border: 1px solid var(--fr-line); color: var(--fr-muted)"
        >
          <FrIcon name="cloud-off" :size="15" />
        </span>
        <span class="text-xs font-medium" style="color: var(--fr-ink)">{{ t('zkNode3') }}</span>
      </div>

      <!-- Compact ? Crypto Parameters Tooltip -->
      <div
        class="relative self-end sm:self-center"
        @mouseenter="showCryptoTip = true"
        @mouseleave="showCryptoTip = false"
      >
        <button
          type="button"
          class="fr-btn-ghost inline-flex h-7 w-7 items-center justify-center"
          :aria-label="t('portalCryptoTooltip')"
          :aria-expanded="showCryptoTip"
          @click="showCryptoTip = !showCryptoTip"
        >
          <FrIcon name="help-circle" :size="15" />
        </button>
        <div
          v-if="showCryptoTip"
          role="tooltip"
          class="absolute right-0 bottom-full z-20 mb-2 w-60 rounded-lg px-3 py-2 font-mono text-[11px] leading-relaxed"
          style="background: var(--fr-surface-elevated); border: 1px solid var(--fr-line-strong); box-shadow: var(--fr-shadow-md); color: var(--fr-ink)"
        >
          {{ t('portalCryptoTooltip') }}
        </div>
      </div>
    </div>
  </div>
</template>
