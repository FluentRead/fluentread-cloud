<script setup lang="ts">
import FrIcon from '@/components/FrIcon.vue';

withDefaults(
  defineProps<{
    title: string;
    description?: string;
    iconName?: string;
    compact?: boolean;
  }>(),
  {
    iconName: 'inbox',
    compact: false,
  },
);
</script>

<template>
  <div
    class="flex flex-col items-center justify-center text-center"
    :class="compact ? 'px-4 py-7' : 'px-6 py-12'"
  >
    <div
      class="flex h-10 w-10 items-center justify-center rounded-[10px]"
      style="background: var(--fr-surface-soft); border: 1px solid var(--fr-line); color: var(--fr-muted)"
    >
      <FrIcon :name="iconName" :size="18" />
    </div>
    <p class="mt-3 text-sm font-medium" style="color: var(--fr-ink)">{{ title }}</p>
    <p v-if="description" class="mt-1 max-w-sm text-xs leading-relaxed" style="color: var(--fr-muted)">
      {{ description }}
    </p>
    <div v-if="$slots.action" class="mt-4">
      <slot name="action" />
    </div>
  </div>
</template>
