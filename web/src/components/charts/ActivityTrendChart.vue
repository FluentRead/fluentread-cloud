<script setup lang="ts">
import { computed, ref } from 'vue';
import { formatShortDate } from '@/lib/format';

export interface ChartSeries {
  key: string;
  label: string;
  color: string;
  values: number[];
}

const props = withDefaults(
  defineProps<{
    dates: string[];
    series: ChartSeries[];
    height?: number;
    mode?: 'line' | 'stacked-bar';
    emptyText?: string;
  }>(),
  {
    height: 220,
    mode: 'line',
    emptyText: 'No data',
  },
);

const hiddenKeys = ref<Set<string>>(new Set());
const hoverIdx = ref<number | null>(null);
const svgRef = ref<SVGSVGElement | null>(null);

const viewWidth = 640;
const viewHeight = computed(() => props.height);
const padTop = 16;
const padRight = 16;
const padBottom = 28;
const padLeft = 36;

const plotWidth = computed(() => viewWidth - padLeft - padRight);
const plotHeight = computed(() => viewHeight.value - padTop - padBottom);

const activeSeries = computed(() =>
  props.series.filter((s) => !hiddenKeys.value.has(s.key)),
);

const hasAnyData = computed(() => {
  if (props.dates.length === 0) return false;
  return props.series.some((s) => s.values.some((v) => v > 0));
});

const maxValue = computed(() => {
  const n = props.dates.length;
  if (n === 0 || activeSeries.value.length === 0) return 4;

  let peak = 0;
  if (props.mode === 'stacked-bar') {
    for (let i = 0; i < n; i++) {
      let sum = 0;
      for (const s of activeSeries.value) {
        sum += s.values[i] ?? 0;
      }
      if (sum > peak) peak = sum;
    }
  } else {
    for (const s of activeSeries.value) {
      for (const v of s.values) {
        if (v > peak) peak = v;
      }
    }
  }
  if (peak <= 0) return 4;
  // Round up to a clean tick ceiling
  const mag = Math.pow(10, Math.floor(Math.log10(peak)));
  const norm = peak / mag;
  const nice = norm <= 1 ? 1 : norm <= 2 ? 2 : norm <= 5 ? 5 : 10;
  return Math.max(4, Math.ceil((nice * mag) / 4) * 4);
});

const yTicks = computed(() => {
  const max = maxValue.value;
  return [0, 0.25, 0.5, 0.75, 1].map((ratio) => ({
    value: Math.round(max * ratio),
    y: padTop + plotHeight.value * (1 - ratio),
  }));
});

function xForIndex(i: number): number {
  const n = props.dates.length;
  if (n <= 1) return padLeft + plotWidth.value / 2;
  if (props.mode === 'stacked-bar') {
    const step = plotWidth.value / n;
    return padLeft + step * i + step / 2;
  }
  return padLeft + (plotWidth.value * i) / (n - 1);
}

function yForValue(val: number): number {
  const ratio = Math.min(1, Math.max(0, val / maxValue.value));
  return padTop + plotHeight.value * (1 - ratio);
}

function buildSmoothPath(values: number[]): string {
  if (values.length === 0) return '';
  const pts = values.map((v, i) => ({ x: xForIndex(i), y: yForValue(v) }));
  if (pts.length === 1) return `M ${pts[0].x} ${pts[0].y}`;
  let d = `M ${pts[0].x.toFixed(1)} ${pts[0].y.toFixed(1)}`;
  for (let i = 0; i < pts.length - 1; i++) {
    const p0 = pts[i];
    const p1 = pts[i + 1];
    const cx = ((p0.x + p1.x) / 2).toFixed(1);
    d += ` C ${cx} ${p0.y.toFixed(1)}, ${cx} ${p1.y.toFixed(1)}, ${p1.x.toFixed(1)} ${p1.y.toFixed(1)}`;
  }
  return d;
}

function buildAreaPath(values: number[]): string {
  if (values.length === 0) return '';
  const line = buildSmoothPath(values);
  const baseY = (padTop + plotHeight.value).toFixed(1);
  const lastX = xForIndex(values.length - 1).toFixed(1);
  const firstX = xForIndex(0).toFixed(1);
  return `${line} L ${lastX} ${baseY} L ${firstX} ${baseY} Z`;
}

const barWidth = computed(() => {
  const n = Math.max(1, props.dates.length);
  const slot = plotWidth.value / n;
  return Math.max(6, Math.min(28, slot * 0.58));
});

