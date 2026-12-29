<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from "vue";
import { invoke } from "@tauri-apps/api/core";
import { listen, type UnlistenFn } from "@tauri-apps/api/event";
import Sparkline from "./Sparkline.vue";
import type { SparkSeries, StreamStats, UiState } from "../types";

const props = defineProps<{ state: UiState; sourceTitle: string | null }>();

const WINDOW = 60;
const preview = ref<string | null>(null);
const last = ref<StreamStats | null>(null);
const high = ref<number[]>([]);
const low = ref<(number | null)[]>([]);
const dropped = ref<number[]>([]);
const unlisten: UnlistenFn[] = [];

const push = <T,>(arr: T[], v: T) => {
  arr.push(v);
  if (arr.length > WINDOW) arr.splice(0, arr.length - WINDOW);
};

function clear() {
  preview.value = null;
  last.value = null;
  high.value = [];
  low.value = [];
  dropped.value = [];
}

// Os históricos só valem para a transmissão atual.
watch(
  () => props.state.streaming,
  (s) => {
    if (s !== "live") clear();
  },
);

onMounted(async () => {
  unlisten.push(await listen<string>("preview", (e) => (preview.value = e.payload)));
  unlisten.push(
    await listen<StreamStats>("stats", (e) => {
      const s = e.payload;
      last.value = s;
      push(high.value, s.highKbps);
      push(low.value, s.lowKbps);
      push(dropped.value, s.droppedFps);
    }),
  );
});
onBeforeUnmount(() => unlisten.forEach((u) => u()));

const bitrate = computed<SparkSeries[]>(() => [
  { label: "720p", color: "var(--color-accent)", values: high.value },
  { label: "360p", color: "var(--color-accent-2)", values: low.value },
]);
const drops = computed<SparkSeries[]>(() => [{ label: "perdidos", color: "var(--color-danger)", values: dropped.value }]);

const limitation = computed(() => {
  switch (last.value?.limitation) {
    case "cpu":
      return "Limitado pela CPU";
    case "bandwidth":
      return "Limitado pela rede";
    case "other":
      return "Qualidade limitada";
    default:
      return null;
  }
});

const stop = () => invoke("stop_stream");
</script>

<template>
  <section class="flex min-h-0 flex-1 flex-col gap-3 rounded-xl border border-danger/50 bg-danger/10 p-4" data-testid="live-card">
    <div class="flex shrink-0 items-center gap-3">
      <p v-if="state.streaming === 'starting'" class="font-semibold">Conectando…</p>
      <template v-else>
        <p class="font-semibold">🔴 Ao vivo</p>
        <p class="text-sm">👁 {{ state.viewers }} assistindo</p>
      </template>
      <p v-if="sourceTitle" class="ml-auto min-w-0 truncate text-sm text-muted" :title="sourceTitle">{{ sourceTitle }}</p>
    </div>

    <p v-if="state.idleWarning" class="shrink-0 text-sm text-accent-2">
      Ninguém está assistindo. A transmissão para em {{ state.idleWarning }} s se continuar assim.
    </p>

    <div class="-mx-1 flex min-h-0 flex-1 flex-col gap-3 overflow-y-auto px-1">
      <figure class="flex shrink-0 flex-col gap-1">
        <div class="preview relative mx-auto aspect-video overflow-hidden rounded-lg border border-line bg-black">
          <img v-if="preview" :src="preview" alt="Prévia da transmissão" class="h-full w-full object-contain" draggable="false" />
          <p v-else class="absolute inset-0 grid place-items-center text-sm text-muted">Aguardando a prévia…</p>
          <span
            v-if="state.lowLayer"
            class="absolute top-2 right-2 rounded-md bg-bg/80 px-2 py-0.5 text-xs text-accent-2"
            title="Alguém está assistindo em 360p"
          >
            360p ligado
          </span>
        </div>
        <figcaption class="preview mx-auto text-xs text-muted">O que a sala está vendo</figcaption>
      </figure>

      <div class="grid shrink-0 grid-cols-2 gap-2">
        <Sparkline title="Bitrate" unit="kbps" :series="bitrate" :capacity="WINDOW" :floor="200" />
        <Sparkline title="Frames perdidos" unit="por s" :series="drops" :capacity="WINDOW" :floor="5" />
      </div>
      <p v-if="limitation || last" class="flex shrink-0 items-center gap-2 text-xs">
        <span v-if="limitation" class="rounded-md bg-accent-2/15 px-2 py-0.5 text-accent-2">{{ limitation }}</span>
        <span v-if="last" class="ml-auto text-muted tabular-nums">{{ Math.round(last.fps) }} fps</span>
      </p>
    </div>
    <button class="shrink-0 rounded-lg bg-danger px-4 py-2.5 font-semibold text-bg" @click="stop">Parar transmissão</button>
  </section>
</template>

<style scoped>
/* A prévia cresce com a janela, mas deixa espaço para os gráficos e o botão Parar sem rolar. */
.preview {
  width: min(100%, max(16rem, calc((100vh - 34rem) * 16 / 9)));
}
</style>
