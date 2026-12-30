<script setup lang="ts">
import { onBeforeUnmount, ref, watch } from "vue";
import { useRouter } from "vue-router";
import { useRoomStore } from "../stores/room";
import { getNickname } from "../lib/device";
import { useToast } from "../lib/toast";
import { setSoundsOn, soundsOn } from "../lib/sounds";
import JoinForm from "../components/JoinForm.vue";
import MemberList from "../components/MemberList.vue";
import LobbySettingsDialog from "../components/LobbySettingsDialog.vue";
import StreamStage from "../components/StreamStage.vue";
import DevPublishDialog from "../components/DevPublishDialog.vue";
import AppStreamButton from "../components/AppStreamButton.vue";
import Logo from "../components/Logo.vue";
import { useMediaStore } from "../stores/media";

const props = defineProps<{ code: string }>();
const store = useRoomStore();
const router = useRouter();
const { show } = useToast();
const settingsOpen = ref(false);
const media = useMediaStore();
const devPublish = import.meta.env.VITE_DEV_PUBLISH === "true";
const publishOpen = ref(false);
// O formulário continua montado enquanto a entrada é tentada, para não perder o
// que a pessoa digitou se a senha estiver errada.
const showForm = ref(false);
watch(
  () => store.phase,
  (p) => {
    if (p === "need_nickname" || p === "need_password") showForm.value = true;
    else if (p !== "joining") showForm.value = false;
  },
);

watch(
  () => props.code,
  (c) => store.open(c),
  { immediate: true },
);
onBeforeUnmount(() => store.leave());

watch(
  () => store.isOwner,
  (now, before) => {
    if (now && before === false) show("Agora você é o dono da sala 👑");
  },
);

async function copyLink() {
  try {
    await navigator.clipboard.writeText(store.inviteLink);
    show("Link copiado");
  } catch {
    show(store.inviteLink);
  }
}

function submitJoin(v: { nickname: string; password?: string }) {
  store.join(v.nickname, v.password);
}
</script>

<template>
  <main class="flex h-full flex-col">
    <!-- Entrando / pedindo dados -->
    <div v-if="store.phase === 'loading' || (store.phase === 'joining' && !showForm)" class="flex h-full items-center justify-center text-muted">
      Entrando na sala…
    </div>

    <div v-else-if="showForm && (store.phase === 'need_nickname' || store.phase === 'need_password' || store.phase === 'joining')" class="flex h-full items-center justify-center p-6">
      <JoinForm
        :mode="store.phase === 'need_password' ? 'password' : 'nickname'"
        :needs-password="store.needsPassword"
        :initial-nickname="getNickname()"
        :error="store.joinError"
        :lobby-name="store.preview?.name"
        :busy="store.phase === 'joining'"
        @submit="submitJoin"
      />
    </div>

    <!-- Fim -->
    <div v-else-if="store.phase === 'ended' && store.end" class="flex h-full flex-col items-center justify-center gap-4 p-6 text-center">
      <h1 class="text-2xl font-semibold">{{ store.end.title }}</h1>
      <p v-if="store.end.detail" class="max-w-md text-muted">{{ store.end.detail }}</p>
      <div class="flex gap-2">
        <button v-if="store.end.canRetry" class="rounded-lg bg-panel-2 px-4 py-2 text-sm hover:bg-line" @click="store.open(code)">
          Tentar de novo
        </button>
        <button class="rounded-lg bg-accent px-4 py-2 text-sm font-semibold text-bg" @click="router.push({ name: 'home' })">
          Criar outra sala
        </button>
      </div>
    </div>

    <!-- Na sala -->
    <template v-else-if="store.phase === 'in_room' && store.lobby">
      <div v-if="store.status === 'reconnecting'" class="bg-accent/20 py-1 text-center text-sm text-accent-2">Reconectando…</div>
      <header class="flex items-center gap-3 border-b border-line px-4 py-3">
        <Logo class="text-xl" />
        <h1 class="truncate text-lg font-semibold">{{ store.lobby.name }}</h1>
        <span v-if="store.lobby.hasPassword" title="Sala com senha">🔒</span>
        <div class="ml-auto flex items-center gap-2">
          <AppStreamButton v-if="media.publishing === 'idle'" />
          <template v-if="devPublish && store.me?.canShare">
            <button
              v-if="media.publishing === 'idle'"
              v-show="!Object.keys(media.streams).length"
              class="rounded-lg bg-accent px-3 py-1.5 text-sm font-semibold text-bg"
              @click="publishOpen = true"
            >
              Transmitir (teste)
            </button>
            <button v-else class="rounded-lg bg-danger px-3 py-1.5 text-sm font-semibold text-bg" @click="media.stopPublishing()">
              {{ media.publishing === "starting" ? "Conectando…" : "Parar transmissão" }}
            </button>
          </template>
          <button
            class="rounded-lg bg-panel-2 px-3 py-1.5 text-sm hover:bg-line"
            :title="soundsOn ? 'Avisos sonoros ligados (clique para silenciar)' : 'Avisos sonoros desligados (clique para ligar)'"
            :aria-pressed="soundsOn"
            data-test="sounds-toggle"
            @click="setSoundsOn(!soundsOn)"
          >
            {{ soundsOn ? "🔔" : "🔕" }}
          </button>
          <button class="rounded-lg bg-panel-2 px-3 py-1.5 text-sm hover:bg-line" @click="copyLink">Copiar link</button>
          <button v-if="store.isOwner" class="rounded-lg bg-panel-2 px-3 py-1.5 text-sm hover:bg-line" @click="settingsOpen = true">
            ⚙ Sala
          </button>
        </div>
      </header>
      <div class="flex min-h-0 flex-1">
        <aside class="w-64 shrink-0 overflow-y-auto border-r border-line p-3">
          <MemberList />
        </aside>
        <section class="min-w-0 flex-1 p-4">
          <StreamStage />
        </section>
      </div>
      <LobbySettingsDialog v-model:open="settingsOpen" />
      <DevPublishDialog v-if="devPublish" v-model:open="publishOpen" />
    </template>
  </main>
</template>
