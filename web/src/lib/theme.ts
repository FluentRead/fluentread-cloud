import { ref } from 'vue';

export type ThemeMode = 'light' | 'dark';

const STORAGE_KEY = 'fr-cloud-theme';

function readStoredTheme(): string | null {
  try {
    return window.localStorage.getItem(STORAGE_KEY);
  } catch {
    return null;
  }
}

function writeStoredTheme(mode: ThemeMode) {
  try {
    window.localStorage.setItem(STORAGE_KEY, mode);
  } catch {
    // Ignore storage quota or privacy-mode restrictions.
  }
}

function detectInitialTheme(): ThemeMode {
  if (typeof window === 'undefined') return 'light';
  const saved = readStoredTheme();
  if (saved === 'light' || saved === 'dark') return saved;
  try {
    return window.matchMedia('(prefers-color-scheme: dark)').matches ? 'dark' : 'light';
  } catch {
    return 'light';
  }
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
    writeStoredTheme(mode);
  }
}

export function toggleTheme() {
  applyTheme(theme.value === 'dark' ? 'light' : 'dark');
}

export function initTheme() {
  applyTheme(theme.value);
}
