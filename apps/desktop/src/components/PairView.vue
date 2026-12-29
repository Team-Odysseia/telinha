<script setup lang="ts">
import { ref } from "vue";
import { invoke } from "@tauri-apps/api/core";

defineProps<{ error: string | null }>();

const code = ref("");
const pairing = ref(false);
const pairError = ref<string | null>(null);

async function pair() {
  pairing.value = true;
  pairError.value = null;
  try {
    await invoke("pair", { code: code.value });
    code.value = "";
  } catch (e) {
    pairError.value = String(e);
  } finally {
    pairing.value = false;
  }
}
</script>

<template>
  <section class="mx-auto flex w-full max-w-md flex-1 flex-col justify-center gap-4">
    <div>
      <h1 class="text-lg font-semibold">Parear com o navegador</h1>
      <p class="mt-1 text-sm text-muted">
        No site, entre na sala e clique em <strong class="text-text">Transmitir</strong>. Digite aqui o código que aparecer,
        ou clique em "Abrir no app".
      </p>
    </div>
    <form class="flex flex-col gap-3" @submit.prevent="pair">
      <input
        v-model="code"
        name="code"
        autofocus
        autocomplete="off"
        spellcheck="false"
        placeholder="K7QM-4TX2"
        maxlength="12"
        class="rounded-lg border border-line bg-panel-2 px-3 py-3 text-center font-mono text-2xl tracking-widest uppercase"
      />
      <button
        class="rounded-lg bg-accent px-4 py-2.5 font-semibold text-bg disabled:opacity-50"
        :disabled="pairing || code.trim().length < 8"
      >
        {{ pairing ? "Pareando…" : "Parear" }}
      </button>
      <p v-if="pairError || error" class="text-sm text-danger">{{ pairError || error }}</p>
    </form>
  </section>
</template>
