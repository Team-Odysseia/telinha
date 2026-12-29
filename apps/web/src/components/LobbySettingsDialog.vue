<script setup lang="ts">
import { ref, watch } from "vue";
import { DialogClose, DialogContent, DialogOverlay, DialogPortal, DialogRoot, DialogTitle } from "reka-ui";
import { useRoomStore } from "../stores/room";
import { useToast } from "../lib/toast";

const open = defineModel<boolean>("open", { required: true });
const store = useRoomStore();
const { show } = useToast();
const newPassword = ref("");

watch(open, (v) => {
  if (v) newPassword.value = "";
});

function savePassword() {
  const pw = newPassword.value;
  if ([...pw].length < 1 || [...pw].length > 64) {
    show("A senha precisa ter de 1 a 64 caracteres.", "error");
    return;
  }
  store.setPassword(pw);
  newPassword.value = "";
  show(store.lobby?.hasPassword ? "Senha trocada" : "Senha definida");
}

function removePassword() {
  store.setPassword(null);
  show("Senha removida");
}
</script>

<template>
  <DialogRoot v-model:open="open">
    <DialogPortal>
      <DialogOverlay class="fixed inset-0 z-40 bg-black/60" />
      <DialogContent class="fixed top-1/2 left-1/2 z-50 flex w-[26rem] -translate-1/2 flex-col gap-6 rounded-2xl bg-panel p-6 shadow-2xl">
        <DialogTitle class="text-lg font-semibold">Configurações da sala</DialogTitle>

        <fieldset class="flex flex-col gap-0.5">
          <legend class="mb-2 text-sm text-muted">Quem pode transmitir</legend>
          <label class="-mx-3 flex items-center gap-2 rounded-lg px-3 py-2 text-sm hover:bg-panel-2">
            <input
              type="radio"
              name="policy"
              value="everyone"
              :checked="store.lobby?.sharePolicy === 'everyone'"
              @change="store.setSharePolicy('everyone')"
            />
            Todos, menos quem eu bloquear <span class="text-muted">(lista de bloqueio)</span>
          </label>
          <label class="-mx-3 flex items-center gap-2 rounded-lg px-3 py-2 text-sm hover:bg-panel-2">
            <input
              type="radio"
              name="policy"
              value="permitted"
              :checked="store.lobby?.sharePolicy === 'permitted'"
              @change="store.setSharePolicy('permitted')"
            />
            Só quem eu liberar <span class="text-muted">(lista de liberação)</span>
          </label>
          <p class="mt-1 text-xs text-muted">
            Bloqueie ou libere pessoas com o clique direito na lista. Uma pessoa transmite por vez; você pode encerrar a transmissão
            de qualquer um.
          </p>
        </fieldset>

        <section class="flex flex-col gap-2">
          <h3 class="text-sm text-muted">
            Senha <span v-if="store.lobby?.hasPassword" class="text-ok">· ativa</span><span v-else>· sem senha</span>
          </h3>
          <form class="flex gap-2" @submit.prevent="savePassword">
            <input
              v-model="newPassword"
              name="new-password"
              type="password"
              autocomplete="new-password"
              placeholder="Nova senha"
              class="flex-1 rounded-lg border border-line bg-panel-2 px-3 py-2 text-sm outline-none focus:border-accent"
            />
            <button type="submit" class="rounded-lg bg-accent px-3 py-2 text-sm font-semibold text-bg">
              {{ store.lobby?.hasPassword ? "Trocar senha" : "Definir senha" }}
            </button>
          </form>
          <button
            v-if="store.lobby?.hasPassword"
            class="-mx-2 -my-1 self-start rounded px-2 py-1 text-sm text-danger hover:underline"
            @click="removePassword"
          >
            Remover senha
          </button>
          <p class="text-xs text-muted">Trocar a senha não tira ninguém da sala; vale para quem entrar depois.</p>
        </section>

        <DialogClose class="self-end rounded-lg px-3 py-2 text-sm hover:bg-panel-2">Fechar</DialogClose>
      </DialogContent>
    </DialogPortal>
  </DialogRoot>
</template>
