<script setup lang="ts">
// Logo do Telinha: não seleciona texto; com `to`, vira link.
defineProps<{ to?: string }>();
</script>

<template>
  <RouterLink v-if="to" :to="to" class="logo cursor-pointer font-black tracking-tight select-none">
    <span class="text-accent">tel</span>inha
  </RouterLink>
  <span v-else class="logo cursor-default font-black tracking-tight select-none"><span class="text-accent">tel</span>inha</span>
</template>
