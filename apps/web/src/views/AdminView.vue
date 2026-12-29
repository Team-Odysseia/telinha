<script setup lang="ts">
import { computed, onBeforeUnmount, ref } from "vue";
import { AdminError, adminApi, clearSecret, gb, getSecret, setSecret, type AdminBan, type AdminMember, type AdminOverview, type AdminSettings } from "../lib/admin";
import { useToast } from "../lib/toast";

const { show } = useToast();
const secretInput = ref("");
const loginError = ref<string | null>(null);
const data = ref<AdminOverview | null>(null);
const bans = ref<AdminBan[]>([]);
const form = ref<AdminSettings | null>(null);
const lockError = ref<string | null>(null);
const banTarget = ref<{ member: AdminMember; reason: string; blockIp: boolean } | null>(null);
let timer: ReturnType<typeof setInterval> | null = null;

const usage = computed(() => data.value?.usage ?? null);
const pct = (v: number) => (usage.value ? Math.min(100, (v / usage.value.freeGB) * 100) : 0);
const overWarn = computed(() => !!usage.value && usage.value.egressGB >= (usage.value.freeGB * usage.value.warnPercent) / 100);

async function refresh() {
  try {
    const [o, b] = await Promise.all([adminApi.overview(), adminApi.bans()]);
    data.value = o;
    bans.value = b;
    if (!form.value) form.value = { ...o.settings };
  } catch (e) {
    if (e instanceof AdminError && (e.status === 401 || e.status === 429)) {
      logout(e.status === 429 ? "Tentativas demais. Espere alguns minutos." : "Segredo incorreto");
    } else show("Não foi possível falar com o servidor.", "error");
  }
}

async function login() {
  setSecret(secretInput.value);
  loginError.value = null;
  await refresh();
  if (data.value) timer = setInterval(refresh, 15_000);
}

function logout(msg: string | null = null) {
  clearSecret();
  data.value = null;
  form.value = null;
  loginError.value = msg;
  if (timer) clearInterval(timer);
  timer = null;
}

async function act(fn: () => Promise<unknown>, ok: string) {
  try {
    await fn();
    show(ok);
    await refresh();
  } catch {
    show("A ação falhou.", "error");
  }
}

async function unlock() {
  if (
    !confirm(
      "Liberar as transmissões? Se o consumo já passou da trava, a trava automática fica desligada até você salvar as configurações de novo. O limite do plano gratuito continua valendo.",
    )
  )
    return;
  lockError.value = null;
  try {
    await adminApi.unlock();
    show("Transmissões liberadas");
    await refresh();
  } catch (e) {
    if (e instanceof AdminError && e.status === 409) {
      lockError.value = "O consumo já passou do plano gratuito: não dá para destravar até o mês virar.";
    } else show("A ação falhou.", "error");
  }
}

const saveSettings = () => form.value && act(() => adminApi.saveSettings(form.value!), "Configurações salvas");
const deleteRoom = (code: string, name: string) => {
  if (confirm(`Apagar a sala "${name}"? Todos saem na hora.`)) void act(() => adminApi.deleteRoom(code), "Sala apagada");
};
const confirmBan = () => {
  const t = banTarget.value;
  if (!t) return;
  banTarget.value = null;
  void act(() => adminApi.ban({ deviceId: t.member.id, ip: t.member.ip || undefined, blockIp: t.blockIp, reason: t.reason }), `${t.member.nickname} banido`);
};

if (getSecret()) {
  void refresh().then(() => {
    if (data.value) timer = setInterval(refresh, 15_000);
  });
}
onBeforeUnmount(() => timer && clearInterval(timer));
</script>

