<script setup lang="ts">
import { useVersionStore } from "../stores/version";

// Avisos de versão: deploy novo do site (popup no topo) e desalinhamento entre
// site, servidor e app (faixa vermelha). Só avisam; recarregar é escolha da pessoa.
const v = useVersionStore();
</script>

<template>
  <div
    v-if="v.updateAvailable"
    data-test="web-update"
    role="status"
    class="fixed top-3 left-1/2 z-50 flex -translate-x-1/2 items-center gap-3 rounded-xl border border-accent/40 bg-panel px-4 py-2.5 text-sm shadow-2xl"
  >
    <span>✨ Há uma versão nova do Telinha.</span>
    <button class="rounded-lg bg-accent px-3 py-1 font-semibold text-bg hover:bg-accent-2" @click="v.reload()">Atualizar</button>
    <button aria-label="Dispensar" class="-mx-2 -my-1 rounded px-2 py-1 text-muted hover:bg-panel-2 hover:text-text" @click="v.dismissUpdate()">
      ×
    </button>
  </div>

  <div v-if="v.problems.length" data-test="version-error" role="alert" class="border-b border-danger/40 bg-danger/15 px-4 py-2 text-sm text-danger">
    <p v-for="p in v.problems" :key="p.kind" class="flex flex-wrap items-center justify-center gap-x-3 text-center">
      {{ p.message }}
      <button v-if="p.kind === 'web'" class="rounded-lg bg-danger px-3 py-0.5 font-semibold text-white" @click="v.reload()">Recarregar</button>
    </p>
  </div>
</template>
