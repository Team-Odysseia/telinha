<script setup lang="ts">
import { computed, onBeforeUnmount, ref } from "vue";
import type { Member } from "@telinha/protocol";
import { useRoomStore } from "../stores/room";
import { useMediaStore } from "../stores/media";
import ConfirmDialog from "./ConfirmDialog.vue";

const store = useRoomStore();
const media = useMediaStore();
const streamFor = (id: string) => media.streamOf(id);
function onClick(m: Member) {
  const st = streamFor(m.id);
  if (st && m.id !== store.you) media.watch(st.id);
}
const menu = ref<{ member: Member; x: number; y: number } | null>(null);
const banTarget = ref<Member | null>(null);
const banOpen = computed({
  get: () => banTarget.value !== null,
  set: (v) => {
    if (!v) banTarget.value = null;
  },
});
const permitted = computed(() => store.lobby?.sharePolicy === "permitted");

function openMenu(ev: MouseEvent, m: Member) {
  if (!store.isOwner || m.id === store.you) return;
  ev.preventDefault();
  menu.value = { member: m, x: ev.clientX, y: ev.clientY };
  document.addEventListener("click", closeMenu, { once: true });
}
function closeMenu() {
  menu.value = null;
}
function onKey(ev: KeyboardEvent) {
  if (ev.key === "Escape") closeMenu();
}
document.addEventListener("keydown", onKey);
onBeforeUnmount(() => {
  document.removeEventListener("keydown", onKey);
  document.removeEventListener("click", closeMenu);
});

function run(action: () => void) {
  action();
  closeMenu();
}
</script>

<template>
  <section class="flex flex-col gap-1">
    <h2 class="px-2 pb-1 text-xs font-semibold tracking-wide text-muted uppercase">Na sala ({{ store.members.length }})</h2>
    <div
      v-for="m in store.members"
      :key="m.id"
      :data-member="m.id"
      class="flex items-center gap-2 rounded-lg px-2 py-1.5 text-sm hover:bg-panel-2"
      :class="[store.isOwner && m.id !== store.you ? 'cursor-context-menu' : '', streamFor(m.id) && m.id !== store.you ? 'cursor-pointer' : '']"
      :title="streamFor(m.id) && m.id !== store.you ? 'Clique para assistir' : undefined"
      @click="onClick(m)"
      @contextmenu="openMenu($event, m)"
    >
      <span v-if="streamFor(m.id)" title="Transmitindo">🔴</span>
      <span v-if="m.isOwner" title="Dono da sala">👑</span>
      <span class="truncate">{{ m.nickname }}</span>
      <span v-if="m.id === store.you" class="text-muted">(você)</span>
      <span v-if="streamFor(m.id)" data-viewers class="text-xs text-muted" title="Assistindo">👁 {{ streamFor(m.id)!.viewers }}</span>
      <span
        v-if="permitted || !m.canShare"
        class="ml-auto text-xs"
        :class="m.canShare ? 'text-ok' : 'text-muted'"
        :title="m.canShare ? 'Pode transmitir' : 'Não pode transmitir'"
      >
        {{ m.canShare ? "📡" : "⊘" }}
      </span>
      <span
        v-if="m.suspectedEvader"
        class="rounded bg-danger/20 px-1.5 py-0.5 text-xs text-danger"
        :class="permitted || !m.canShare ? '' : 'ml-auto'"
        title="Entrou de um IP que já foi banido"
      >
        ⚠ possível ban evadido
      </span>
    </div>

    <Teleport to="body">
      <div
        v-if="menu"
        role="menu"
        class="fixed z-50 min-w-48 rounded-xl border border-line bg-panel p-1 text-sm shadow-2xl"
        :style="{ left: `${menu.x}px`, top: `${menu.y}px` }"
        @click.stop
      >
        <p class="truncate px-3 py-1.5 text-xs text-muted">{{ menu.member.nickname }}</p>
        <button role="menuitem" class="menu-item" @click="run(() => store.transferOwner(menu!.member.id))">Tornar dono</button>
        <template v-if="permitted">
          <button v-if="!menu.member.canShare" role="menuitem" class="menu-item" @click="run(() => store.grantShare(menu!.member.id))">
            Liberar para transmitir
          </button>
          <button v-else role="menuitem" class="menu-item" @click="run(() => store.revokeShare(menu!.member.id))">
            Tirar permissão
          </button>
        </template>
        <template v-else>
          <button v-if="menu.member.canShare" role="menuitem" class="menu-item" @click="run(() => store.blockShare(menu!.member.id))">
            Bloquear de transmitir
          </button>
          <button v-else role="menuitem" class="menu-item" @click="run(() => store.unblockShare(menu!.member.id))">
            Desbloquear
          </button>
        </template>
        <button
          v-if="streamFor(menu.member.id)"
          role="menuitem"
          class="menu-item text-danger"
          @click="run(() => media.endStream(menu!.member.id))"
        >
          Encerrar transmissão
        </button>
        <button role="menuitem" class="menu-item text-danger" @click="run(() => store.kick(menu!.member.id))">Expulsar</button>
        <button
          role="menuitem"
          class="menu-item text-danger"
          @click="
            banTarget = menu!.member;
            closeMenu();
          "
        >
          Banir…
        </button>
      </div>
    </Teleport>

    <ConfirmDialog
      v-model:open="banOpen"
      :title="`Banir ${banTarget?.nickname ?? ''}?`"
      description="A pessoa sai da sala e não consegue mais voltar enquanto a sala existir."
      confirm-label="Banir"
      @confirm="banTarget && store.ban(banTarget.id)"
    />
  </section>
</template>

<style scoped>
@reference "../style.css";
.menu-item {
  @apply block w-full rounded-lg px-3 py-1.5 text-left hover:bg-panel-2;
}
</style>
