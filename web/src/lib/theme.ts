import { ref } from 'vue';

export type ThemeMode = 'light' | 'dark';

const STORAGE_KEY = 'fr-cloud-theme';

function detectInitialTheme(): ThemeMode {
  if (typeof window === 'undefined') return 'light';
  const saved = window.localStorage.getItem(STORAGE_KEY);
  if (saved === 'light' || saved === 'dark') return saved;
  return window.matchMedia('(prefers-color-scheme: dark)').matches ? 'dark' : 'light';
}

export const theme = ref<ThemeMode>(detectInitialTheme());

export function applyTheme(mode: ThemeMode) {
  theme.value = mode;
  if (typeof document !== 'undefined') {
    const root = document.documentElement;
    root.classList.add('fr-no-transition');
    root.classList.toggle('dark', mode === 'dark');
    // Force synchronous style flush so theme switch is atomic with zero white-button flash.
    void root.offsetHeight;
    window.requestAnimationFrame(() => {
      root.classList.remove('fr-no-transition');
    });
  }
  if (typeof window !== 'undefined') {
    window.localStorage.setItem(STORAGE_KEY, mode);
  }
}

export function toggleTheme() {
  applyTheme(theme.value === 'dark' ? 'light' : 'dark');
}

export function initTheme() {
  applyTheme(theme.value);
}
