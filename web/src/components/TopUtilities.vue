<script setup lang="ts">
import { Languages, Moon, Sun } from 'lucide-vue-next';
import { theme, toggleTheme } from '@/lib/theme';
import { useI18n } from '@/lib/i18n';

const { locale, toggleLocale } = useI18n();
</script>

<template>
  <div class="inline-flex items-center gap-1.5">
    <button
      type="button"
      class="fr-btn-secondary inline-flex h-9 items-center gap-1.5 rounded-lg px-2.5 text-xs font-medium"
      :aria-label="locale === 'zh' ? 'Switch to English' : '切换为简体中文'"
      @click="toggleLocale"
    >
      <Languages class="h-3.5 w-3.5" style="color: var(--fr-muted)" />
      <span>{{ locale === 'zh' ? 'EN' : '中文' }}</span>
    </button>
    <button
      type="button"
      class="fr-btn-secondary inline-flex h-9 w-9 items-center justify-center rounded-lg"
      :aria-label="theme === 'dark' ? 'Switch to light theme' : 'Switch to dark theme'"
      @click="toggleTheme"
    >
      <Sun v-if="theme === 'dark'" class="h-4 w-4" style="color: var(--fr-warning)" />
      <Moon v-else class="h-4 w-4" style="color: var(--fr-muted)" />
    </button>
  </div>
</template>
