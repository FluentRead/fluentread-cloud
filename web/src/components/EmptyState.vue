<script setup lang="ts">
import type { Component } from 'vue';
import { Inbox } from 'lucide-vue-next';

withDefaults(
  defineProps<{
    title: string;
    description?: string;
    icon?: Component;
    compact?: boolean;
  }>(),
  {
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
      class="flex h-11 w-11 items-center justify-center rounded-2xl"
      style="background: var(--fr-surface-soft); border: 1px solid var(--fr-line); color: var(--fr-muted)"
    >
      <component :is="icon || Inbox" class="h-5 w-5" />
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
