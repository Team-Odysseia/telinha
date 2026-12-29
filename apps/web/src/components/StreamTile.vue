<script setup lang="ts">
import { computed, ref, watchEffect } from "vue";
import { useRoomStore } from "../stores/room";
import { useMediaStore } from "../stores/media";

const props = defineProps<{ streamId: string }>();
const room = useRoomStore();
const media = useMediaStore();

const video = ref<HTMLVideoElement | null>(null);
const box = ref<HTMLElement | null>(null);
const volume = ref(100);
const muted = ref(false);

const info = computed(() => media.streams[props.streamId]);
const state = computed(() => media.watching[props.streamId]);
const name = computed(() => room.members.find((m) => m.id === info.value?.memberId)?.nickname ?? "…");

watchEffect(() => {
  const el = video.value;
  if (!el) return;
  const s = state.value?.stream ?? null;
  if (el.srcObject !== s) el.srcObject = s;
  el.volume = volume.value / 100;
  el.muted = muted.value;
});

function onForceLow(ev: Event) {
  media.setForcedLow(props.streamId, (ev.target as HTMLInputElement).checked);
}

function fullscreen() {
  if (document.fullscreenElement) void document.exitFullscreen();
  else void box.value?.requestFullscreen?.();
}
</script>

<template>
  <div ref="box" class="group relative flex min-h-0 overflow-hidden rounded-2xl bg-black">
    <video ref="video" autoplay playsinline class="h-full w-full object-contain" @dblclick="fullscreen" />

    <div v-if="state?.phase !== 'live'" class="absolute inset-0 flex items-center justify-center text-muted">Conectando…</div>

    <div
      class="absolute inset-x-0 top-0 flex items-center gap-2 bg-gradient-to-b from-black/70 to-transparent px-3 py-2 text-sm"
    >
      <span class="font-semibold">🔴 {{ name }}</span>
      <span v-if="state" data-layer class="rounded bg-white/15 px-1.5 text-xs">{{ state.layer === "high" ? "720p" : "360p" }}</span>
      <button
        class="-my-1 ml-auto rounded px-2 py-1 hover:bg-white/15"
        aria-label="Fechar"
        title="Parar de assistir"
        @click="media.unwatch(streamId)"
      >
        ×
      </button>
    </div>

    <div
      class="absolute inset-x-0 bottom-0 flex items-center gap-3 bg-gradient-to-t from-black/70 to-transparent px-3 py-2 text-sm opacity-100 transition group-hover:opacity-100 sm:opacity-0"
    >
      <button :aria-label="muted ? 'Ativar som' : 'Silenciar'" class="-mx-1 -my-1 rounded px-2 py-1 hover:bg-white/15" @click="muted = !muted">
        {{ muted || volume === 0 ? "🔇" : "🔊" }}
      </button>
      <input v-model.number="volume" name="volume" type="range" min="0" max="100" class="w-28 accent-accent" aria-label="Volume" />
      <label class="-mx-2 -my-1 flex items-center gap-1.5 rounded-lg px-2 py-1 hover:bg-white/15">
        <input name="forceLow" type="checkbox" :checked="state?.forcedLow" @change="onForceLow" />
        Forçar 360p
      </label>
      <button class="-my-1 ml-auto rounded px-2 py-1 hover:bg-white/15" aria-label="Tela cheia" @click="fullscreen">⛶</button>
    </div>
  </div>
</template>
