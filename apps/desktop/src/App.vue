<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from "vue";
import { invoke } from "@tauri-apps/api/core";
import { listen, type UnlistenFn } from "@tauri-apps/api/event";

interface AppLobby {
  code: string;
  name: string;
  nickname: string;
  canShare: boolean;
  streaming: boolean;
  busyBy?: string;
}
interface UiState {
  paired: boolean;
  connected: boolean;
  lobby: AppLobby | null;
  streaming: "idle" | "starting" | "live";
  source: string | null;
  viewers: number;
  idleWarning: number | null;
  error: string | null;
  warning: string | null;
  apiUrl: string;
}
interface AudioApp {
  id: string;
  name: string;
  playing: boolean;
}
type AudioMode = "auto" | "none" | "system" | "apps";
interface Source {
  id: string;
  kind: "screen" | "window";
  title: string;
}

const state = ref<UiState | null>(null);
const code = ref("");
const pairing = ref(false);
const pairError = ref<string | null>(null);
const sources = ref<Source[]>([]);
const loadingSources = ref(false);
const selected = ref<string | null>(null);
const highlight = ref(false);
const pairConfirm = ref<string | null>(null);
const confirmUnpair = ref(false);
const update = ref<string | null>(null);
const audioMode = ref<AudioMode>("auto");
const audioApps = ref<AudioApp[]>([]);
const chosenApps = ref<string[]>([]);
const showExclude = ref(false);
const excludeText = ref("");
const unlisten: UnlistenFn[] = [];

const screens = computed(() => sources.value.filter((s) => s.kind === "screen"));
const windows = computed(() => sources.value.filter((s) => s.kind === "window"));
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
    if (!sources.value.some((s) => s.id === selected.value)) selected.value = screens.value[0]?.id ?? sources.value[0]?.id ?? null;
  } finally {
    loadingSources.value = false;
  }
}

const selectedKind = computed(() => sources.value.find((s) => s.id === selected.value)?.kind ?? "screen");
const autoLabel = computed(() =>
  selectedKind.value === "window" ? "Automático: só o som do app da janela" : "Automático: o computador todo, sem os apps de voz",
);

async function loadAudioApps() {
  try {
    audioApps.value = await invoke<AudioApp[]>("list_audio_apps");
  } catch {
    audioApps.value = [];
  }
}

async function openExclude() {
  excludeText.value = (await invoke<string[]>("get_audio_exclude")).join("\n");
  showExclude.value = true;
}

async function saveExclude() {
  await invoke("set_audio_exclude", { list: excludeText.value.split("\n") });
  showExclude.value = false;
}

watch(audioMode, (m) => {
  if (m === "apps") loadAudioApps();
});

async function pair() {
  pairing.value = true;
  pairError.value = null;
  try {
    await invoke("pair", { code: code.value });
    code.value = "";
  } catch (e) {
    pairError.value = String(e);
  } finally {
    pairing.value = false;
  }
}

async function start() {
  if (!selected.value) return;
  highlight.value = false;
  try {
    const audio = audioMode.value === "apps" ? { mode: "apps", apps: chosenApps.value } : { mode: audioMode.value };
    await invoke("start_stream", { sourceId: selected.value, audio });
  } catch {
    /* o erro aparece no estado */
  }
}

const stop = () => invoke("stop_stream");

