<script setup lang="ts">
// Modo de conteúdo: "Movimento" segura os 30 fps (filme, jogo); "Texto" segura a
// nitidez (código, slides). Transmitindo, a troca vale na hora.
import { ref } from "vue";
import { invoke } from "@tauri-apps/api/core";
import type { ContentMode } from "../types";

defineProps<{ mode: ContentMode; disabled?: boolean }>();
const error = ref<string | null>(null);
const busy = ref(false);

const options: { value: ContentMode; label: string; hint: string }[] = [
  { value: "motion", label: "Movimento", hint: "Filme, anime, jogo: segura os 30 fps e reduz a resolução se precisar" },
  { value: "text", label: "Texto", hint: "Código, slides, planilha: segura a nitidez e deixa o FPS cair se precisar" },
];

async function choose(mode: ContentMode) {
  busy.value = true;
  error.value = null;
  try {
    await invoke("set_content_mode", { mode });
  } catch (e) {
    error.value = String(e);
  } finally {
    busy.value = false;
  }
}
</script>

<template>
  <div class="flex items-center gap-2 text-xs" data-testid="content-mode">
    <span class="text-muted">Conteúdo</span>
    <div class="flex rounded-lg border border-line p-0.5" role="radiogroup" aria-label="Tipo de conteúdo">
      <button
        v-for="o in options"
        :key="o.value"
        role="radio"
        :aria-checked="mode === o.value"
        :title="o.hint"
        :disabled="busy || disabled"
        class="rounded-md px-2 py-0.5"
        :class="mode === o.value ? 'bg-accent font-semibold text-bg' : 'text-muted hover:bg-panel-2'"
        @click="mode !== o.value && choose(o.value)"
      >
        {{ o.label }}
      </button>
    </div>
    <span v-if="error" class="truncate text-danger" :title="error">{{ error }}</span>
  </div>
</template>
