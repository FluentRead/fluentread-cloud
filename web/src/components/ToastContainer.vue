<script setup lang="ts">
import FrIcon from '@/components/FrIcon.vue';
import { dismissToast, toasts, type ToastKind } from '@/lib/toast';

function iconName(kind: ToastKind): string {
  switch (kind) {
    case 'success':
      return 'check-circle';
    case 'error':
      return 'alert-circle';
    case 'warning':
      return 'alert-triangle';
    default:
      return 'info';
  }
}

function iconColor(kind: ToastKind): string {
  switch (kind) {
    case 'success':
      return 'var(--fr-success)';
    case 'error':
      return 'var(--fr-danger)';
    case 'warning':
      return 'var(--fr-warning)';
    default:
      return 'var(--fr-info)';
  }
}
</script>

<template>
  <div
    class="pointer-events-none fixed right-4 bottom-4 z-[70] flex w-[calc(100%-2rem)] max-w-sm flex-col gap-2 sm:right-6 sm:bottom-6"
    aria-live="polite"
    aria-atomic="false"
  >
    <TransitionGroup name="fr-toast">
      <div
        v-for="item in toasts"
        :key="item.id"
        class="pointer-events-auto flex items-start gap-2.5 rounded-[10px] px-3.5 py-3 text-xs font-medium"
        style="background: var(--fr-surface-elevated); color: var(--fr-ink); border: 1px solid var(--fr-line-strong); box-shadow: var(--fr-shadow-md)"
        role="status"
      >
        <FrIcon :name="iconName(item.kind)" :size="15" class="mt-0.5 shrink-0" :style="{ color: iconColor(item.kind) }" />
        <span class="min-w-0 flex-1 leading-relaxed">{{ item.message }}</span>
        <button
          type="button"
          class="fr-btn-ghost inline-flex h-5 w-5 shrink-0 items-center justify-center"
          aria-label="Dismiss notification"
          @click="dismissToast(item.id)"
        >
          <FrIcon name="close" :size="13" />
        </button>
      </div>
    </TransitionGroup>
  </div>
</template>
