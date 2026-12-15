<script setup lang="ts">
import { computed, ref, watch } from 'vue';
import { AlertCircle, AlertTriangle, Trash2, X } from 'lucide-vue-next';
import { useI18n } from '@/lib/i18n';

const props = withDefaults(
  defineProps<{
    open: boolean;
    title: string;
    description: string;
    confirmLabel: string;
    tone?: 'danger' | 'warning';
    requireTypedText?: string;
    typedPlaceholder?: string;
    busy?: boolean;
    error?: string;
  }>(),
  {
    tone: 'danger',
    busy: false,
    error: '',
  },
);

const emit = defineEmits<{
  close: [];
  confirm: [];
}>();

const { t } = useI18n();
const typedInput = ref('');

watch(
  () => props.open,
  (isOpen) => {
    if (isOpen) {
      typedInput.value = '';
    }
  },
);

const canConfirm = computed(() => {
  if (props.busy) return false;
  if (!props.requireTypedText) return true;
  return typedInput.value.trim().toLowerCase() === props.requireTypedText.trim().toLowerCase();
});
</script>

<template>
  <div
    v-if="open"
    class="fixed inset-0 z-[60] flex items-center justify-center bg-black/50 p-4 backdrop-blur-[2px]"
    @click.self="$emit('close')"
  >
    <div
      role="dialog"
      aria-modal="true"
      aria-labelledby="fr-confirm-modal-title"
      class="fr-card w-full max-w-md p-6"
      style="box-shadow: var(--fr-shadow-lg)"
    >
      <div class="flex items-start justify-between gap-3">
        <div class="flex items-center gap-2.5">
          <span
            class="flex h-9 w-9 shrink-0 items-center justify-center rounded-xl"
            :style="
              tone === 'danger'
                ? 'background: var(--fr-danger-soft); color: var(--fr-danger)'
                : 'background: var(--fr-warning-soft); color: var(--fr-warning)'
            "
          >
            <Trash2 v-if="tone === 'danger'" class="h-4 w-4" />
            <AlertTriangle v-else class="h-4 w-4" />
          </span>
          <h3
            id="fr-confirm-modal-title"
            class="text-base font-semibold"
            :style="tone === 'danger' ? 'color: var(--fr-danger)' : 'color: var(--fr-warning)'"
          >
            {{ title }}
          </h3>
        </div>
        <button
          type="button"
          class="fr-btn-ghost inline-flex h-8 w-8 items-center justify-center rounded-lg"
          :aria-label="t('close')"
          :disabled="busy"
          @click="$emit('close')"
        >
          <X class="h-4 w-4" />
        </button>
      </div>

      <p class="mt-3 text-xs leading-relaxed" style="color: var(--fr-muted)">
        {{ description }}
      </p>

      <div v-if="requireTypedText" class="mt-3">
        <input
          v-model="typedInput"
          type="text"
          autocomplete="off"
          spellcheck="false"
          class="fr-input h-10 w-full px-3 font-mono text-sm"
          :placeholder="typedPlaceholder || requireTypedText"
          @keydown.enter.prevent="canConfirm && emit('confirm')"
        />
      </div>

      <div
        v-if="error"
        class="mt-3 flex items-center gap-2 rounded-xl px-3 py-2 text-xs"
        style="background: var(--fr-danger-soft); color: var(--fr-danger)"
        role="alert"
      >
        <AlertCircle class="h-4 w-4 shrink-0" />
        <span>{{ error }}</span>
      </div>

      <div class="mt-5 flex justify-end gap-2">
        <button
          type="button"
          class="fr-btn-secondary h-9 rounded-lg px-3.5 text-xs font-medium"
          :disabled="busy"
          @click="$emit('close')"
        >
          {{ t('cancel') }}
        </button>
        <button
          type="button"
          :disabled="!canConfirm"
          :class="tone === 'danger' ? 'fr-btn-danger' : 'fr-btn-primary'"
          class="h-9 rounded-lg px-4 text-xs font-medium"
          @click="emit('confirm')"
        >
          {{ busy ? t('working') : confirmLabel }}
        </button>
      </div>
    </div>
  </div>
</template>
