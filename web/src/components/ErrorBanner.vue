<script setup lang="ts">
import FrIcon from '@/components/FrIcon.vue';
import { useI18n } from '@/lib/i18n';

defineProps<{
  message: string;
  retrying?: boolean;
  showRetry?: boolean;
}>();

defineEmits<{
  retry: [];
}>();

const { t } = useI18n();
</script>

<template>
  <div
    class="flex flex-wrap items-center justify-between gap-3 rounded-[10px] px-4 py-3 text-xs"
    style="background: var(--fr-danger-soft); color: var(--fr-danger); border: 1px solid color-mix(in srgb, var(--fr-danger) 24%, transparent)"
    role="alert"
  >
    <div class="flex min-w-0 items-center gap-2">
      <FrIcon name="alert-circle" :size="15" class="shrink-0" />
      <span class="leading-relaxed">{{ message }}</span>
    </div>
    <button
      v-if="showRetry !== false"
      type="button"
      class="fr-btn-secondary inline-flex h-8 shrink-0 items-center gap-1.5 px-3 text-xs font-medium"
      :disabled="retrying"
      @click="$emit('retry')"
    >
      <FrIcon name="refresh" :size="13" :class="{ 'fr-spin': retrying }" />
      <span>{{ t('retry') }}</span>
    </button>
  </div>
</template>
