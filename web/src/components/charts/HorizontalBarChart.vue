<script setup lang="ts">
import { computed } from 'vue';

export interface HorizontalBarItem {
  key: string;
  label: string;
  sublabel?: string;
  value: number;
  displayValue: string;
  color?: string;
  pctOverride?: number;
}

const props = withDefaults(
  defineProps<{
    items: HorizontalBarItem[];
    emptyText?: string;
    clickable?: boolean;
  }>(),
  {
    emptyText: 'No data',
    clickable: false,
  },
);

const emit = defineEmits<{
  select: [key: string];
}>();

const maxVal = computed(() => Math.max(1, ...props.items.map((item) => item.value)));

function barWidth(item: HorizontalBarItem): number {
  if (typeof item.pctOverride === 'number') {
    return Math.min(100, Math.max(item.value > 0 ? 3 : 0, item.pctOverride));
  }
  if (item.value <= 0) return 0;
  return Math.max(3, Math.round((item.value / maxVal.value) * 100));
}
</script>

<template>
  <div v-if="items.length === 0" class="rounded-xl py-8 text-center text-xs" style="background: var(--fr-surface-soft); color: var(--fr-muted)">
    {{ emptyText }}
  </div>

  <div v-else class="space-y-3">
    <component
      :is="clickable ? 'button' : 'div'"
      v-for="item in items"
      :key="item.key"
      :type="clickable ? 'button' : undefined"
      class="block w-full text-left"
      :class="clickable ? 'rounded-xl p-2.5 transition-colors hover:opacity-95' : ''"
      :style="clickable ? 'background: var(--fr-surface-soft); border: 1px solid var(--fr-line)' : undefined"
      @click="clickable && emit('select', item.key)"
    >
      <div class="flex items-center justify-between gap-2 text-xs">
        <div class="flex min-w-0 items-center gap-2">
          <span class="truncate font-medium" style="color: var(--fr-ink)">{{ item.label }}</span>
          <span v-if="item.sublabel" class="shrink-0 text-[11px]" style="color: var(--fr-muted)">
            {{ item.sublabel }}
          </span>
        </div>
        <span class="tabular-nums shrink-0 font-mono text-[11px] font-medium" style="color: var(--fr-muted)">
          {{ item.displayValue }}
        </span>
      </div>
      <div class="mt-1.5 h-2 w-full overflow-hidden rounded-full" style="background: var(--fr-line)">
        <div
          class="h-full rounded-full transition-all duration-300"
          :style="{
            width: `${barWidth(item)}%`,
            background: item.color || 'var(--fr-brand)',
          }"
        />
      </div>
    </component>
  </div>
</template>
