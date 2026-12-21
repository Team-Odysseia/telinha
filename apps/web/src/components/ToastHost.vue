<script setup lang="ts">
import { useToast } from "../lib/toast";
const { toasts, dismiss } = useToast();
</script>

<template>
  <div class="pointer-events-none fixed bottom-4 left-1/2 z-50 flex -translate-x-1/2 flex-col items-center gap-2">
    <button
      v-for="t in toasts"
      :key="t.id"
      role="status"
      class="pointer-events-auto rounded-lg px-4 py-2 text-sm shadow-lg"
      :class="t.kind === 'error' ? 'bg-danger text-white' : 'bg-panel-2 text-text'"
      @click="dismiss(t.id)"
    >
      {{ t.text }}
    </button>
  </div>
</template>
