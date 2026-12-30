<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from "vue";
import { invoke } from "@tauri-apps/api/core";
import { listen, type UnlistenFn } from "@tauri-apps/api/event";
import PairView from "./components/PairView.vue";
import LobbyCard from "./components/LobbyCard.vue";
import SourcePicker from "./components/SourcePicker.vue";
import AudioPicker from "./components/AudioPicker.vue";
import ModeToggle from "./components/ModeToggle.vue";
import { cueFor, playCue } from "./lib/sounds";
import LiveCard from "./components/LiveCard.vue";
import AppFooter from "./components/AppFooter.vue";
import type { AudioMode, Source, UiState } from "./types";

const state = ref<UiState | null>(null);
const sources = ref<Source[]>([]);
const loadingSources = ref(false);
const selected = ref<string | null>(null);
const highlight = ref(false);
const pairConfirm = ref<string | null>(null);
const update = ref<string | null>(null);
const audioMode = ref<AudioMode>("auto");
const chosenApps = ref<string[]>([]);
// Trocando a tela/áudio no meio da transmissão.
const changing = ref(false);
const switching = ref(false);
const switchError = ref<string | null>(null);
const unlisten: UnlistenFn[] = [];

const canStart = computed(
  () =>
    !!state.value?.connected &&
    !!state.value.lobby?.canShare &&
    !state.value.lobby.busyBy &&
    state.value.streaming === "idle" &&
    !!selected.value,
);

async function loadSources() {
  loadingSources.value = true;
  try {
    sources.value = await invoke<Source[]>("list_sources");
    if (!sources.value.some((s) => s.id === selected.value))
      selected.value = sources.value.find((s) => s.kind === "screen")?.id ?? sources.value[0]?.id ?? null;
  } finally {
    loadingSources.value = false;
  }
}

const selectedSource = computed(() => sources.value.find((s) => s.id === selected.value) ?? null);
const selectedKind = computed(() => selectedSource.value?.kind ?? "screen");
const liveTitle = computed(() => sources.value.find((s) => s.id === state.value?.source)?.title ?? null);

const audioSummary = computed(() => {
  switch (audioMode.value) {
    case "auto":
      return selectedKind.value === "window" ? "som da janela" : "automático";
    case "system":
      return "computador todo";
    case "apps": {
      const n = chosenApps.value.length;
      return n === 0 ? "nenhum app" : n === 1 ? "1 app" : `${n} apps`;
    }
    case "none":
      return "sem áudio";
  }
  return "";
});

async function start() {
  if (!selected.value) return;
  highlight.value = false;
  try {
    await invoke("start_stream", { sourceId: selected.value, audio: audioArg() });
  } catch {
    /* o erro aparece no estado */
  }
}

const audioArg = () => (audioMode.value === "apps" ? { mode: "apps", apps: chosenApps.value } : { mode: audioMode.value });

function openChange() {
  switchError.value = null;
  if (state.value?.source) selected.value = state.value.source;
  changing.value = true;
  loadSources();
}

async function applyChange() {
  if (!selected.value) return;
  switching.value = true;
  switchError.value = null;
  try {
    await invoke("switch_source", { sourceId: selected.value, audio: audioArg() });
    changing.value = false;
  } catch (e) {
    switchError.value = String(e);
  } finally {
    switching.value = false;
  }
}

// Fim da transmissão fecha a troca; começo e fim tocam um aviso.
watch(
  () => state.value?.streaming,
  (s, prev) => {
    if (s !== "live") changing.value = false;
    const cue = cueFor(prev, s);
    if (cue) playCue(cue);
  },
);

// O window.confirm não é confiável no WKWebView: confirmações ficam na própria tela.
async function answerPair(accept: boolean) {
  pairConfirm.value = null;
  await invoke("confirm_pair", { accept });
}

// Logo depois do primeiro pareamento (ou de reconectar) a lista de fontes pode ter saído vazia.
watch(
  () => !!state.value?.paired && !!state.value?.connected,
  (ready) => {
    if (ready) loadSources();
  },
);

onMounted(async () => {
  state.value = await invoke<UiState>("get_state");
  unlisten.push(await listen<UiState>("state", (e) => (state.value = e.payload)));
  unlisten.push(
    await listen("stream-request", () => {
      highlight.value = true;
      loadSources();
    }),
  );
  unlisten.push(await listen<string>("pair-confirm", (e) => (pairConfirm.value = e.payload)));
  pairConfirm.value = (await invoke<string | null>("pending_pair")) ?? pairConfirm.value;
  unlisten.push(await listen<string>("update-ready", (e) => (update.value = e.payload)));
  update.value = (await invoke<string | null>("pending_update")) ?? update.value;
  if (state.value.paired) loadSources();
});
onBeforeUnmount(() => unlisten.forEach((u) => u()));
</script>

