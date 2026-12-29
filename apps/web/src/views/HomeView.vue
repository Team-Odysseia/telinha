<script setup lang="ts">
import { ref } from "vue";
import { useRouter } from "vue-router";
import { ApiError, createLobby, type SharePolicy } from "../lib/api";
import { getNickname, setNickname, validateNickname } from "../lib/device";
import { useToast } from "../lib/toast";
import { useRoomStore } from "../stores/room";
import { parseInviteCode } from "../lib/invite";
import { WINDOWS_DOWNLOAD_URL } from "../lib/download";
import Logo from "../components/Logo.vue";

const router = useRouter();
const room = useRoomStore();
const { show } = useToast();
const name = ref("");
const nickname = ref(getNickname());
const password = ref("");
const sharePolicy = ref<SharePolicy>("everyone");
const busy = ref(false);
const error = ref<string | null>(null);
const invite = ref("");
const inviteError = ref<string | null>(null);

const messages: Record<string, string> = {
  rate_limited: "Você criou salas demais em pouco tempo. Espere um minuto.",
  banned: "Você está banido do Telinha.",
  invalid_request: "Confira o nome da sala, o nickname e a senha.",
  network: "Não foi possível falar com o servidor.",
};

async function enter() {
  const code = parseInviteCode(invite.value);
  if (!code) {
    inviteError.value = "Código ou link inválido. O código tem 8 letras e números, como K7QM4TX2.";
    return;
  }
  inviteError.value = null;
  await router.push({ name: "lobby", params: { code } });
}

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
      <h1 class="text-5xl"><Logo /></h1>
      <p class="mt-2 text-muted">Compartilhe a tela com os amigos, com qualidade.</p>
    </header>

    <div class="grid w-full max-w-3xl grid-cols-1 gap-6 md:grid-cols-2">
      <form class="flex h-full flex-col gap-4 rounded-2xl bg-panel p-6 shadow-xl" @submit.prevent="create">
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
        <fieldset class="flex flex-col gap-0.5 text-sm">
          <legend class="mb-1 text-muted">Quem pode transmitir</legend>
          <label class="-mx-3 flex items-center gap-2 rounded-lg px-3 py-2 hover:bg-panel-2">
            <input v-model="sharePolicy" type="radio" name="sharePolicy" value="everyone" />
            Todos (você bloqueia quem quiser)
          </label>
          <label class="-mx-3 flex items-center gap-2 rounded-lg px-3 py-2 hover:bg-panel-2">
            <input v-model="sharePolicy" type="radio" name="sharePolicy" value="permitted" />
            Só você (você libera quem quiser)
          </label>
        </fieldset>
        <p v-if="error" class="text-sm text-danger">{{ error }}</p>
        <button type="submit" :disabled="busy"
          class="mt-auto rounded-lg bg-accent px-4 py-2 font-semibold text-bg transition hover:bg-accent-2 disabled:opacity-50">
          Criar sala
        </button>
      </form>

      <form class="flex h-full flex-col gap-4 rounded-2xl bg-panel p-6 shadow-xl" @submit.prevent="enter">
        <h2 class="text-lg font-semibold">Entrar numa sala</h2>
        <label class="flex flex-col gap-1 text-sm">
          <span class="text-muted">Código ou link do convite</span>
          <input v-model="invite" name="invite" autocomplete="off" spellcheck="false" placeholder="K7QM4TX2"
            class="rounded-lg border border-line bg-panel-2 px-3 py-2 font-mono tracking-wider outline-none focus:border-accent"
            @input="inviteError = null" />
        </label>
        <p v-if="inviteError" data-test="invite-error" class="text-sm text-danger">{{ inviteError }}</p>
        <p class="text-sm text-muted">Cole o link que te mandaram ou digite o código da sala. O nickname é pedido em seguida.</p>
        <button type="submit"
          class="mt-auto rounded-lg bg-panel-2 px-4 py-2 font-semibold transition hover:bg-line">
          Entrar
        </button>
      </form>
    </div>

    <div class="flex flex-col items-center gap-2">
      <a :href="WINDOWS_DOWNLOAD_URL" data-test="home-download"
        class="rounded-lg border border-line bg-panel px-5 py-2.5 font-semibold hover:border-accent hover:text-accent-2">
        Baixar o app para Windows
      </a>
      <RouterLink to="/baixar" class="-mx-2 -my-1 rounded px-2 py-1 text-xs text-muted hover:text-text hover:underline">Como instalar</RouterLink>
    </div>
  </main>
</template>