<template>
  <main class="mx-auto flex max-w-4xl flex-col gap-6 p-6">
    <header class="flex items-center gap-3">
      <span class="text-xl font-black"><span class="text-accent">tel</span>inha</span>
      <h1 class="text-lg font-semibold">Painel admin</h1>
      <button v-if="data" class="ml-auto rounded-lg bg-panel-2 px-3 py-1.5 text-sm hover:bg-line" @click="logout()">Sair</button>
    </header>

    <form v-if="!data" class="flex max-w-sm flex-col gap-3 rounded-2xl border border-line bg-panel p-6" @submit.prevent="login">
      <label class="flex flex-col gap-1 text-sm">
        Segredo do admin
        <input v-model="secretInput" name="secret" type="password" required class="rounded-lg border border-line bg-panel-2 px-3 py-2" />
      </label>
      <p v-if="loginError" class="text-sm text-danger">{{ loginError }}</p>
      <button class="rounded-lg bg-accent px-4 py-2 text-sm font-semibold text-bg">Entrar</button>
    </form>

    <template v-else-if="usage && form">
      <section class="rounded-2xl border border-line bg-panel p-5">
        <div class="flex items-center gap-3">
          <h2 class="font-semibold">Consumo do mês</h2>
          <span class="text-sm text-muted">desde {{ usage.periodStart }}</span>
          <span class="ml-auto rounded px-2 py-0.5 text-sm" :class="usage.locked ? 'bg-danger/20 text-danger' : 'bg-ok/20 text-ok'">
            {{ usage.locked ? "Travado" : "Liberado" }}
          </span>
        </div>
        <p class="mt-3 text-3xl font-bold">{{ gb(usage.egressGB) }} / {{ usage.freeGB }} GB</p>
        <div class="relative mt-3 h-3 rounded-full bg-panel-2">
          <div class="h-3 rounded-full" :class="overWarn ? 'bg-danger' : 'bg-accent'" :style="{ width: `${pct(usage.egressGB)}%` }" />
          <div class="absolute -top-1 h-5 w-0.5 bg-accent-2" :style="{ left: `${usage.warnPercent}%` }" title="Aviso" />
          <div class="absolute -top-1 h-5 w-0.5 bg-danger" :style="{ left: `${pct(usage.lockGB)}%` }" title="Trava" />
        </div>
        <p class="mt-3 text-sm text-muted">
          Projeção para o mês: <strong class="text-text">{{ gb(usage.projectedGB) }} GB</strong> · trava em {{ usage.lockGB }} GB ·
          aviso em {{ usage.warnPercent }}%
          <span v-if="usage.override"> · trava automática desligada (destravado à mão; salvar as configurações rearma)</span>
        </p>
        <p v-if="overWarn" class="mt-2 text-sm font-semibold text-danger">Acima do aviso</p>
        <div class="mt-4">
          <button
            v-if="usage.locked"
            class="rounded-lg bg-panel-2 px-4 py-2 text-sm hover:bg-line"
            @click="unlock"
          >
            Destravar
          </button>
          <button v-else class="rounded-lg bg-danger px-4 py-2 text-sm font-semibold text-bg" @click="act(adminApi.lock, 'Transmissões travadas')">
            Travar agora
          </button>
          <p v-if="lockError" class="mt-2 text-sm text-danger">{{ lockError }}</p>
        </div>
      </section>

      <form class="grid grid-cols-2 gap-3 rounded-2xl border border-line bg-panel p-5 text-sm sm:grid-cols-4" @submit.prevent="saveSettings">
        <h2 class="col-span-full font-semibold">Configurações</h2>
        <label class="flex flex-col gap-1">Trava (GB)<input v-model.number="form.lockGB" type="number" min="1" max="1000" class="input" /></label>
        <label class="flex flex-col gap-1">Aviso (%)<input v-model.number="form.warnPercent" type="number" min="1" max="99" class="input" /></label>
        <label class="flex flex-col gap-1">
          Teto de qualidade
          <select v-model="form.qualityCap" class="input"><option value="720p">720p</option><option value="360p">360p</option></select>
        </label>
        <label class="flex flex-col gap-1">Pessoas por sala<input v-model.number="form.defaultMaxMembers" type="number" min="2" max="50" class="input" /></label>
        <button class="col-span-full justify-self-start rounded-lg bg-accent px-4 py-2 font-semibold text-bg">Salvar</button>
      </form>

      <section class="rounded-2xl border border-line bg-panel p-5">
        <h2 class="font-semibold">Salas ao vivo ({{ data!.rooms.length }})</h2>
        <p v-if="!data!.rooms.length" class="mt-2 text-sm text-muted">Nenhuma sala aberta.</p>
        <div v-for="r in data!.rooms" :key="r.code" class="mt-4 rounded-xl border border-line p-3">
          <div class="flex items-center gap-2">
            <strong>{{ r.name }}</strong>
            <span class="text-xs text-muted">{{ r.code }} · {{ r.members.length }} pessoas · {{ r.streams }} transmitindo</span>
            <button class="ml-auto rounded-lg bg-danger/20 px-3 py-1 text-sm text-danger hover:bg-danger/30" @click="deleteRoom(r.code, r.name)">
              Apagar sala
            </button>
          </div>
          <ul class="mt-2 flex flex-col gap-1 text-sm">
            <li v-for="m in r.members" :key="m.id" class="flex items-center gap-2">
              <span v-if="m.isOwner">👑</span>
              <span v-if="m.streaming">🔴</span>
              <span>{{ m.nickname }}</span>
              <span class="text-xs text-muted">{{ m.ip }}</span>
              <button class="-mx-2 -my-1 ml-auto rounded px-2 py-1 text-xs text-danger hover:underline" @click="banTarget = { member: m, reason: '', blockIp: false }">
                Banir global…
              </button>
            </li>
          </ul>
        </div>
      </section>

      <section v-if="banTarget" class="rounded-2xl border border-danger bg-panel p-5 text-sm">
        <h2 class="font-semibold">Banir {{ banTarget.member.nickname }} de todas as salas?</h2>
        <label class="mt-3 flex flex-col gap-1">Motivo<input v-model="banTarget.reason" maxlength="200" class="input" /></label>
        <label class="-mx-3 mt-2 flex items-center gap-2 rounded-lg px-3 py-2 hover:bg-panel-2">
          <input v-model="banTarget.blockIp" type="checkbox" />
          Bloquear IP ({{ banTarget.member.ip || "desconhecido" }})
        </label>
        <div class="mt-3 flex gap-2">
          <button class="rounded-lg bg-panel-2 px-4 py-2 hover:bg-line" @click="banTarget = null">Cancelar</button>
          <button class="rounded-lg bg-danger px-4 py-2 font-semibold text-bg" @click="confirmBan">Confirmar ban</button>
        </div>
      </section>

      <section class="rounded-2xl border border-line bg-panel p-5 text-sm">
        <h2 class="font-semibold">Bans globais ({{ bans.length }})</h2>
        <p v-if="!bans.length" class="mt-2 text-muted">Ninguém banido.</p>
        <ul class="mt-2 flex flex-col gap-1">
          <li v-for="b in bans" :key="b.id" class="flex items-center gap-2">
            <span>{{ b.nickname || b.deviceId || b.ip }}</span>
            <span class="text-xs text-muted">{{ b.ip }}{{ b.blockIp ? " (IP bloqueado)" : "" }} · {{ b.reason }}</span>
            <button class="-mx-2 -my-1 ml-auto rounded px-2 py-1 text-xs hover:underline" @click="act(() => adminApi.unban(b.id), 'Ban removido')">Remover</button>
          </li>
        </ul>
      </section>
    </template>
  </main>
</template>

<style scoped>
@reference "../style.css";
.input {
  @apply rounded-lg border border-line bg-panel-2 px-3 py-2;
}
</style>
