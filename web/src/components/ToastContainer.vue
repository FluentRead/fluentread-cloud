<script setup lang="ts">
import { AlertCircle, AlertTriangle, CheckCircle2, Info, X } from 'lucide-vue-next';
import { dismissToast, toasts, type ToastKind } from '@/lib/toast';

function toneStyle(kind: ToastKind): string {
  switch (kind) {
    case 'success':
      return 'background: var(--fr-surface-elevated); color: var(--fr-ink); border: 1px solid color-mix(in srgb, var(--fr-success) 32%, var(--fr-line))';
    case 'error':
      return 'background: var(--fr-surface-elevated); color: var(--fr-ink); border: 1px solid color-mix(in srgb, var(--fr-danger) 36%, var(--fr-line))';
    case 'warning':
      return 'background: var(--fr-surface-elevated); color: var(--fr-ink); border: 1px solid color-mix(in srgb, var(--fr-warning) 36%, var(--fr-line))';
    default:
      return 'background: var(--fr-surface-elevated); color: var(--fr-ink); border: 1px solid color-mix(in srgb, var(--fr-info) 32%, var(--fr-line))';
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
        class="pointer-events-auto flex items-start gap-2.5 rounded-xl px-3.5 py-3 text-xs font-medium"
        :style="`${toneStyle(item.kind)}; box-shadow: var(--fr-shadow-md)`"
        role="status"
      >
        <CheckCircle2 v-if="item.kind === 'success'" class="mt-0.5 h-4 w-4 shrink-0" :style="{ color: iconColor(item.kind) }" />
        <AlertCircle v-else-if="item.kind === 'error'" class="mt-0.5 h-4 w-4 shrink-0" :style="{ color: iconColor(item.kind) }" />
        <AlertTriangle v-else-if="item.kind === 'warning'" class="mt-0.5 h-4 w-4 shrink-0" :style="{ color: iconColor(item.kind) }" />
        <Info v-else class="mt-0.5 h-4 w-4 shrink-0" :style="{ color: iconColor(item.kind) }" />

        <span class="min-w-0 flex-1 leading-relaxed">{{ item.message }}</span>

        <button
          type="button"
          class="inline-flex h-5 w-5 shrink-0 items-center justify-center rounded-md opacity-60 transition-opacity hover:opacity-100"
          style="color: var(--fr-muted)"
          aria-label="Dismiss notification"
          @click="dismissToast(item.id)"
        >
          <X class="h-3.5 w-3.5" />
        </button>
      </div>
    </TransitionGroup>
  </div>
</template>