const stackedBars = computed(() => {
  if (props.mode !== 'stacked-bar') return [];
  return props.dates.map((_, idx) => {
    let acc = 0;
    const segments = activeSeries.value.map((s) => {
      const val = s.values[idx] ?? 0;
      const yBottom = yForValue(acc);
      acc += val;
      const yTop = yForValue(acc);
      return {
        key: s.key,
        color: s.color,
        x: xForIndex(idx) - barWidth.value / 2,
        y: yTop,
        height: Math.max(0, yBottom - yTop),
        value: val,
      };
    });
    return { idx, segments };
  });
});

const xAxisLabels = computed(() => {
  const n = props.dates.length;
  if (n === 0) return [];
  const maxLabels = n <= 7 ? n : n <= 14 ? 7 : 6;
  const step = Math.max(1, Math.ceil((n - 1) / Math.max(1, maxLabels - 1)));
  const idxs = new Set<number>([0, n - 1]);
  for (let i = 0; i < n; i += step) idxs.add(i);
  return Array.from(idxs)
    .sort((a, b) => a - b)
    .map((idx) => ({
      idx,
      x: xForIndex(idx),
      label: formatShortDate(props.dates[idx]),
    }));
});

function toggleSeries(key: string) {
  const next = new Set(hiddenKeys.value);
  if (next.has(key)) {
    next.delete(key);
  } else if (next.size < props.series.length - 1) {
    next.add(key);
  }
  hiddenKeys.value = next;
}

function handlePointerMove(e: PointerEvent) {
  const svg = svgRef.value;
  const n = props.dates.length;
  if (!svg || n === 0) return;
  const rect = svg.getBoundingClientRect();
  if (rect.width <= 0) return;
  const relX = ((e.clientX - rect.left) / rect.width) * viewWidth;
  let closest = 0;
  let bestDist = Infinity;
  for (let i = 0; i < n; i++) {
    const dist = Math.abs(xForIndex(i) - relX);
    if (dist < bestDist) {
      bestDist = dist;
      closest = i;
    }
  }
  hoverIdx.value = closest;
}

function handlePointerLeave() {
  hoverIdx.value = null;
}

const tooltipLeftPct = computed(() => {
  if (hoverIdx.value === null) return 50;
  return (xForIndex(hoverIdx.value) / viewWidth) * 100;
});

const hoveredDate = computed(() =>
  hoverIdx.value !== null ? props.dates[hoverIdx.value] : '',
);
</script>

