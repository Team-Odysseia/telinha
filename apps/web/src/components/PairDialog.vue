<script setup lang="ts">
import { computed, watch } from "vue";
import { DialogClose, DialogContent, DialogDescription, DialogOverlay, DialogPortal, DialogRoot, DialogTitle } from "reka-ui";
import { useRoomStore } from "../stores/room";
import { useToast } from "../lib/toast";

const open = defineModel<boolean>("open", { required: true });
const store = useRoomStore();
const { show } = useToast();
const downloadUrl = (import.meta.env.VITE_APP_DOWNLOAD_URL as string | undefined) || "/baixar";

const code = computed(() => store.pairingCode?.code ?? null);
const deepLink = computed(() => (code.value ? `telinha://pair?code=${encodeURIComponent(code.value)}` : ""));

watch(
  open,
  (o) => {
    if (o) {
      store.pairingCode = null;
      store.send("create_pairing_code");
    }
  },
  { immediate: true },
);

watch(
  () => store.appOnline,
  (online) => {
    if (online && open.value) {
      open.value = false;
      show("App conectado! Clique em Transmitir para escolher o que mostrar.");
    }
  },
);
</script>

<template>
  <DialogRoot v-model:open="open">
    <DialogPortal>
      <DialogOverlay class="fixed inset-0 z-40 bg-black/60" />
      <DialogContent
        class="fixed top-1/2 left-1/2 z-50 w-[min(92vw,28rem)] -translate-x-1/2 -translate-y-1/2 rounded-2xl border border-line bg-panel p-6 shadow-2xl"
      >
        <DialogTitle class="text-lg font-semibold">Parear o app</DialogTitle>
        <DialogDescription class="mt-1 text-sm text-muted">
          Para transmitir, use o app do Telinha neste computador. Abra o app e digite o código, ou clique em "Abrir no app".
        </DialogDescription>
        <p class="mt-5 text-center font-mono text-4xl font-black tracking-widest" data-test="pair-code">
          {{ code ?? "…" }}
        </p>
        <p class="mt-1 text-center text-xs text-muted">Vale por 10 minutos, uma vez só.</p>
        <div class="mt-5 flex flex-col items-center gap-2">
          <a
            v-if="code"
            :href="deepLink"
            class="rounded-lg bg-accent px-4 py-2 text-sm font-semibold text-bg"
          >
            Abrir no app
          </a>
          <a v-if="downloadUrl" :href="downloadUrl" target="_blank" rel="noopener" class="-mx-2 -my-1 rounded px-2 py-1 text-sm text-accent-2 hover:underline">
            Ainda não tem o app? Baixar
          </a>
        </div>
        <div class="mt-6 flex justify-between gap-2">
          <button class="rounded-lg bg-panel-2 px-4 py-2 text-sm hover:bg-line" @click="store.send('create_pairing_code')">Gerar outro código</button>
          <DialogClose class="rounded-lg bg-panel-2 px-4 py-2 text-sm hover:bg-line">Fechar</DialogClose>
        </div>
      </DialogContent>
    </DialogPortal>
  </DialogRoot>
</template>
