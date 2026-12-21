<script setup lang="ts">
import { ref } from "vue";
import { validateNickname } from "../lib/device";

const props = defineProps<{
  mode: "nickname" | "password";
  needsPassword?: boolean;
  initialNickname?: string;
  error?: string | null;
  busy?: boolean;
  lobbyName?: string;
}>();
const emit = defineEmits<{ submit: [{ nickname: string; password?: string }] }>();

const nickname = ref(props.initialNickname ?? "");
const password = ref("");
const nickError = ref<string | null>(null);
const showPassword = () => props.mode === "password" || props.needsPassword;

function onSubmit() {
  nickError.value = validateNickname(nickname.value);
  if (nickError.value) return;
  const out: { nickname: string; password?: string } = { nickname: nickname.value.trim() };
  if (showPassword()) out.password = password.value;
  emit("submit", out);
}
</script>

<template>
  <form class="mx-auto flex w-full max-w-sm flex-col gap-4 rounded-2xl bg-panel p-6 shadow-xl" @submit.prevent="onSubmit">
    <h1 class="text-lg font-semibold">
      Entrar em <span class="text-accent">{{ lobbyName ?? "sala" }}</span>
    </h1>
    <label class="flex flex-col gap-1 text-sm">
      <span class="text-muted">Seu nickname</span>
      <input
        v-model="nickname"
        name="nickname"
        maxlength="40"
        autocomplete="nickname"
        class="rounded-lg border border-line bg-panel-2 px-3 py-2 outline-none focus:border-accent"
        :autofocus="mode === 'nickname'"
      />
      <span v-if="nickError" class="text-danger">{{ nickError }}</span>
    </label>
    <label v-if="showPassword()" class="flex flex-col gap-1 text-sm">
      <span class="text-muted">Senha da sala</span>
      <input
        v-model="password"
        name="password"
        type="password"
        autocomplete="off"
        class="rounded-lg border border-line bg-panel-2 px-3 py-2 outline-none focus:border-accent"
        :autofocus="mode === 'password'"
      />
    </label>
    <p v-if="error" class="text-sm text-danger">{{ error }}</p>
    <button
      type="submit"
      :disabled="busy"
      class="rounded-lg bg-accent px-4 py-2 font-semibold text-bg transition hover:bg-accent-2 disabled:opacity-50"
    >
      Entrar
    </button>
  </form>
</template>
