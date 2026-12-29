<script setup lang="ts">
import { computed } from "vue";
import type { Source } from "../types";

const props = defineProps<{ sources: Source[]; loading: boolean; highlight: boolean }>();
const selected = defineModel<string | null>({ required: true });
defineEmits<{ refresh: [] }>();

const screens = computed(() => props.sources.filter((s) => s.kind === "screen"));
const windows = computed(() => props.sources.filter((s) => s.kind === "window"));
const groups = computed(() =>
  [
    { label: "Telas", icon: "🖥", items: screens.value },
    { label: "Janelas", icon: "🪟", items: windows.value },
  ].filter((g) => g.items.length),
);
</script>

<template>
  <section
    class="flex min-h-36 flex-1 basis-0 flex-col rounded-xl border bg-panel transition-colors"
    :class="highlight ? 'border-accent' : 'border-line'"
    data-testid="source-picker"
  >
    <div class="flex items-center px-4 pt-3 pb-2">
      <h2 class="font-semibold"><span class="text-muted">1 ·</span> Tela</h2>
      <span v-if="highlight" class="ml-2 text-xs text-accent-2">Pedido pelo site: escolha o que transmitir</span>
      <button
        class="-mx-2 -my-1 ml-auto rounded px-2 py-1 text-sm text-accent-2 hover:bg-panel-2 disabled:opacity-60"
        :disabled="loading"
        @click="$emit('refresh')"
      >
        {{ loading ? "Procurando…" : "Atualizar" }}
      </button>
    </div>
    <div class="min-h-0 flex-1 overflow-y-auto px-2 pb-2">
      <p v-if="!sources.length && !loading" class="px-2 text-sm text-muted">
        Nada encontrado. No macOS, libere o Telinha em Ajustes do Sistema → Privacidade e Segurança → Gravação de Tela, e
        abra o app de novo. No Windows, clique em Atualizar.
      </p>
      <template v-for="g in groups" :key="g.label">
        <p class="px-2 pt-2 pb-1 text-xs text-muted uppercase">{{ g.label }}</p>
        <label
          v-for="s in g.items"
          :key="s.id"
          class="flex items-center gap-3 rounded-lg border px-3 py-2.5 hover:bg-panel-2 has-[:focus-visible]:ring-2 has-[:focus-visible]:ring-accent/60"
          :class="selected === s.id ? 'border-accent/60 bg-panel-2' : 'border-transparent'"
        >
          <input v-model="selected" type="radio" name="source" :value="s.id" class="sr-only" />
          <span class="text-xl leading-none" aria-hidden="true">{{ g.icon }}</span>
          <span class="min-w-0 flex-1 truncate" :title="s.title">{{ s.title }}</span>
          <span
            class="h-4 w-4 shrink-0 rounded-full border-2"
            :class="selected === s.id ? 'border-accent bg-accent shadow-[inset_0_0_0_3px_var(--color-panel-2)]' : 'border-line'"
            aria-hidden="true"
          />
        </label>
      </template>
    </div>
  </section>
</template>
