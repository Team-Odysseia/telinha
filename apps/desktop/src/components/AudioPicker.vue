<script setup lang="ts">
import { computed, ref, watch } from "vue";
import { invoke } from "@tauri-apps/api/core";
import type { AudioApp, AudioMode, Source } from "../types";

const props = defineProps<{ sourceKind: Source["kind"] }>();
const mode = defineModel<AudioMode>("mode", { required: true });
const chosenApps = defineModel<string[]>("apps", { required: true });

const audioApps = ref<AudioApp[]>([]);
const showExclude = ref(false);
const excludeText = ref("");

const options = computed<{ value: AudioMode; label: string }[]>(() => [
  {
    value: "auto",
    label:
      props.sourceKind === "window"
        ? "Automático: só o som do app da janela"
        : "Automático: o computador todo, sem os apps de voz",
  },
  { value: "system", label: "O computador todo, sem os apps de voz" },
  { value: "apps", label: "Escolher apps…" },
  { value: "none", label: "Sem áudio" },
]);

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

watch(
  mode,
  (m) => {
    if (m === "apps") loadAudioApps();
  },
  { immediate: true },
);
</script>

<template>
  <section class="flex min-h-0 flex-col rounded-xl border border-line bg-panel" data-testid="audio-picker">
    <div class="flex items-center px-4 pt-3 pb-1">
      <h2 class="font-semibold"><span class="text-muted">2 ·</span> Áudio</h2>
      <button
        v-if="!showExclude"
        class="-mx-2 -my-1 ml-auto rounded px-2 py-1 text-xs text-accent-2 hover:bg-panel-2"
        @click="openExclude"
      >
        Apps de voz que nunca entram…
      </button>
    </div>
    <div class="flex min-h-0 flex-1 flex-col overflow-y-auto px-2 pb-2 text-sm">
      <template v-for="o in options" :key="o.value">
        <label
          class="flex items-center gap-3 rounded-lg px-3 py-1.5 hover:bg-panel-2 has-[:focus-visible]:ring-2 has-[:focus-visible]:ring-accent/60"
          :class="mode === o.value ? 'text-text' : 'text-muted'"
        >
          <input v-model="mode" type="radio" name="audio" :value="o.value" class="sr-only" />
          <span
            class="h-4 w-4 shrink-0 rounded-full border-2"
            :class="mode === o.value ? 'border-accent bg-accent shadow-[inset_0_0_0_3px_var(--color-panel)]' : 'border-line'"
            aria-hidden="true"
          />
          <span class="min-w-0 truncate">{{ o.label }}</span>
        </label>
        <div v-if="o.value === 'apps' && mode === 'apps'" class="mx-3 mb-1 min-h-24 flex-1 overflow-y-auto rounded-lg bg-panel-2 p-1">
          <p v-if="!audioApps.length" class="px-2 py-1 text-xs text-muted">Nenhum app encontrado.</p>
          <div class="grid grid-cols-2 gap-x-1">
          <label
            v-for="a in audioApps"
            :key="a.id"
            class="flex min-w-0 items-center gap-2 rounded-md px-2 py-1.5 hover:bg-line/60"
          >
            <input v-model="chosenApps" type="checkbox" :value="a.id" class="accent-accent" />
            <span class="min-w-0 truncate">{{ a.name }}</span>
            <span v-if="a.playing" class="text-xs text-ok" title="Tocando som agora">🔊</span>
          </label>
          </div>
        </div>
      </template>

      <p v-if="mode !== 'none' && mode !== 'apps' && sourceKind === 'screen'" class="px-3 pt-1 text-xs text-muted">
        O som do navegador entra junto (inclusive transmissões que você esteja assistindo). Para evitar, use "Escolher apps".
      </p>

      <div v-if="showExclude" class="px-3 pt-2">
        <div class="flex flex-col gap-1.5">
          <p class="text-xs font-semibold">Apps de voz que nunca entram</p>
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
    </div>
  </section>
</template>
