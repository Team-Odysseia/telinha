<script setup lang="ts">
import { computed } from "vue";
import type { SparkSeries } from "../types";

const props = withDefaults(
  defineProps<{
    title: string;
    unit: string;
    series: SparkSeries[];
    /** amostras visíveis (1 por segundo) */
    capacity?: number;
    /** máximo mínimo da escala, para a linha não "pular" com valores pequenos */
    floor?: number;
    digits?: number;
  }>(),
  { capacity: 60, floor: 1, digits: 0 },
);

const W = 100;
const H = 40;

const fmt = (v: number | null | undefined) =>
  v == null ? "—" : v.toLocaleString("pt-BR", { maximumFractionDigits: props.digits, minimumFractionDigits: props.digits });

const peak = computed(() => {
  let m = 0;
  for (const s of props.series) for (const v of s.values) if (v != null && v > m) m = v;
  return m;
});
const scale = computed(() => Math.max(peak.value, props.floor) * 1.1);

/** Séries com pelo menos um ponto na janela (a do 360p some quando está desligada). */
const visible = computed(() => props.series.filter((s) => s.values.some((v) => v != null)));

function points(values: (number | null)[]) {
  const vals = values.slice(-props.capacity);
  const offset = props.capacity - vals.length;
  const step = W / Math.max(props.capacity - 1, 1);
  return vals.map((v, i) => (v == null ? null : { x: (offset + i) * step, y: H - (v / scale.value) * H }));
}

function linePath(values: (number | null)[]) {
  let d = "";
  let pen = false;
  for (const p of points(values)) {
    if (!p) {
      pen = false;
      continue;
    }
    d += `${pen ? "L" : "M"}${p.x.toFixed(2)} ${p.y.toFixed(2)}`;
    pen = true;
  }
  return d;
}

function areaPath(values: (number | null)[]) {
  // Preenche só o trecho contínuo mais recente (o caso normal é a janela toda).
  const pts = points(values);
  let start = pts.length;
  while (start > 0 && pts[start - 1]) start--;
  const run = pts.slice(start) as { x: number; y: number }[];
  if (run.length < 2) return "";
  return `M${run[0].x.toFixed(2)} ${H}` + run.map((p) => `L${p.x.toFixed(2)} ${p.y.toFixed(2)}`).join("") + `L${run[run.length - 1].x.toFixed(2)} ${H}Z`;
}

const current = (s: SparkSeries) => s.values[s.values.length - 1] ?? null;
</script>

<template>
  <div class="flex min-w-0 flex-col gap-1 rounded-lg bg-panel-2 px-3 py-2">
    <div class="flex items-baseline gap-2 text-xs">
      <span class="font-semibold">{{ title }}</span>
      <span class="ml-auto text-muted">máx {{ fmt(peak) }}</span>
    </div>
    <div class="flex flex-wrap items-baseline gap-x-3 text-xs">
      <span v-for="s in (visible.length ? visible : series.slice(0, 1))" :key="s.label" class="flex items-baseline gap-1">
        <span v-if="visible.length > 1" class="inline-block h-2 w-2 rounded-full" :style="{ background: s.color }" />
        <span v-if="visible.length > 1" class="text-muted">{{ s.label }}</span>
        <span class="text-base font-semibold tabular-nums" :style="{ color: s.color }">{{ fmt(current(s)) }}</span>
      </span>
      <span class="text-muted">{{ unit }}</span>
    </div>
    <svg :viewBox="`0 0 ${W} ${H}`" preserveAspectRatio="none" class="h-14 w-full overflow-visible" role="img" :aria-label="title">
      <line x1="0" :y1="H - (peak / scale) * H" :x2="W" :y2="H - (peak / scale) * H" stroke="var(--color-line)" stroke-dasharray="2 2" vector-effect="non-scaling-stroke" />
      <line x1="0" :y1="H" :x2="W" :y2="H" stroke="var(--color-line)" vector-effect="non-scaling-stroke" />
      <path v-if="visible[0]" :d="areaPath(visible[0].values)" :fill="visible[0].color" fill-opacity="0.12" />
      <path
        v-for="s in visible"
        :key="s.label"
        :d="linePath(s.values)"
        fill="none"
        :stroke="s.color"
        stroke-width="1.5"
        stroke-linejoin="round"
        stroke-linecap="round"
        vector-effect="non-scaling-stroke"
      />
    </svg>
  </div>
</template>