<template>
  <div class="space-y-3">
    <!-- Interactive Series Legend -->
    <div class="flex flex-wrap items-center gap-2">
      <button
        v-for="s in series"
        :key="s.key"
        type="button"
        class="inline-flex items-center gap-1.5 rounded-full px-2.5 py-1 text-[11px] font-medium transition-opacity"
        :style="{
          background: hiddenKeys.has(s.key) ? 'var(--fr-surface-soft)' : 'var(--fr-surface)',
          border: '1px solid var(--fr-line)',
          color: hiddenKeys.has(s.key) ? 'var(--fr-muted)' : 'var(--fr-ink)',
          opacity: hiddenKeys.has(s.key) ? 0.55 : 1,
        }"
        @click="toggleSeries(s.key)"
      >
        <span class="h-2 w-2 rounded-full" :style="{ background: s.color }" />
        <span>{{ s.label }}</span>
        <span class="tabular-nums font-semibold" style="color: var(--fr-muted)">
          {{ s.values.reduce((acc, v) => acc + v, 0) }}
        </span>
      </button>
    </div>

    <!-- SVG Canvas -->
    <div v-if="dates.length === 0" class="rounded-xl py-12 text-center text-xs" style="background: var(--fr-surface-soft); color: var(--fr-muted)">
      {{ emptyText }}
    </div>

    <div v-else class="relative select-none">
      <svg
        ref="svgRef"
        :viewBox="`0 0 ${viewWidth} ${viewHeight}`"
        class="block h-auto w-full overflow-visible"
        role="img"
        aria-label="Activity trend chart"
        @pointermove="handlePointerMove"
        @pointerleave="handlePointerLeave"
      >
        <defs>
          <linearGradient
            v-for="s in activeSeries"
            :id="`grad-${s.key}`"
            :key="`grad-${s.key}`"
            x1="0"
            y1="0"
            x2="0"
            y2="1"
          >
            <stop offset="0%" :stop-color="s.color" stop-opacity="0.22" />
            <stop offset="100%" :stop-color="s.color" stop-opacity="0.01" />
          </linearGradient>
        </defs>

        <!-- Horizontal Grid Lines & Y Labels -->
        <g>
          <template v-for="tick in yTicks" :key="tick.value">
            <line
              :x1="padLeft"
              :x2="viewWidth - padRight"
              :y1="tick.y"
              :y2="tick.y"
              stroke="var(--fr-chart-grid)"
              stroke-width="1"
              :stroke-dasharray="tick.value === 0 ? undefined : '3 3'"
            />
            <text
              :x="padLeft - 8"
              :y="tick.y + 3.5"
              text-anchor="end"
              fill="var(--fr-chart-axis)"
              font-size="10"
              class="tabular-nums"
            >
              {{ tick.value }}
            </text>
          </template>
        </g>

        <!-- Line / Area Mode -->
        <g v-if="mode === 'line'">
          <template v-for="s in activeSeries" :key="`area-${s.key}`">
            <path
              :d="buildAreaPath(s.values)"
              :fill="`url(#grad-${s.key})`"
            />
          </template>
          <template v-for="s in activeSeries" :key="`line-${s.key}`">
            <path
              :d="buildSmoothPath(s.values)"
              fill="none"
              :stroke="s.color"
              stroke-width="2.2"
              stroke-linecap="round"
              stroke-linejoin="round"
            />
          </template>
        </g>

        <!-- Stacked Bar Mode -->
        <g v-else>
          <g v-for="bar in stackedBars" :key="bar.idx">
            <rect
              v-for="seg in bar.segments"
              :key="seg.key"
              :x="seg.x"
              :y="seg.y"
              :width="barWidth"
              :height="seg.height"
              :fill="seg.color"
              :opacity="hoverIdx === null || hoverIdx === bar.idx ? 0.9 : 0.45"
              rx="2.5"
            />
          </g>
        </g>

        <!-- Hover Crosshair & Points -->
        <g v-if="hoverIdx !== null">
          <line
            :x1="xForIndex(hoverIdx)"
            :x2="xForIndex(hoverIdx)"
            :y1="padTop"
            :y2="padTop + plotHeight"
            stroke="var(--fr-line-strong)"
            stroke-width="1"
            stroke-dasharray="3 3"
          />
          <template v-if="mode === 'line'">
            <circle
              v-for="s in activeSeries"
              :key="`pt-${s.key}`"
              :cx="xForIndex(hoverIdx)"
              :cy="yForValue(s.values[hoverIdx] ?? 0)"
              r="4"
              :fill="s.color"
              stroke="var(--fr-surface)"
              stroke-width="2"
            />
          </template>
        </g>

        <!-- X Axis Labels -->
        <g>
          <text
            v-for="item in xAxisLabels"
            :key="item.idx"
            :x="item.x"
            :y="viewHeight - 6"
            text-anchor="middle"
            fill="var(--fr-chart-axis)"
            font-size="10"
            class="tabular-nums"
          >
            {{ item.label }}
          </text>
        </g>

        <!-- Zero-data subtle notice -->
        <text
          v-if="!hasAnyData"
          :x="padLeft + plotWidth / 2"
          :y="padTop + plotHeight / 2"
          text-anchor="middle"
          fill="var(--fr-muted)"
          font-size="11"
        >
          {{ emptyText }}
        </text>
      </svg>

      <!-- Floating Hover Tooltip -->
      <div
        v-if="hoverIdx !== null"
        class="pointer-events-none absolute top-2 z-10 min-w-[140px] rounded-xl px-3 py-2 text-[11px]"
        :style="{
          left: tooltipLeftPct > 65 ? undefined : `calc(${tooltipLeftPct}% + 10px)`,
          right: tooltipLeftPct > 65 ? `calc(${100 - tooltipLeftPct}% + 10px)` : undefined,
          background: 'var(--fr-surface-elevated)',
          border: '1px solid var(--fr-line-strong)',
          boxShadow: 'var(--fr-shadow-md)',
          color: 'var(--fr-ink)',
        }"
      >
        <div class="tabular-nums font-semibold" style="color: var(--fr-ink)">
          {{ hoveredDate }}
        </div>
        <div class="mt-1.5 space-y-1">
          <div
            v-for="s in activeSeries"
            :key="`tt-${s.key}`"
            class="flex items-center justify-between gap-3"
          >
            <span class="inline-flex items-center gap-1.5" style="color: var(--fr-muted)">
              <span class="h-2 w-2 rounded-full" :style="{ background: s.color }" />
              {{ s.label }}
            </span>
            <span class="tabular-nums font-mono font-semibold" style="color: var(--fr-ink)">
              {{ s.values[hoverIdx] ?? 0 }}
            </span>
          </div>
        </div>
      </div>
    </div>
  </div>
</template>
