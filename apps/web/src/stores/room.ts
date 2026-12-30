import { computed, ref } from "vue";
import { defineStore } from "pinia";
import type { AppStatus, Envelope, LobbyInfo, Member, MemberLeft, OwnerChanged, PairingCode, RoomState } from "@telinha/protocol";
import { ApiError, getLobby, type LobbyPreview } from "../lib/api";
import { getNickname, setNickname } from "../lib/device";
import { playCue } from "../lib/sounds";
import { RoomSocket, type EndReason, type RoomSocketOptions, type SocketStatus } from "../lib/roomSocket";
import { useMediaStore } from "./media";

const mediaTypes = new Set([
  "room_state", "ice_servers", "stream_started", "stream_viewers", "stream_ended",
  "stream_answer", "watch_offer", "watch_ready", "watch_ended", "error", "stream_idle_warning",
  "stream_preview", "low_layer",
]);

export type Phase = "idle" | "loading" | "need_nickname" | "need_password" | "joining" | "in_room" | "ended";

export interface EndInfo {
  title: string;
  detail: string;
  canRetry: boolean;
}

type SocketFactory = (o: RoomSocketOptions) => RoomSocket;
const defaultFactory: SocketFactory = (o) => new RoomSocket(o);

function ended(title: string, detail = "", canRetry = false): EndInfo {
  return { title, detail, canRetry };
}

