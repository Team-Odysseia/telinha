<script setup lang="ts">
import type { AppLobby } from "../types";

defineProps<{ lobby: AppLobby | null; connected: boolean }>();
</script>

<template>
  <section class="shrink-0 rounded-xl border border-line bg-panel px-4 py-3">
    <template v-if="lobby">
      <p class="flex items-baseline gap-2">
        <span class="text-xs text-muted">Sala</span>
        <span class="min-w-0 truncate font-semibold">{{ lobby.name }}</span>
        <span class="ml-auto shrink-0 text-sm text-muted">como {{ lobby.nickname }}</span>
      </p>
      <p v-if="!lobby.canShare" class="mt-1 text-sm text-danger">
        Você não tem permissão para transmitir nesta sala. Peça ao dono.
      </p>
      <p v-else-if="lobby.busyBy" class="mt-1 text-sm text-accent-2">
        {{ lobby.busyBy }} está transmitindo. Só uma pessoa transmite por vez.
      </p>
    </template>
    <p v-else class="text-sm text-muted">
      {{ connected ? "Entre numa sala pelo navegador." : "Conectando ao servidor…" }}
    </p>
  </section>
</template>
