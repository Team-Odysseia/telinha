<script setup lang="ts">
import { computed } from "vue";
import { useRoomStore } from "../stores/room";
import { useMediaStore } from "../stores/media";
import StreamTile from "./StreamTile.vue";

// Só cabe uma transmissão por sala: a área mostra ela (assistindo ou não) ou o vazio.
const room = useRoomStore();
const media = useMediaStore();

const current = computed(() => Object.values(media.streams)[0] ?? null);
const mine = computed(() => !!current.value && current.value.memberId === room.you);
const watching = computed(() => (current.value && media.watching[current.value.id] ? current.value.id : null));
const name = computed(() => room.members.find((m) => m.id === current.value?.memberId)?.nickname ?? "…");
const preview = computed(() => (current.value ? (media.previews[current.value.id] ?? null) : null));
</script>

<template>
  <div class="flex h-full min-h-0 flex-col gap-3">
    <StreamTile v-if="watching" :key="watching" class="flex-1" :stream-id="watching" />

    <div v-else-if="current" class="flex min-h-0 flex-1 flex-col items-center justify-center gap-3">
      <!-- Dono: o que a sala está vendo, nítido e sem clique (não dá para assistir a si mesmo). -->
      <div v-if="mine" data-own-preview class="flex w-full max-w-3xl flex-col gap-2">
        <p class="flex items-center gap-2 text-lg">
          <span class="text-danger">●</span> Você está transmitindo
          <span class="ml-auto text-sm text-muted">👁 {{ current.viewers }} assistindo</span>
        </p>
        <div class="relative aspect-video max-h-full w-full overflow-hidden rounded-2xl border border-line bg-panel-2">
          <img v-if="preview" :src="preview" alt="Prévia da sua transmissão" class="h-full w-full object-contain" />
          <div v-else class="flex h-full items-center justify-center text-sm text-muted">A prévia aparece em alguns segundos…</div>
        </div>
        <p class="text-xs text-muted">É isso que a sala vê no convite para assistir (atualiza a cada minuto).</p>
      </div>

      <!-- Quem assiste: foto borrada da transmissão; clicar assiste. -->
      <button
        v-else
        data-stream-button
        class="group relative aspect-video max-h-full w-full max-w-3xl overflow-hidden rounded-2xl border border-line bg-panel-2 text-left"
        @click="media.watch(current.id)"
      >
        <img v-if="preview" :src="preview" alt="" class="absolute inset-0 h-full w-full scale-110 object-cover blur-md" />
        <span class="absolute inset-0 bg-black/50 transition group-hover:bg-black/35" />
        <span class="relative flex h-full flex-col items-center justify-center gap-3 text-center">
          <span class="rounded-full bg-accent px-6 py-2.5 text-lg font-semibold text-bg shadow-lg transition group-hover:bg-accent-2">
            ▶ Assistir
          </span>
          <span class="text-lg"><span class="font-semibold">{{ name }}</span> está transmitindo</span>
          <span class="text-sm text-text/80">👁 {{ current.viewers }}</span>
        </span>
      </button>
    </div>

    <div
      v-else
      class="flex flex-1 flex-col items-center justify-center gap-3 rounded-2xl border border-dashed border-line text-center text-muted"
    >
      <span class="text-5xl">📺</span>
      <p class="text-lg">Ninguém transmitindo ainda</p>
      <p class="max-w-sm text-sm">
        Uma pessoa transmite por vez. Quando alguém começar a compartilhar a tela pelo app do Telinha, a transmissão aparece aqui.
      </p>
    </div>
  </div>
</template>