export const useRoomStore = defineStore("room", () => {
  const code = ref("");
  const phase = ref<Phase>("idle");
  const preview = ref<LobbyPreview | null>(null);
  const lobby = ref<LobbyInfo | null>(null);
  const you = ref<string | null>(null);
  const members = ref<Member[]>([]);
  const status = ref<SocketStatus>("closed");
  const end = ref<EndInfo | null>(null);
  const joinError = ref<string | null>(null);
  // App desktop pareado a este navegador.
  const appOnline = ref(false);
  const appVersion = ref<string | null>(null);
  const appProtocol = ref<number | null>(null);
  const pairingCode = ref<PairingCode | null>(null);
  let socket: RoomSocket | null = null;
  // Cada open()/leave() invalida continuações assíncronas anteriores.
  let openGen = 0;
  // Senha de quem acabou de criar a sala: só em memória, usada uma vez.
  let pending: { code: string; password: string } | null = null;

  function rememberPassword(c: string, password: string) {
    pending = { code: c, password };
  }

  const me = computed(() => members.value.find((m) => m.id === you.value) ?? null);
  const owner = computed(() => members.value.find((m) => m.isOwner) ?? null);
  const isOwner = computed(() => me.value?.isOwner ?? false);
  const inviteLink = computed(() => `${location.origin}/l/${code.value}`);
  const needsPassword = computed(() => preview.value?.hasPassword ?? false);

  function sortMembers() {
    members.value.sort((a, b) => a.joinedAt.localeCompare(b.joinedAt));
  }

  function upsert(m: Member) {
    const i = members.value.findIndex((x) => x.id === m.id);
    if (i >= 0) members.value[i] = m;
    else members.value.push(m);
    sortMembers();
  }

  /** Aplica um envelope do servidor ao estado. */
  function apply(e: Envelope) {
    if (mediaTypes.has(e.type)) useMediaStore().apply(e);
    switch (e.type) {
      case "room_state": {
        const st = e.payload as RoomState;
        lobby.value = st.lobby;
        you.value = st.you;
        members.value = [...st.members];
        sortMembers();
        joinError.value = null;
        phase.value = "in_room";
        break;
      }
      case "member_joined": {
        const m = e.payload as Member;
        if (m.id !== you.value && !members.value.some((x) => x.id === m.id)) playCue("join");
        upsert(m);
        break;
      }
      case "member_updated":
        upsert(e.payload as Member);
        break;
      case "member_left": {
        const id = (e.payload as MemberLeft).memberId;
        if (id !== you.value && members.value.some((m) => m.id === id)) playCue("leave");
        members.value = members.value.filter((m) => m.id !== id);
        break;
      }
      case "owner_changed": {
        const id = (e.payload as OwnerChanged).memberId;
        members.value = members.value.map((m) => ({ ...m, isOwner: m.id === id }));
        break;
      }
      case "lobby_updated":
        lobby.value = e.payload as LobbyInfo;
        break;
      case "app_status": {
        const st = e.payload as AppStatus;
        appOnline.value = st.online;
        appVersion.value = st.online ? st.version || null : null;
        appProtocol.value = st.online ? st.protocol || null : null;
        if (appOnline.value) pairingCode.value = null;
        break;
      }
      case "pairing_code":
        pairingCode.value = e.payload as PairingCode;
        break;
    }
  }

  function onEnd(r: EndReason) {
    socket = null;
    useMediaStore().reset();
    phaseFromEnd(r);
  }

  function phaseFromEnd(r: EndReason) {
    if (r.kind === "closed_by_user") {
      phase.value = "idle";
      return;
    }
    if (r.kind === "removed") {
      const byReason: Record<string, EndInfo> = {
        replaced: ended("Você abriu esta sala em outra aba", "Feche esta aba ou continue pela outra."),
        deleted: ended("Essa sala foi apagada pelo administrador"),
        kicked: ended("Você foi expulso da sala", "O dono da sala te removeu. Você pode tentar entrar de novo.", true),
        banned: ended("Você foi banido desta sala"),
      };
      end.value = byReason[r.reason] ?? ended("Você saiu da sala", "", true);
      phase.value = "ended";
      return;
    }
    const err = r.error;
    switch (err.code) {
      case "password_required":
        // Pedido normal de senha (ex.: voltou depois da tolerância): sem mensagem de erro.
        joinError.value = null;
        phase.value = "need_password";
        return;
      case "wrong_password":
        joinError.value = err.message || "Senha incorreta.";
        phase.value = "need_password";
        return;
      case "network":
        end.value = ended("Não foi possível conectar à sala", "Verifique sua conexão e tente de novo.", true);
        break;
      case "rate_limited":
        joinError.value = "Muitas tentativas, espere alguns minutos";
        phase.value = "need_password";
        return;
      case "invalid_request":
        joinError.value = err.message || "Dados inválidos.";
        phase.value = "need_nickname";
        return;
      case "lobby_full":
        end.value = ended("A sala está cheia", "Tente de novo quando alguém sair.", true);
        break;
      case "banned":
        end.value = ended("Você está banido desta sala");
        break;
      case "lobby_not_found":
        end.value = ended("Essa sala não existe mais", "Salas vazias são apagadas depois de um minuto.");
        break;
      default:
        end.value = ended("Não foi possível entrar na sala", err.message, true);
    }
    phase.value = "ended";
  }

  async function open(c: string, factory: SocketFactory = defaultFactory) {
    leave();
    const gen = ++openGen;
    code.value = c;
    phase.value = "loading";
    end.value = null;
    joinError.value = null;
    let pv: LobbyPreview;
    try {
      pv = await getLobby(c);
    } catch (e) {
      if (gen !== openGen) return;
      if (e instanceof ApiError && e.code === "lobby_not_found") {
        end.value = ended("Essa sala não existe mais", "Salas vazias são apagadas depois de um minuto.");
      } else {
        end.value = ended("Não foi possível abrir a sala", "Verifique sua conexão e tente de novo.", true);
      }
      phase.value = "ended";
      return;
    }
    if (gen !== openGen) return; // saiu ou abriu outra sala enquanto carregava
    preview.value = pv;
    const nick = getNickname();
    const pw = pending?.code === c ? pending.password : undefined;
    pending = null;
    // Com nickname salvo, tenta entrar direto: num F5 dentro da tolerância o
    // servidor dispensa a senha; se ela for necessária, vem password_required.
    if (!nick) phase.value = "need_nickname";
    else join(nick, pw, factory);
  }

  function join(nickname: string, password?: string, factory: SocketFactory = defaultFactory) {
    setNickname(nickname);
    joinError.value = null;
    phase.value = "joining";
    const prev = socket;
    socket = null;
    prev?.close();
    const s = factory({ code: code.value, nickname: nickname.trim(), password });
    socket = s;
    // Eventos de uma conexão que não é mais a atual são ignorados.
    s.onEnvelope((e) => s === socket && apply(e));
    s.onStatus((st) => {
      if (s === socket) status.value = st;
    });
    s.onEnd((r) => {
      if (s === socket) onEnd(r);
    });
    s.connect();
  }

  function leave() {
    openGen++;
    const s = socket;
    useMediaStore().reset();
    socket = null;
    s?.close();
    lobby.value = null;
    you.value = null;
    members.value = [];
    appOnline.value = false;
    appVersion.value = null;
    appProtocol.value = null;
    pairingCode.value = null;
  }

  const send = (type: string, payload?: unknown) => socket?.send(type, payload);
  const target = (memberId: string) => ({ memberId });

  return {
    code, phase, preview, lobby, you, members, status, end, joinError, appOnline, appVersion, appProtocol, pairingCode,
    me, owner, isOwner, inviteLink, needsPassword,
    apply, open, join, leave, rememberPassword, send,
    kick: (id: string) => send("kick", target(id)),
    ban: (id: string) => send("ban", target(id)),
    transferOwner: (id: string) => send("transfer_owner", target(id)),
    grantShare: (id: string) => send("grant_share", target(id)),
    revokeShare: (id: string) => send("revoke_share", target(id)),
    blockShare: (id: string) => send("block_share", target(id)),
    unblockShare: (id: string) => send("unblock_share", target(id)),
    setSharePolicy: (policy: "everyone" | "permitted") => send("set_share_policy", { policy }),
    setPassword: (password: string | null) => send("set_password", { password }),
  };
});
