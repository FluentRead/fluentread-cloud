<script setup lang="ts">
import { computed, ref, watch } from 'vue';
import FrIcon from '@/components/FrIcon.vue';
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
    showReason?: boolean;
    busy?: boolean;
    error?: string;
  }>(),
  {
    tone: 'danger',
    showReason: false,
    busy: false,
    error: '',
  },
);

const emit = defineEmits<{
  close: [];
  confirm: [reason: string];
}>();

const { t } = useI18n();
const typedInput = ref('');
const reasonInput = ref('');

watch(
  () => props.open,
  (isOpen) => {
    if (isOpen) {
      typedInput.value = '';
      reasonInput.value = '';
    }
  },
);

const canConfirm = computed(() => {
  if (props.busy) return false;
  if (!props.requireTypedText) return true;
  return typedInput.value.trim().toLowerCase() === props.requireTypedText.trim().toLowerCase();
});

function submitConfirm() {
  if (!canConfirm.value) return;
  emit('confirm', reasonInput.value.trim());
}
</script>

<template>
  <div
    v-if="open"
    class="fixed inset-0 z-[60] flex items-center justify-center bg-black/50 p-4"
    @click.self="$emit('close')"
  >
    <div
      role="dialog"
      aria-modal="true"
      aria-labelledby="fr-confirm-modal-title"
      class="fr-card w-full max-w-md p-5"
      style="box-shadow: var(--fr-shadow-lg)"
    >
      <div class="flex items-start justify-between gap-3">
        <div class="flex items-center gap-2">
          <FrIcon
            :name="tone === 'danger' ? 'alert-circle' : 'alert-triangle'"
            :size="18"
            :style="{ color: tone === 'danger' ? 'var(--fr-danger)' : 'var(--fr-warning)' }"
          />
          <h3
            id="fr-confirm-modal-title"
            class="text-sm font-semibold"
            :style="{ color: tone === 'danger' ? 'var(--fr-danger)' : 'var(--fr-ink)' }"
          >
            {{ title }}
          </h3>
        </div>
        <button
          type="button"
          class="fr-btn-ghost inline-flex h-7 w-7 items-center justify-center"
          :aria-label="t('close')"
          :disabled="busy"
          @click="$emit('close')"
        >
          <FrIcon name="close" :size="15" />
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
          class="fr-input h-9 w-full px-3 font-mono text-xs"
          :placeholder="typedPlaceholder || requireTypedText"
          @keydown.enter.prevent="submitConfirm"
        />
      </div>

      <div v-if="showReason" class="mt-3">
        <label class="block text-[11px] font-medium" style="color: var(--fr-muted)">
          {{ t('reasonLabel') }}
        </label>
        <input
          v-model="reasonInput"
          type="text"
          maxlength="240"
          class="fr-input mt-1 h-9 w-full px-3 text-xs"
          :placeholder="t('reasonPlaceholder')"
          @keydown.enter.prevent="submitConfirm"
        />
      </div>

      <div
        v-if="error"
        class="mt-3 flex items-center gap-2 rounded-lg px-3 py-2 text-xs"
        style="background: var(--fr-danger-soft); color: var(--fr-danger)"
        role="alert"
      >
        <FrIcon name="alert-circle" :size="14" class="shrink-0" />
        <span>{{ error }}</span>
      </div>

      <div class="mt-5 flex justify-end gap-2">
        <button
          type="button"
          class="fr-btn-secondary h-9 px-3.5 text-xs font-medium"
          :disabled="busy"
          @click="$emit('close')"
        >
          {{ t('cancel') }}
        </button>
        <button
          type="button"
          :disabled="!canConfirm"
          :class="tone === 'danger' ? 'fr-btn-danger' : 'fr-btn-primary'"
          class="h-9 px-4 text-xs font-medium"
          @click="submitConfirm"
        >
          {{ busy ? t('working') : confirmLabel }}
        </button>
      </div>
    </div>
  </div>
</template>
