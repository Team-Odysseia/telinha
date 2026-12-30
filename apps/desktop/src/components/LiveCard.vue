<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from "vue";
import { Channel, invoke } from "@tauri-apps/api/core";
import { listen, type UnlistenFn } from "@tauri-apps/api/event";
import Sparkline from "./Sparkline.vue";
import type { SparkSeries, StreamStats, UiState } from "../types";
import ModeToggle from "./ModeToggle.vue";

const props = defineProps<{ state: UiState; sourceTitle: string | null }>();
defineEmits<{ change: [] }>();

const WINDOW = 60;
// Prévia ao vivo: JPEG cru por quadro, pelo canal binário, desenhado num canvas.
const canvas = ref<HTMLCanvasElement | null>(null);
const hasFrame = ref(false);
let subscribed = false;
let decoding = false;

async function drawFrame(buf: ArrayBuffer) {
  if (decoding) return; // ainda desenhando o anterior: pula este quadro
  decoding = true;
  try {
    const bmp = await createImageBitmap(new Blob([buf], { type: "image/jpeg" }));
    const c = canvas.value;
    if (c) {
      if (c.width !== bmp.width || c.height !== bmp.height) {
        c.width = bmp.width;
        c.height = bmp.height;
      }
      c.getContext("2d")?.drawImage(bmp, 0, 0);
      hasFrame.value = true;
    }
    bmp.close();
  } catch {
    /* quadro inválido: espera o próximo */
  } finally {
    decoding = false;
  }
}

/** Assina a prévia só enquanto a janela está visível (escondida, a captura economiza). */
async function syncSubscription() {
  const want = document.visibilityState === "visible";
  if (want === subscribed) return;
  subscribed = want;
  if (want) {
    const channel = new Channel<ArrayBuffer>((buf) => void drawFrame(buf));
    await invoke("preview_subscribe", { channel });
  } else {
    await invoke("preview_unsubscribe");
  }
}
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
  hasFrame.value = false;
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
  document.addEventListener("visibilitychange", syncSubscription);
  void syncSubscription();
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
onBeforeUnmount(() => {
  unlisten.forEach((u) => u());
  document.removeEventListener("visibilitychange", syncSubscription);
  if (subscribed) void invoke("preview_unsubscribe");
  subscribed = false;
});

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

/** Codec, encoder, tamanho e custo por quadro: para entender travadas. */
const details = computed(() => {
  const s = last.value;
  if (!s || !s.codec) return null;
  const size = s.width && s.height ? ` · ${s.width}×${s.height}` : "";
  return `${s.codec}${s.encoder ? ` (${s.encoder})` : ""}${size} · encode ${s.encodeMs.toFixed(1)} ms · captura ${s.captureMs.toFixed(1)} ms`;
});
const detailsTitle = "Encode e captura: tempo médio por quadro. Acima de ~30 ms o FPS cai.";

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
      <button
        v-if="state.streaming === 'live'"
        class="shrink-0 rounded-lg border border-line px-3 py-1.5 text-sm hover:bg-panel-2"
        :class="sourceTitle ? '' : 'ml-auto'"
        data-testid="change-source"
        @click="$emit('change')"
      >
        Trocar tela ou áudio
      </button>
    </div>

    <p v-if="state.idleWarning" class="shrink-0 text-sm text-accent-2">
      Ninguém está assistindo. A transmissão para em {{ state.idleWarning }} s se continuar assim.
    </p>

    <div class="grid min-h-0 flex-1 grid-cols-[minmax(0,1.5fr)_minmax(0,1fr)] gap-4">
      <figure class="flex min-h-0 flex-col gap-1">
        <div class="relative min-h-0 flex-1 overflow-hidden rounded-lg border border-line bg-black">
          <canvas ref="canvas" aria-label="Prévia da transmissão" class="h-full w-full object-contain" />
          <p v-if="!hasFrame" class="absolute inset-0 grid place-items-center text-sm text-muted">Aguardando a prévia…</p>
          <span
            v-if="state.lowLayer"
            class="absolute top-2 right-2 rounded-md bg-bg/80 px-2 py-0.5 text-xs text-accent-2"
            title="Alguém está assistindo em 360p"
          >
            360p ligado
          </span>
        </div>
        <figcaption class="shrink-0 text-xs text-muted">O que a sala está vendo</figcaption>
      </figure>

      <div class="flex min-h-0 flex-col gap-2 overflow-y-auto">
        <Sparkline title="Bitrate" unit="kbps" :series="bitrate" :capacity="WINDOW" :floor="200" />
        <Sparkline title="Frames perdidos" unit="por s" :series="drops" :capacity="WINDOW" :floor="5" />
        <p v-if="limitation || last" class="flex shrink-0 items-center gap-2 text-xs">
          <span v-if="limitation" class="rounded-md bg-accent-2/15 px-2 py-0.5 text-accent-2">{{ limitation }}</span>
          <span v-if="last" class="ml-auto text-muted tabular-nums">{{ Math.round(last.fps) }} fps</span>
        </p>
        <ModeToggle class="shrink-0" :mode="state.contentMode" :disabled="state.streaming !== 'live'" />
        <p v-if="details" class="shrink-0 text-xs text-muted tabular-nums" data-testid="stats-details" :title="detailsTitle">
          {{ details }}
        </p>
        <button class="mt-auto shrink-0 rounded-lg bg-danger px-4 py-2.5 font-semibold text-bg" @click="stop">
          Parar transmissão
        </button>
      </div>
    </div>
  </section>
</template>
