<script setup lang="ts">
import { onMounted } from "vue";
import ToastHost from "./components/ToastHost.vue";
import VersionBar from "./components/VersionBar.vue";
import { useRoomStore } from "./stores/room";
import { useVersionStore } from "./stores/version";

const room = useRoomStore();
const version = useVersionStore();
onMounted(() => version.start());
</script>

<template>
  <div class="flex h-full flex-col">
    <VersionBar />
    <div class="relative min-h-0 flex-1 overflow-auto">
      <RouterView />
    </div>
    <footer data-test="versions" class="shrink-0 px-3 py-1 text-center text-[11px] text-muted/60 select-none">
      <span>Site {{ version.web }}</span>
      <span v-if="room.appOnline"> · App {{ room.appVersion ?? "antigo" }}</span>
    </footer>
  </div>
  <ToastHost />
</template>
