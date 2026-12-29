<script setup lang="ts">
import { ref } from "vue";
import { useRouter } from "vue-router";
import { ApiError, createLobby, type SharePolicy } from "../lib/api";
import { getNickname, setNickname, validateNickname } from "../lib/device";
import { useToast } from "../lib/toast";
import { useRoomStore } from "../stores/room";

const router = useRouter();
const room = useRoomStore();
const { show } = useToast();
const name = ref("");
const nickname = ref(getNickname());
const password = ref("");
const sharePolicy = ref<SharePolicy>("everyone");
const busy = ref(false);
const error = ref<string | null>(null);

const messages: Record<string, string> = {
  rate_limited: "Você criou salas demais em pouco tempo. Espere um minuto.",
  banned: "Você está banido do Telinha.",
  invalid_request: "Confira o nome da sala, o nickname e a senha.",
  network: "Não foi possível falar com o servidor.",
};

async function create() {
  error.value = null;
  const n = name.value.trim();
  if ([...n].length < 1 || [...n].length > 40) {
    error.value = "O nome da sala precisa ter de 1 a 40 caracteres.";
    return;
  }
  const nickErr = validateNickname(nickname.value);
  if (nickErr) {
    error.value = nickErr;
    return;
  }
  if ([...password.value].length > 64) {
    error.value = "A senha pode ter no máximo 64 caracteres.";
    return;
  }
  busy.value = true;
  try {
    const code = await createLobby({ name: n, nickname: nickname.value.trim(), password: password.value || undefined,
      sharePolicy: sharePolicy.value,
    });
    setNickname(nickname.value);
    if (password.value) room.rememberPassword(code, password.value);
    await router.push({ name: "lobby", params: { code } });
  } catch (e) {
    const code = e instanceof ApiError ? e.code : "internal";
    show(messages[code] ?? "Não foi possível criar a sala.", "error");
  } finally {
    busy.value = false;
  }
}
</script>

<template>
  <main class="flex min-h-full flex-col items-center justify-center gap-8 p-6">
    <header class="text-center">
      <h1 class="text-5xl font-black tracking-tight"><span class="text-accent">tel</span>inha</h1>
      <p class="mt-2 text-muted">Compartilhe a tela com os amigos, com qualidade.</p>
    </header>

    <form class="flex w-full max-w-sm flex-col gap-4 rounded-2xl bg-panel p-6 shadow-xl" @submit.prevent="create">
      <h2 class="text-lg font-semibold">Criar uma sala</h2>
      <label class="flex flex-col gap-1 text-sm">
        <span class="text-muted">Nome da sala</span>
        <input v-model="name" name="name" maxlength="60" placeholder="Sala do Fulano"
          class="rounded-lg border border-line bg-panel-2 px-3 py-2 outline-none focus:border-accent" />
      </label>
      <label class="flex flex-col gap-1 text-sm">
        <span class="text-muted">Seu nickname</span>
        <input v-model="nickname" name="nickname" maxlength="40" autocomplete="nickname"
          class="rounded-lg border border-line bg-panel-2 px-3 py-2 outline-none focus:border-accent" />
      </label>
      <label class="flex flex-col gap-1 text-sm">
        <span class="text-muted">Senha <span class="opacity-70">(opcional)</span></span>
        <input v-model="password" name="password" type="password" autocomplete="new-password"
          class="rounded-lg border border-line bg-panel-2 px-3 py-2 outline-none focus:border-accent" />
      </label>
      <fieldset class="flex flex-col gap-1.5 text-sm">
        <legend class="mb-1 text-muted">Quem pode transmitir</legend>
        <label class="flex items-center gap-2">
          <input v-model="sharePolicy" type="radio" name="sharePolicy" value="everyone" />
          Todos (você bloqueia quem quiser)
        </label>
        <label class="flex items-center gap-2">
          <input v-model="sharePolicy" type="radio" name="sharePolicy" value="permitted" />
          Só você (você libera quem quiser)
        </label>
      </fieldset>
      <p v-if="error" class="text-sm text-danger">{{ error }}</p>
      <button type="submit" :disabled="busy"
        class="rounded-lg bg-accent px-4 py-2 font-semibold text-bg transition hover:bg-accent-2 disabled:opacity-50">
        Criar sala
      </button>
      <p class="text-center text-xs text-muted">Para entrar numa sala existente, abra o link que te mandaram.</p>
    </form>
  </main>
</template>
