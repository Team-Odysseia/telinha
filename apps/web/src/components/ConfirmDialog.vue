<script setup lang="ts">
import { DialogContent, DialogDescription, DialogOverlay, DialogPortal, DialogRoot, DialogTitle } from "reka-ui";

defineProps<{ title: string; description: string; confirmLabel: string }>();
const open = defineModel<boolean>("open", { required: true });
const emit = defineEmits<{ confirm: [] }>();
</script>

<template>
  <DialogRoot v-model:open="open">
    <DialogPortal>
      <DialogOverlay class="fixed inset-0 z-40 bg-black/60" />
      <DialogContent class="fixed top-1/2 left-1/2 z-50 w-[22rem] -translate-1/2 rounded-2xl bg-panel p-6 shadow-2xl">
        <DialogTitle class="text-lg font-semibold">{{ title }}</DialogTitle>
        <DialogDescription class="mt-2 text-sm text-muted">{{ description }}</DialogDescription>
        <div class="mt-6 flex justify-end gap-2">
          <button class="rounded-lg px-3 py-2 text-sm hover:bg-panel-2" @click="open = false">Cancelar</button>
          <button
            class="rounded-lg bg-danger px-3 py-2 text-sm font-semibold text-white"
            @click="
              emit('confirm');
              open = false;
            "
          >
            {{ confirmLabel }}
          </button>
        </div>
      </DialogContent>
    </DialogPortal>
  </DialogRoot>
</template>