<template>
  <main v-if="state" class="flex h-full flex-col gap-3 p-4">
    <header class="flex shrink-0 items-center gap-4">
      <span class="cursor-default text-2xl font-black select-none"><span class="text-accent">tel</span>inha</span>
      <LobbyCard v-if="state.paired" :lobby="state.lobby" :connected="state.connected" />
      <span
        v-if="state.paired"
        class="ml-auto flex shrink-0 items-center gap-1.5 text-xs"
        :class="state.connected ? 'text-ok' : 'text-muted'"
      >
        <span class="h-2 w-2 rounded-full" :class="state.connected ? 'bg-ok' : 'bg-muted'" />
        {{ state.connected ? "Conectado" : "Conectando…" }}
      </span>
    </header>

    <div
      v-if="state.protocolMismatch"
      class="shrink-0 rounded-xl border border-danger bg-danger/15 px-4 py-2.5 text-sm font-semibold text-danger"
      role="alert"
      data-testid="protocol-mismatch"
    >
      Este app é incompatível com o servidor. Clique em Verificar atualizações.
    </div>

    <!-- Link de pareamento vindo de um site: só troca se a pessoa confirmar -->
    <section v-if="pairConfirm" class="flex shrink-0 flex-col gap-3 rounded-xl border border-accent bg-panel p-4" data-testid="pair-confirm">
      <p class="font-semibold">Trocar o pareamento para outro navegador?</p>
      <p class="text-sm text-muted">
        Um link pediu para parear este app com o código <span class="font-mono text-text">{{ pairConfirm }}</span>.
        Só aceite se foi você que clicou em "Abrir no app".
      </p>
      <div class="flex gap-2">
        <button class="flex-1 rounded-lg bg-accent px-4 py-2 font-semibold text-bg" @click="answerPair(true)">Trocar</button>
        <button class="flex-1 rounded-lg border border-line px-4 py-2" @click="answerPair(false)">Manter</button>
      </div>
    </section>

    <PairView v-if="!state.paired" :error="state.error" />

    <template v-else>
      <LiveCard
        v-if="state.streaming !== 'idle'"
        v-show="!changing"
        :state="state"
        :source-title="liveTitle"
        @change="openChange"
      />

      <template v-if="state.streaming === 'idle' || changing">
        <div class="grid min-h-0 flex-1 grid-cols-2 gap-3">
          <SourcePicker v-model="selected" :sources="sources" :loading="loadingSources" :highlight="highlight" @refresh="loadSources" />
          <AudioPicker v-model:mode="audioMode" v-model:apps="chosenApps" :source-kind="selectedKind" />
        </div>

        <!-- Barra de ação -->
        <section class="flex shrink-0 items-center gap-3 rounded-xl border border-line bg-panel py-3 pr-3 pl-4" data-testid="action-bar">
          <div class="min-w-0 flex-1 text-sm">
            <p class="truncate" :title="selectedSource?.title">
              <span v-if="changing" class="mr-1 rounded bg-danger/20 px-1.5 py-0.5 text-xs text-danger">🔴 Ao vivo</span>
              <span class="text-muted">{{ changing ? "Trocar para" : "Tela" }}</span> {{ selectedSource?.title ?? "—" }}
            </p>
            <p class="truncate">
              <span class="text-muted">Áudio</span> {{ audioSummary }}
              <span class="text-xs text-muted">· Vídeo em até 720p30</span>
            </p>
            <ModeToggle v-if="!changing" class="mt-1" :mode="state.contentMode" />
          </div>
          <template v-if="changing">
            <p v-if="switchError" class="max-w-64 shrink text-xs text-danger" :title="switchError">{{ switchError }}</p>
            <button class="shrink-0 rounded-lg border border-line px-5 py-3 hover:bg-panel-2" :disabled="switching" @click="changing = false">
              Cancelar
            </button>
            <button
              class="shrink-0 rounded-lg bg-accent px-8 py-3 text-lg font-semibold text-bg disabled:opacity-50"
              :disabled="!selected || switching"
              data-testid="apply-change"
              @click="applyChange"
            >
              {{ switching ? "Trocando…" : "Aplicar" }}
            </button>
          </template>
          <button
            v-else
            class="shrink-0 rounded-lg bg-accent px-8 py-3 text-lg font-semibold text-bg disabled:opacity-50"
            :disabled="!canStart"
            @click="start"
          >
            Transmitir
          </button>
        </section>
      </template>

      <p v-if="state.error" class="shrink-0 text-sm text-danger">{{ state.error }}</p>
      <p v-if="state.warning" class="shrink-0 text-sm text-accent-2">{{ state.warning }}</p>
    </template>

    <AppFooter :state="state" :update="update" />
  </main>
</template>
