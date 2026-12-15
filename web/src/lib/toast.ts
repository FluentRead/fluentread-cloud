import { ref } from 'vue';

export type ToastKind = 'success' | 'error' | 'info' | 'warning';

export interface ToastItem {
  id: number;
  kind: ToastKind;
  message: string;
}

export const toasts = ref<ToastItem[]>([]);
let nextId = 1;
const timers = new Map<number, number>();

export function dismissToast(id: number) {
  const timer = timers.get(id);
  if (timer !== undefined) {
    window.clearTimeout(timer);
    timers.delete(id);
  }
  toasts.value = toasts.value.filter((item) => item.id !== id);
}

export function pushToast(message: string, kind: ToastKind = 'success', durationMs = 3600) {
  const id = nextId++;
  toasts.value = [...toasts.value.slice(-3), { id, kind, message }];
  if (typeof window !== 'undefined' && durationMs > 0) {
    const timer = window.setTimeout(() => {
      dismissToast(id);
    }, durationMs);
    timers.set(id, timer);
  }
  return id;
}

export function useToast() {
  return {
    toasts,
    dismissToast,
    success: (msg: string, ms?: number) => pushToast(msg, 'success', ms),
    error: (msg: string, ms?: number) => pushToast(msg, 'error', ms ?? 5000),
    info: (msg: string, ms?: number) => pushToast(msg, 'info', ms),
    warning: (msg: string, ms?: number) => pushToast(msg, 'warning', ms ?? 4500),
  };
}
