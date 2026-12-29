<script setup lang="ts">
import { ref } from "vue";
import { DialogClose, DialogContent, DialogDescription, DialogOverlay, DialogPortal, DialogRoot, DialogTitle } from "reka-ui";
import { useMediaStore } from "../stores/media";
import { useToast } from "../lib/toast";
import { createTestPattern } from "../lib/testPattern";

const open = defineModel<boolean>("open", { required: true });
const media = useMediaStore();
const { show } = useToast();
const source = ref<"screen" | "pattern">("screen");
const busy = ref(false);

async function start() {
  busy.value = true;
  try {
    const stream =
      source.value === "pattern"
        ? createTestPattern()
        : await navigator.mediaDevices.getDisplayMedia({ video: { frameRate: 30, height: 720 }, audio: true });
    open.value = false;
    await media.startPublishing(stream);
  } catch {
    show("Não foi possível capturar a tela.", "error");
  } finally {
    busy.value = false;
  }
}
</script>

<template>
  <DialogRoot v-model:open="open">
    <DialogPortal>
      <DialogOverlay class="fixed inset-0 z-40 bg-black/60" />
      <DialogContent
        class="fixed top-1/2 left-1/2 z-50 w-[min(92vw,28rem)] -translate-x-1/2 -translate-y-1/2 rounded-2xl border border-line bg-panel p-6 shadow-2xl"
      >
        <DialogTitle class="text-lg font-semibold">Transmitir (teste)</DialogTitle>
        <DialogDescription class="mt-1 text-sm text-muted">
          Publicador de desenvolvimento pelo navegador. Transmitir de verdade será pelo app do Telinha.
        </DialogDescription>
        <fieldset class="mt-4 flex flex-col gap-0.5 text-sm">
          <label class="-mx-3 flex items-center gap-2 rounded-lg px-3 py-2 hover:bg-panel-2">
            <input v-model="source" type="radio" name="source" value="screen" />
            Tela (getDisplayMedia)
          </label>
          <label class="-mx-3 flex items-center gap-2 rounded-lg px-3 py-2 hover:bg-panel-2">
            <input v-model="source" type="radio" name="source" value="pattern" />
            Padrão de teste
          </label>
        </fieldset>
        <div class="mt-6 flex justify-end gap-2">
          <DialogClose class="rounded-lg bg-panel-2 px-4 py-2 text-sm hover:bg-line">Cancelar</DialogClose>
          <button class="rounded-lg bg-accent px-4 py-2 text-sm font-semibold text-bg disabled:opacity-50" :disabled="busy" @click="start">
            Iniciar
          </button>
        </div>
      </DialogContent>
    </DialogPortal>
  </DialogRoot>
</template>
