<script setup lang="ts">
import { Cloud } from 'lucide-vue-next';

withDefaults(defineProps<{ size?: 'sm' | 'md' | 'lg' }>(), {
  size: 'md',
});
</script>

<template>
  <span
    class="inline-flex shrink-0 items-center justify-center rounded-xl text-white"
    :class="{
      'h-8 w-8 rounded-lg': size === 'sm',
      'h-9 w-9 rounded-xl': size === 'md',
      'h-11 w-11 rounded-2xl': size === 'lg',
    }"
    style="background: var(--fr-brand-gradient); box-shadow: var(--fr-shadow-brand)"
    aria-hidden="true"
  >
    <Cloud
      :class="{
        'h-4 w-4': size === 'sm',
        'h-5 w-5': size === 'md',
        'h-6 w-6': size === 'lg',
      }"
      :stroke-width="2.1"
    />
  </span>
</template>
