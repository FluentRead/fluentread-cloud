<script setup lang="ts">
import FrIcon from '@/components/FrIcon.vue';
import { theme, toggleTheme } from '@/lib/theme';
import { useI18n } from '@/lib/i18n';

const { locale, toggleLocale } = useI18n();
</script>

<template>
  <div class="inline-flex items-center gap-1.5">
    <button
      type="button"
      class="fr-btn-secondary inline-flex h-8 items-center gap-1.5 px-2.5 text-xs font-medium"
      :aria-label="locale === 'zh' ? 'Switch to English' : '切换为简体中文'"
      @click="toggleLocale"
    >
      <FrIcon name="globe" :size="14" style="color: var(--fr-muted)" />
      <span>{{ locale === 'zh' ? 'EN' : '中文' }}</span>
    </button>
    <button
      type="button"
      class="fr-btn-secondary inline-flex h-8 w-8 items-center justify-center"
      :aria-label="theme === 'dark' ? 'Switch to light theme' : 'Switch to dark theme'"
      @click="toggleTheme"
    >
      <FrIcon v-if="theme === 'dark'" name="sun" :size="15" style="color: var(--fr-ink)" />
      <FrIcon v-else name="moon" :size="15" style="color: var(--fr-muted)" />
    </button>
  </div>
</template>
