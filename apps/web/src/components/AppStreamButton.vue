<script setup lang="ts">
import { computed, ref } from "vue";
import { useRoomStore } from "../stores/room";
import { useMediaStore } from "../stores/media";
import { useToast } from "../lib/toast";
import PairDialog from "./PairDialog.vue";

const store = useRoomStore();
const media = useMediaStore();
const { show } = useToast();
const pairOpen = ref(false);

// Transmitindo por qualquer caminho (o app publica em nome deste navegador).
const myStream = computed(() => (store.you ? media.streamOf(store.you) : null));
// Por que não dá para transmitir agora (null: dá).
const blocked = computed(() => {
  if (!store.me?.canShare) return "Sem permissão para transmitir";
  const other = Object.values(media.streams).find((s) => s.memberId !== store.you);
  if (other) return `${store.members.find((m) => m.id === other.memberId)?.nickname ?? "Alguém"} está transmitindo`;
  return null;
});

function transmit() {
  if (!store.appOnline) {
    pairOpen.value = true;
    return;
  }
  store.send("stream_request");
  show("Abrindo o app… escolha a tela ou a janela lá.");
}

function unpair() {
  if (confirm("Desparear o app deste navegador? Para transmitir de novo, será preciso parear outra vez.")) {
    store.send("unpair_app");
  }
}
</script>

<template>
  <div class="flex items-center gap-2">
    <button
      v-if="myStream && media.publishing === 'idle'"
      class="rounded-lg bg-danger px-3 py-1.5 text-sm font-semibold text-bg"
      @click="store.send('stream_stop')"
    >
      Parar transmissão
    </button>
    <span v-else-if="!myStream && blocked" data-test="share-blocked" class="text-sm text-muted">{{ blocked }}</span>
    <button v-else-if="!myStream" class="rounded-lg bg-accent px-3 py-1.5 text-sm font-semibold text-bg" @click="transmit">
      Transmitir
    </button>
    <span v-if="store.appOnline" class="flex items-center gap-1 text-xs text-ok" title="App do Telinha conectado">
      🖥 App conectado
      <button data-test="unpair" class="-mx-2 -my-1 rounded px-2 py-1 text-muted hover:text-danger hover:underline" @click="unpair">
        (desparear)
      </button>
    </span>
    <PairDialog v-if="pairOpen" v-model:open="pairOpen" />
  </div>
</template>
