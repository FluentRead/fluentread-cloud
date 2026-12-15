<script setup lang="ts">
import { computed, ref } from 'vue';

export interface DonutSegment {
  key: string;
  label: string;
  value: number;
  displayValue?: string;
  color: string;
}

const props = withDefaults(
  defineProps<{
    segments: DonutSegment[];
    centerLabel: string;
    centerValue: string;
    size?: number;
    strokeWidth?: number;
  }>(),
  {
    size: 148,
    strokeWidth: 16,
  },
);

const hoveredKey = ref<string | null>(null);

const radius = computed(() => (props.size - props.strokeWidth) / 2);
const circumference = computed(() => 2 * Math.PI * radius.value);
const total = computed(() => props.segments.reduce((acc, s) => acc + Math.max(0, s.value), 0));

const arcs = computed(() => {
  const sum = total.value;
  if (sum <= 0) return [];
  let offset = 0;
  return props.segments
    .filter((s) => s.value > 0)
    .map((s) => {
      const frac = s.value / sum;
      const len = frac * circumference.value;
      const gap = props.segments.filter((x) => x.value > 0).length > 1 ? 2.5 : 0;
      const arc = {
        ...s,
        pct: Math.round(frac * 100),
        dasharray: `${Math.max(1, len - gap)} ${circumference.value}`,
        dashoffset: -offset,
      };
      offset += len;
      return arc;
    });
});

const activeSegment = computed(() =>
  hoveredKey.value ? arcs.value.find((a) => a.key === hoveredKey.value) ?? null : null,
);
</script>

<template>
  <div class="flex flex-col items-center gap-4 sm:flex-row sm:items-center">
    <div class="relative shrink-0" :style="{ width: `${size}px`, height: `${size}px` }">
      <svg
        :width="size"
        :height="size"
        :viewBox="`0 0 ${size} ${size}`"
        class="-rotate-90"
        role="img"
        :aria-label="centerLabel"
      >
        <circle
          :cx="size / 2"
          :cy="size / 2"
          :r="radius"
          fill="none"
          stroke="var(--fr-line)"
          :stroke-width="strokeWidth"
        />
        <circle
          v-for="arc in arcs"
          :key="arc.key"
          :cx="size / 2"
          :cy="size / 2"
          :r="radius"
          fill="none"
          :stroke="arc.color"
          :stroke-width="hoveredKey === arc.key ? strokeWidth + 3 : strokeWidth"
          :stroke-dasharray="arc.dasharray"
          :stroke-dashoffset="arc.dashoffset"
          stroke-linecap="butt"
          class="cursor-pointer transition-all duration-150"
          :opacity="hoveredKey && hoveredKey !== arc.key ? 0.45 : 1"
          @mouseenter="hoveredKey = arc.key"
          @mouseleave="hoveredKey = null"
        />
      </svg>

      <div class="pointer-events-none absolute inset-0 flex flex-col items-center justify-center text-center">
        <span class="tabular-nums text-lg font-semibold leading-tight" style="color: var(--fr-ink)">
          {{ activeSegment ? (activeSegment.displayValue ?? activeSegment.value) : centerValue }}
        </span>
        <span class="mt-0.5 max-w-[92px] truncate text-[10px] font-medium" style="color: var(--fr-muted)">
          {{ activeSegment ? activeSegment.label : centerLabel }}
        </span>
      </div>
    </div>

    <ul class="min-w-0 flex-1 space-y-2 text-xs">
      <li
        v-for="seg in segments"
        :key="seg.key"
        class="flex cursor-pointer items-center justify-between gap-2 rounded-lg px-2 py-1 transition-colors"
        :style="
          hoveredKey === seg.key
            ? 'background: var(--fr-surface-soft)'
            : 'background: transparent'
        "
        @mouseenter="hoveredKey = seg.key"
        @mouseleave="hoveredKey = null"
      >
        <span class="flex min-w-0 items-center gap-2">
          <span class="h-2.5 w-2.5 shrink-0 rounded-full" :style="{ background: seg.color }" />
          <span class="truncate" style="color: var(--fr-ink)">{{ seg.label }}</span>
        </span>
        <span class="tabular-nums shrink-0 font-mono text-[11px] font-medium" style="color: var(--fr-muted)">
          {{ seg.displayValue ?? seg.value }}
          <span v-if="total > 0" class="ml-1 opacity-75">
            ({{ Math.round((seg.value / total) * 100) }}%)
          </span>
        </span>
      </li>
    </ul>
  </div>
</template>
