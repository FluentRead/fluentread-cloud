<script setup lang="ts">
import { computed } from 'vue';
import { ChevronLeft, ChevronRight } from 'lucide-vue-next';
import { useI18n } from '@/lib/i18n';

const props = withDefaults(
  defineProps<{
    page: number;
    limit: number;
    total: number;
    loading?: boolean;
    pageSizes?: number[];
  }>(),
  {
    loading: false,
  },
);

const emit = defineEmits<{
  'update:page': [page: number];
  'update:limit': [limit: number];
}>();

const { t } = useI18n();

const totalPages = computed(() => Math.max(1, Math.ceil(props.total / Math.max(1, props.limit))));

const rangeStart = computed(() => (props.total === 0 ? 0 : (props.page - 1) * props.limit + 1));
const rangeEnd = computed(() => Math.min(props.total, props.page * props.limit));

const visiblePages = computed<Array<number | 'ellipsis-left' | 'ellipsis-right'>>(() => {
  const tp = totalPages.value;
  const cur = props.page;
  if (tp <= 7) {
    return Array.from({ length: tp }, (_, i) => i + 1);
  }
  const items: Array<number | 'ellipsis-left' | 'ellipsis-right'> = [1];
  if (cur > 3) items.push('ellipsis-left');
  const start = Math.max(2, cur - 1);
  const end = Math.min(tp - 1, cur + 1);
  for (let p = start; p <= end; p++) items.push(p);
  if (cur < tp - 2) items.push('ellipsis-right');
  items.push(tp);
  return items;
});

function go(next: number) {
  if (props.loading || next < 1 || next > totalPages.value || next === props.page) return;
  emit('update:page', next);
}

function onLimitChange(event: Event) {
  const val = Number((event.target as HTMLSelectElement).value);
  if (Number.isFinite(val) && val > 0) {
    emit('update:limit', val);
  }
}
</script>

<template>
  <div
    class="flex flex-wrap items-center justify-between gap-3 border-t px-4 py-3 text-xs"
    style="border-color: var(--fr-line); color: var(--fr-muted)"
  >
    <div class="flex flex-wrap items-center gap-3">
      <span class="tabular-nums">
        {{ t('paginationShowing', { start: rangeStart, end: rangeEnd, total }) }}
      </span>
      <select
        v-if="pageSizes && pageSizes.length > 0"
        :value="limit"
        :disabled="loading"
        class="fr-input h-7 px-2 text-xs"
        :aria-label="t('paginationPerPage')"
        @change="onLimitChange"
      >
        <option v-for="size in pageSizes" :key="size" :value="size">
          {{ size }} / {{ t('paginationPageUnit') }}
        </option>
      </select>
    </div>

    <div v-if="totalPages > 1" class="flex items-center gap-1">
      <button
        type="button"
        class="fr-btn-secondary inline-flex h-8 items-center gap-1 rounded-lg px-2.5 text-xs font-medium"
        :disabled="loading || page <= 1"
        :aria-label="t('prevPage')"
        @click="go(page - 1)"
      >
        <ChevronLeft class="h-3.5 w-3.5" />
        <span class="hidden sm:inline">{{ t('prevPage') }}</span>
      </button>

      <template v-for="item in visiblePages" :key="String(item)">
        <span v-if="typeof item !== 'number'" class="px-1.5 select-none">…</span>
        <button
          v-else
          type="button"
          class="tabular-nums inline-flex h-8 min-w-8 items-center justify-center rounded-lg px-2 text-xs font-medium transition-colors"
          :disabled="loading"
          :style="
            item === page
              ? 'background: var(--fr-brand-soft); color: var(--fr-brand-on-soft); border: 1px solid var(--fr-brand-border)'
              : 'background: var(--fr-surface); color: var(--fr-muted); border: 1px solid transparent'
          "
          :aria-current="item === page ? 'page' : undefined"
          @click="go(item)"
        >
          {{ item }}
        </button>
      </template>

      <button
        type="button"
        class="fr-btn-secondary inline-flex h-8 items-center gap-1 rounded-lg px-2.5 text-xs font-medium"
        :disabled="loading || page >= totalPages"
        :aria-label="t('nextPage')"
        @click="go(page + 1)"
      >
        <span class="hidden sm:inline">{{ t('nextPage') }}</span>
        <ChevronRight class="h-3.5 w-3.5" />
      </button>
    </div>
  </div>
</template>
