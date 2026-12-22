<script setup lang="ts">
import { computed } from "vue";
import { useRoomStore } from "../stores/room";
import { useMediaStore } from "../stores/media";
import StreamTile from "./StreamTile.vue";

const room = useRoomStore();
const media = useMediaStore();

const watched = computed(() => Object.keys(media.watching));
const others = computed(() =>
  Object.values(media.streams).filter((s) => !media.watching[s.id] && s.memberId !== room.you),
);
const nameOf = (memberId: string) => room.members.find((m) => m.id === memberId)?.nickname ?? "…";
const cols = computed(() => (watched.value.length <= 1 ? "grid-cols-1" : watched.value.length <= 4 ? "grid-cols-2" : "grid-cols-3"));
</script>

<template>
  <div class="flex h-full min-h-0 flex-col gap-3">
    <div v-if="watched.length" class="grid min-h-0 flex-1 gap-3" :class="cols">
      <StreamTile v-for="id in watched" :key="id" :stream-id="id" />
    </div>

    <div
      v-else
      class="flex flex-1 flex-col items-center justify-center gap-3 rounded-2xl border border-dashed border-line text-center text-muted"
    >
      <span class="text-5xl">📺</span>
      <template v-if="others.length">
        <p class="text-lg">Clique numa transmissão para assistir</p>
      </template>
      <template v-else>
        <p class="text-lg">Ninguém transmitindo ainda</p>
        <p class="max-w-sm text-sm">Quando alguém começar a compartilhar a tela pelo app do Telinha, a transmissão aparece aqui.</p>
      </template>
    </div>

    <div v-if="others.length" class="flex flex-wrap gap-2">
      <button
        v-for="s in others"
        :key="s.id"
        data-stream-button
        class="flex items-center gap-2 rounded-xl border border-line bg-panel px-3 py-2 text-sm hover:bg-panel-2"
        @click="media.watch(s.id)"
      >
        <span>🔴 {{ nameOf(s.memberId) }}</span>
        <span class="text-muted">👁 {{ s.viewers }}</span>
        <span class="text-accent-2">Assistir</span>
      </button>
    </div>
  </div>
</template>
