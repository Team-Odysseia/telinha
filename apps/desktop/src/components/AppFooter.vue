<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from "vue";
import { invoke } from "@tauri-apps/api/core";
import { listen, type UnlistenFn } from "@tauri-apps/api/event";
import { isNewer } from "../lib/version";
import { setSoundsOn, soundsOn } from "../lib/sounds";
import type { UiState, UpdateCheck, UpdateProgress } from "../types";

const props = defineProps<{ state: UiState; /** versão já baixada e pronta para instalar */ update: string | null }>();

type Phase = "idle" | "checking" | "confirm" | "updating";
const phase = ref<Phase>("idle");
const result = ref<{ text: string; tone: "ok" | "muted" | "danger" } | null>(null);
const progress = ref<UpdateProgress | null>(null);
const confirmUnpair = ref(false);
const unlisten: UnlistenFn[] = [];

const newer = computed(() => isNewer(props.state.latestApp, props.state.appVersion));
const appLabel = computed(() => (props.state.appVersion === "dev" ? "dev" : props.state.appVersion));
const percent = computed(() => {
  const p = progress.value;
  return p && p.total ? Math.min(100, Math.round((p.downloaded / p.total) * 100)) : null;
});

async function check(force = false) {
  result.value = null;
  phase.value = force ? "updating" : "checking";
  try {
    // Se houver versão nova, o app baixa, instala e reinicia: este invoke não volta.
    const r = await invoke<UpdateCheck>("check_update", { force });
    phase.value = "idle";
    switch (r.status) {
      case "latest":
        result.value = { text: "Você está na versão mais recente", tone: "ok" };
        break;
      case "dev":
        result.value = { text: "Build de desenvolvimento", tone: "muted" };
        break;
      case "needs_confirm":
        phase.value = "confirm";
        break;
      case "error":
        result.value = { text: r.message || "Não foi possível verificar.", tone: "danger" };
        break;
    }
  } catch (e) {
    phase.value = "idle";
    result.value = { text: String(e), tone: "danger" };
  }
}

async function unpair() {
  confirmUnpair.value = false;
  await invoke("unpair");
}

onMounted(async () => {
  unlisten.push(
    await listen<UpdateProgress>("update-progress", (e) => {
      progress.value = e.payload;
      phase.value = "updating";
    }),
  );
});
onBeforeUnmount(() => unlisten.forEach((u) => u()));
</script>

<template>
  <footer class="flex shrink-0 flex-col gap-1.5 text-xs text-muted">
    <!-- Atualização já baixada pelo app -->
    <div v-if="update && state.streaming === 'idle'" class="flex items-center gap-2 rounded-xl border border-ok/50 bg-ok/10 px-3 py-2 text-sm text-text">
      <span>Versão {{ update }} pronta.</span>
      <button class="glow ml-auto rounded-lg bg-ok px-3 py-1 font-semibold text-bg" @click="invoke('install_update')">
        Atualizar agora
      </button>
    </div>

    <div v-if="phase === 'confirm'" class="flex items-center gap-2 text-text" data-testid="update-confirm">
      <span>A transmissão vai parar para atualizar. Continuar?</span>
      <span class="-mx-2 ml-auto flex shrink-0">
        <button class="-my-1 rounded px-2 py-1 text-accent-2 hover:bg-panel-2" @click="check(true)">Sim</button>
        <button class="-my-1 rounded px-2 py-1 hover:bg-panel-2" @click="phase = 'idle'">Não</button>
      </span>
    </div>

    <p v-if="newer && !update && phase === 'idle'" class="text-accent-2" data-testid="update-available">
      Versão {{ state.latestApp }} disponível.
    </p>

    <div class="flex items-center gap-2">
      <span class="shrink-0" data-testid="app-version">App {{ appLabel }}</span>
      <button
        class="shrink-0 rounded-md border border-line px-1.5 py-0.5 hover:bg-panel-2"
        :title="soundsOn ? 'Som ao começar e encerrar a transmissão (clique para silenciar)' : 'Sons desligados (clique para ligar)'"
        :aria-pressed="soundsOn"
        @click="setSoundsOn(!soundsOn)"
      >
        {{ soundsOn ? "🔔" : "🔕" }}
      </button>
      <button
        class="shrink-0 rounded-md border px-2 py-0.5 hover:bg-panel-2 hover:text-text disabled:opacity-60"
        :class="newer || state.protocolMismatch ? 'glow border-accent/70 text-accent-2' : 'border-line'"
        :disabled="phase === 'checking' || phase === 'updating'"
        @click="check(false)"
      >
        Verificar atualizações
      </button>
      <span v-if="phase === 'checking'" class="truncate">Verificando…</span>
      <span v-else-if="phase === 'updating'" class="truncate text-accent-2">
        Atualizando…<template v-if="percent !== null"> {{ percent }}%</template>
      </span>
      <span
        v-else-if="result"
        class="truncate"
        :class="{ 'text-ok': result.tone === 'ok', 'text-danger': result.tone === 'danger' }"
        :title="result.text"
      >
        {{ result.text }}
      </span>
      <template v-if="state.paired">
        <template v-if="confirmUnpair">
          <span class="ml-auto shrink-0 text-text">Desparear este app?</span>
          <span class="-mx-2 flex shrink-0">
            <button class="-my-1 rounded px-2 py-1 text-danger hover:bg-panel-2" @click="unpair">Sim</button>
            <button class="-my-1 rounded px-2 py-1 hover:bg-panel-2" @click="confirmUnpair = false">Não</button>
          </span>
        </template>
        <button
          v-else
          class="-mx-2 -my-1 ml-auto shrink-0 rounded px-2 py-1 hover:bg-panel-2 hover:text-danger"
          @click="confirmUnpair = true"
        >
          Desparear
        </button>
      </template>
    </div>
  </footer>
</template>
