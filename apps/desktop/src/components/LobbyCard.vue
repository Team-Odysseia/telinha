<script setup lang="ts">
import type { AppLobby } from "../types";

defineProps<{ lobby: AppLobby | null; connected: boolean }>();
</script>

<template>
  <div class="flex min-w-0 flex-1 items-center gap-3 rounded-xl border border-line bg-panel px-4 py-2">
    <template v-if="lobby">
      <span class="shrink-0 text-xs text-muted">Sala</span>
      <span class="min-w-0 truncate font-semibold" :title="lobby.name">{{ lobby.name }}</span>
      <span class="shrink-0 text-sm text-muted">como {{ lobby.nickname }}</span>
      <span v-if="!lobby.canShare" class="ml-auto min-w-0 truncate text-sm text-danger" title="Peça ao dono da sala.">
        Sem permissão para transmitir nesta sala
      </span>
      <span v-else-if="lobby.busyBy" class="ml-auto min-w-0 truncate text-sm text-accent-2">
        {{ lobby.busyBy }} está transmitindo (uma pessoa por vez)
      </span>
    </template>
    <span v-else class="text-sm text-muted">
      {{ connected ? "Entre numa sala pelo navegador." : "Conectando ao servidor…" }}
    </span>
  </div>
</template>