// O window.confirm não é confiável no WKWebView: confirmações ficam na própria tela.
async function unpair() {
  confirmUnpair.value = false;
  await invoke("unpair");
}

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
  <main v-if="state" class="flex h-full flex-col gap-4 p-5">
    <header class="flex items-center gap-2">
      <span class="text-2xl font-black"><span class="text-accent">tel</span>inha</span>
      <span
        v-if="state.paired"
        class="ml-auto flex items-center gap-1.5 text-xs"
        :class="state.connected ? 'text-ok' : 'text-muted'"
      >
        <span class="h-2 w-2 rounded-full" :class="state.connected ? 'bg-ok' : 'bg-muted'" />
        {{ state.connected ? "Conectado" : "Conectando…" }}
      </span>
    </header>

    <!-- Link de pareamento vindo de um site: só troca se a pessoa confirmar -->
    <section v-if="pairConfirm" class="flex flex-col gap-3 rounded-xl border border-accent bg-panel p-4" data-testid="pair-confirm">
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

    <!-- Pareamento -->
    <section v-if="!state.paired" class="flex flex-1 flex-col justify-center gap-4">
      <div>
        <h1 class="text-lg font-semibold">Parear com o navegador</h1>
        <p class="mt-1 text-sm text-muted">
          No site, entre na sala e clique em <strong class="text-text">Transmitir</strong>. Digite aqui o código que aparecer,
          ou clique em "Abrir no app".
        </p>
      </div>
      <form class="flex flex-col gap-3" @submit.prevent="pair">
        <input
          v-model="code"
          name="code"
          autofocus
          autocomplete="off"
          spellcheck="false"
          placeholder="K7QM-4TX2"
          maxlength="12"
          class="rounded-lg border border-line bg-panel-2 px-3 py-3 text-center font-mono text-2xl tracking-widest uppercase"
        />
        <button
          class="rounded-lg bg-accent px-4 py-2.5 font-semibold text-bg disabled:opacity-50"
          :disabled="pairing || code.trim().length < 8"
        >
          {{ pairing ? "Pareando…" : "Parear" }}
        </button>
        <p v-if="pairError || state.error" class="text-sm text-danger">{{ pairError || state.error }}</p>
      </form>
    </section>

    <template v-else>
      <!-- Sala -->
      <section class="rounded-xl border border-line bg-panel p-4">
        <template v-if="state.lobby">
          <p class="text-xs text-muted">Sala</p>
          <p class="truncate text-lg font-semibold">{{ state.lobby.name }}</p>
          <p class="text-sm text-muted">como {{ state.lobby.nickname }}</p>
          <p v-if="!state.lobby.canShare" class="mt-2 text-sm text-danger">
            Você não tem permissão para transmitir nesta sala. Peça ao dono.
          </p>
          <p v-else-if="state.lobby.busyBy" class="mt-2 text-sm text-accent-2">
            {{ state.lobby.busyBy }} está transmitindo. Só uma pessoa transmite por vez.
          </p>
        </template>
        <p v-else class="text-sm text-muted">
          {{ state.connected ? "Entre numa sala pelo navegador." : "Conectando ao servidor…" }}
        </p>
      </section>

      <!-- Ao vivo -->
      <section v-if="state.streaming !== 'idle'" class="flex flex-col gap-3 rounded-xl border border-danger/50 bg-danger/10 p-4">
        <p class="font-semibold">
          <template v-if="state.streaming === 'starting'">Conectando…</template>
          <template v-else>🔴 Ao vivo · 👁 {{ state.viewers }} assistindo</template>
        </p>
        <p v-if="state.idleWarning" class="text-sm text-accent-2">
          Ninguém está assistindo. A transmissão para em {{ state.idleWarning }} s se continuar assim.
        </p>
        <button class="rounded-lg bg-danger px-4 py-2 font-semibold text-bg" @click="stop">Parar transmissão</button>
      </section>

      <!-- Fontes -->
      <section
        v-else
        class="flex min-h-0 flex-1 flex-col gap-2 rounded-xl border bg-panel p-4"
        :class="highlight ? 'border-accent' : 'border-line'"
      >
        <div class="flex items-center">
          <h2 class="font-semibold">O que transmitir</h2>
          <button class="ml-auto text-sm text-accent-2 hover:underline" :disabled="loadingSources" @click="loadSources">
            {{ loadingSources ? "Procurando…" : "Atualizar" }}
          </button>
        </div>
        <div class="min-h-0 flex-1 overflow-y-auto pr-1 text-sm">
          <p v-if="!sources.length && !loadingSources" class="text-muted">
            Nada encontrado. No macOS, libere o Telinha em Ajustes do Sistema → Privacidade e Segurança → Gravação de Tela, e
            abra o app de novo. No Windows, clique em Atualizar.
          </p>
          <p v-if="screens.length" class="mt-1 mb-1 text-xs text-muted uppercase">Telas</p>
          <label v-for="s in screens" :key="s.id" class="flex cursor-pointer items-center gap-2 rounded-lg px-2 py-1.5 hover:bg-panel-2">
            <input v-model="selected" type="radio" name="source" :value="s.id" />
            🖥 {{ s.title }}
          </label>
          <p v-if="windows.length" class="mt-3 mb-1 text-xs text-muted uppercase">Janelas</p>
          <label v-for="s in windows" :key="s.id" class="flex cursor-pointer items-center gap-2 rounded-lg px-2 py-1.5 hover:bg-panel-2">
            <input v-model="selected" type="radio" name="source" :value="s.id" />
            <span class="truncate">🪟 {{ s.title }}</span>
          </label>
        </div>
        <div class="flex flex-col gap-1.5 border-t border-line pt-2 text-sm">
          <div class="flex items-center gap-2">
            <label for="audio" class="font-semibold">Áudio</label>
            <select id="audio" v-model="audioMode" name="audio" class="min-w-0 flex-1 rounded-lg border border-line bg-panel-2 px-2 py-1">
              <option value="auto">{{ autoLabel }}</option>
              <option value="system">O computador todo, sem os apps de voz</option>
              <option value="apps">Escolher apps…</option>
              <option value="none">Sem áudio</option>
            </select>
          </div>
          <div v-if="audioMode === 'apps'" class="max-h-32 overflow-y-auto rounded-lg bg-panel-2 p-2">
            <p v-if="!audioApps.length" class="text-xs text-muted">Nenhum app encontrado.</p>
            <label v-for="a in audioApps" :key="a.id" class="flex items-center gap-2 py-0.5">
              <input v-model="chosenApps" type="checkbox" :value="a.id" />
              <span class="truncate">{{ a.name }}</span>
              <span v-if="a.playing" class="text-xs text-ok" title="Tocando som agora">🔊</span>
            </label>
          </div>
          <p v-if="audioMode !== 'none' && audioMode !== 'apps' && selectedKind === 'screen'" class="text-xs text-muted">
            O som do navegador entra junto (inclusive transmissões que você esteja assistindo). Para evitar, use "Escolher apps".
          </p>
          <button class="self-start text-xs text-accent-2 hover:underline" @click="openExclude">Apps de voz que nunca entram…</button>
          <div v-if="showExclude" class="flex flex-col gap-1.5">
            <textarea
              v-model="excludeText"
              name="exclude"
              rows="4"
              class="rounded-lg border border-line bg-panel-2 px-2 py-1 font-mono text-xs"
            />
            <p class="text-xs text-muted">Um por linha; vale parte do nome do app (ex.: discord).</p>
            <div class="flex gap-2">
              <button class="rounded-lg bg-accent px-3 py-1 text-xs font-semibold text-bg" @click="saveExclude">Salvar</button>
              <button class="rounded-lg border border-line px-3 py-1 text-xs" @click="showExclude = false">Cancelar</button>
            </div>
          </div>
        </div>
        <p class="text-xs text-muted">Vídeo em até 720p30.</p>
        <button class="rounded-lg bg-accent px-4 py-2.5 font-semibold text-bg disabled:opacity-50" :disabled="!canStart" @click="start">
          Transmitir
        </button>
      </section>

      <p v-if="state.error" class="text-sm text-danger">{{ state.error }}</p>
      <p v-if="state.warning" class="text-sm text-accent-2">{{ state.warning }}</p>

      <section v-if="update && state.streaming === 'idle'" class="flex items-center gap-2 rounded-xl border border-ok/50 bg-ok/10 p-3 text-sm">
        <span>Versão {{ update }} pronta.</span>
        <button class="ml-auto rounded-lg bg-ok px-3 py-1 font-semibold text-bg" @click="invoke('install_update')">Atualizar agora</button>
      </section>

      <footer class="flex items-center text-xs text-muted">
        <span class="truncate">{{ state.apiUrl }}</span>
        <template v-if="confirmUnpair">
          <span class="ml-auto mr-2 text-text">Desparear este app?</span>
          <button class="mr-2 text-danger hover:underline" @click="unpair">Sim</button>
          <button class="hover:underline" @click="confirmUnpair = false">Não</button>
        </template>
        <button v-else class="ml-auto hover:text-danger hover:underline" @click="confirmUnpair = true">Desparear</button>
      </footer>
    </template>
  </main>
</template>
