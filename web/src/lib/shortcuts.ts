import { onMounted, onUnmounted } from 'vue';

function isEditableElement(target: EventTarget | null): boolean {
  if (!(target instanceof HTMLElement)) return false;
  const tag = target.tagName;
  if (tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT') return true;
  if (target.isContentEditable) return true;
  return false;
}

export interface ShortcutHandlers {
  onSearch?: () => void;
  onRefresh?: () => void;
  onEscape?: () => void;
}

export function useKeyboardShortcuts(handlers: ShortcutHandlers) {
  function handleKeydown(e: KeyboardEvent) {
    if (e.metaKey || e.ctrlKey || e.altKey) return;

    if (e.key === 'Escape') {
      handlers.onEscape?.();
      return;
    }

    if (isEditableElement(e.target)) return;

    if (e.key === '/' && handlers.onSearch) {
      e.preventDefault();
      handlers.onSearch();
    } else if ((e.key === 'r' || e.key === 'R') && handlers.onRefresh) {
      e.preventDefault();
      handlers.onRefresh();
    }
  }

  onMounted(() => {
    window.addEventListener('keydown', handleKeydown);
  });

  onUnmounted(() => {
    window.removeEventListener('keydown', handleKeydown);
  });
}
