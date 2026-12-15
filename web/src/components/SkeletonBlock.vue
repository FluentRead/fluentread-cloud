<script setup lang="ts">
withDefaults(
  defineProps<{
    lines?: number;
    height?: string;
  }>(),
  {
    lines: 1,
    height: '1rem',
  },
);
</script>

<template>
  <div class="space-y-2.5" aria-hidden="true">
    <div
      v-for="idx in lines"
      :key="idx"
      class="fr-skeleton w-full"
      :style="{
        height,
        width: lines > 1 && idx === lines ? '68%' : '100%',
      }"
    />
  </div>
</template>
