<script setup lang="ts">
withDefaults(defineProps<{ size?: 'sm' | 'md' | 'lg' }>(), {
  size: 'md',
});
</script>

<template>
  <img
    src="/brand-icon.png"
    alt="FluentRead"
    class="shrink-0 object-cover select-none"
    :class="{
      'h-7 w-7 rounded-[7px]': size === 'sm',
      'h-9 w-9 rounded-[9px]': size === 'md',
      'h-11 w-11 rounded-[11px]': size === 'lg',
    }"
    draggable="false"
  />
</template>
