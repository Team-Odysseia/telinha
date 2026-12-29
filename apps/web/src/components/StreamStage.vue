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
</script>

<template>
  <div class="flex h-full min-h-0 flex-col gap-3">
    <StreamTile v-if="watching" :key="watching" class="flex-1" :stream-id="watching" />

    <div
      v-else
      class="flex flex-1 flex-col items-center justify-center gap-3 rounded-2xl border border-dashed border-line text-center text-muted"
    >
      <span class="text-5xl">📺</span>
      <template v-if="current && mine">
        <p class="text-lg">Você está transmitindo</p>
        <p class="text-sm">👁 {{ current.viewers }} assistindo</p>
      </template>
      <template v-else-if="current">
        <p class="text-lg"><span class="text-text">{{ name }}</span> está transmitindo</p>
        <button
          data-stream-button
          class="rounded-xl bg-accent px-4 py-2 font-semibold text-bg"
          @click="media.watch(current.id)"
        >
          Assistir <span class="font-normal">· 👁 {{ current.viewers }}</span>
        </button>
      </template>
      <template v-else>
        <p class="text-lg">Ninguém transmitindo ainda</p>
        <p class="max-w-sm text-sm">
          Uma pessoa transmite por vez. Quando alguém começar a compartilhar a tela pelo app do Telinha, a transmissão aparece aqui.
        </p>
      </template>
    </div>
  </div>
</template>
