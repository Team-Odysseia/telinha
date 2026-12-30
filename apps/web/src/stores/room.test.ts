import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { createPinia, setActivePinia } from "pinia";
import { FakeWebSocket } from "../lib/fakeWebSocket";
import { RoomSocket, type RoomSocketOptions } from "../lib/roomSocket";
import { ApiError } from "../lib/api";
import { useRoomStore } from "./room";

vi.mock("../lib/api", async (orig) => {
  const mod = await orig<typeof import("../lib/api")>();
  return { ...mod, getLobby: vi.fn() };
});
import { getLobby } from "../lib/api";
vi.mock("../lib/sounds", () => ({ playCue: vi.fn() }));
import { playCue } from "../lib/sounds";

const factory = (o: RoomSocketOptions) =>
  new RoomSocket({ ...o, WebSocketImpl: FakeWebSocket as unknown as typeof WebSocket });
const last = () => FakeWebSocket.instances[FakeWebSocket.instances.length - 1]!;

const A = { id: "a", nickname: "ana", isOwner: true, canShare: true, joinedAt: "2026-12-21T10:00:00Z" };
const B = { id: "b", nickname: "bia", isOwner: false, canShare: true, joinedAt: "2026-12-21T10:01:00Z" };
const lobby = { code: "ABCD2345", name: "Sala", hasPassword: false, sharePolicy: "everyone", maxMembers: 15 };

function inRoom(you = "a") {
  const s = useRoomStore();
  s.code = "ABCD2345";
  s.join("ana", undefined, factory);
  last().open();
  last().message("room_state", { lobby, you, members: [B, A] });
  return s;
}

describe("room store", () => {
  beforeEach(() => {
    setActivePinia(createPinia());
    FakeWebSocket.reset();
    localStorage.clear();
    vi.stubEnv("VITE_API_URL", "http://localhost:8080");
  });
  afterEach(() => vi.unstubAllEnvs());

  it("room_state entra na sala, ordena por joinedAt e marca o dono", () => {
    const s = inRoom();
    expect(s.phase).toBe("in_room");
    expect(s.members.map((m) => m.id)).toEqual(["a", "b"]);
    expect(s.isOwner).toBe(true);
    expect(s.inviteLink).toBe(`${location.origin}/l/ABCD2345`);
  });

  it("member_joined faz upsert e member_left remove", () => {
    const s = inRoom();
    const C = { ...B, id: "c", nickname: "cau", joinedAt: "2026-12-21T10:02:00Z" };
    last().message("member_joined", C);
    last().message("member_joined", C);
    expect(s.members).toHaveLength(3);
    last().message("member_updated", { ...C, nickname: "caua" });
    expect(s.members.find((m) => m.id === "c")?.nickname).toBe("caua");
    last().message("member_left", { memberId: "c", reason: "left" });
    expect(s.members.map((m) => m.id)).toEqual(["a", "b"]);
  });

  it("toca aviso quando outra pessoa entra ou sai, não na carga da sala nem para você", () => {
    vi.mocked(playCue).mockClear();
    inRoom();
    expect(playCue).not.toHaveBeenCalled();
    const C = { ...B, id: "c", nickname: "cau", joinedAt: "2026-12-21T10:02:00Z" };
    last().message("member_joined", C);
    expect(playCue).toHaveBeenLastCalledWith("join");
    // Repetido ou atualização: não toca de novo.
    last().message("member_joined", C);
    last().message("member_updated", { ...C, nickname: "caua" });
    expect(playCue).toHaveBeenCalledTimes(1);
    last().message("member_left", { memberId: "c", reason: "left" });
    expect(playCue).toHaveBeenLastCalledWith("leave");
    // Você mesmo (ex.: kick chega como member_left seu) não toca.
    last().message("member_left", { memberId: "a", reason: "kicked" });
    expect(playCue).toHaveBeenCalledTimes(2);
  });

  it("owner_changed move o dono", () => {
    const s = inRoom();
    last().message("owner_changed", { memberId: "b" });
    expect(s.owner?.id).toBe("b");
    expect(s.isOwner).toBe(false);
  });

  it("lobby_updated substitui a sala", () => {
    const s = inRoom();
    last().message("lobby_updated", { ...lobby, hasPassword: true });
    expect(s.lobby?.hasPassword).toBe(true);
  });

  it("open de sala inexistente termina com mensagem", async () => {
    vi.mocked(getLobby).mockRejectedValue(new ApiError("lobby_not_found", 404));
    const s = useRoomStore();
    await s.open("NAOEXIST");
    expect(s.phase).toBe("ended");
    expect(s.end?.title).toBe("Essa sala não existe mais");
  });

  it("F5 em sala com senha tenta entrar sem senha antes de pedir", async () => {
    localStorage.setItem("telinha.nickname", "ana");
    vi.mocked(getLobby).mockResolvedValue({ code: "ABCD2345", name: "Sala", hasPassword: true });
    const s = useRoomStore();
    await s.open("ABCD2345", factory);
    expect(s.phase).toBe("joining");
    last().open();
    expect((last().sent[0] as { payload: object }).payload).not.toHaveProperty("password");
    // Fora da tolerância o servidor pede a senha: aí sim o formulário aparece, sem erro.
    last().message("error", { code: "password_required", message: "Essa sala tem senha." });
    last().serverClose(4001, "password_required");
    expect(s.phase).toBe("need_password");
    expect(s.joinError).toBeNull();
  });

  it("quem criou a sala com senha entra direto, sem redigitar", async () => {
    localStorage.setItem("telinha.nickname", "ana");
    vi.mocked(getLobby).mockResolvedValue({ code: "ABCD2345", name: "Sala", hasPassword: true });
    const s = useRoomStore();
    s.rememberPassword("ABCD2345", "segredo");
    await s.open("ABCD2345", factory);
    expect(s.phase).toBe("joining");
    last().open();
    expect(last().sent[0]).toMatchObject({ type: "join", payload: { password: "segredo" } });
  });

  it("sair enquanto a sala carrega não deixa conexão fantasma", async () => {
    localStorage.setItem("telinha.nickname", "ana");
    let resolve!: (v: { code: string; name: string; hasPassword: boolean }) => void;
    vi.mocked(getLobby).mockReturnValue(new Promise((r) => (resolve = r)));
    const s = useRoomStore();
    const p = s.open("ABCD2345", factory);
    s.leave();
    resolve({ code: "ABCD2345", name: "Sala", hasPassword: false });
    await p;
    expect(FakeWebSocket.instances).toHaveLength(0);
  });

  it("dois open() sobrepostos abrem uma conexão só", async () => {
    localStorage.setItem("telinha.nickname", "ana");
    const resolvers: ((v: { code: string; name: string; hasPassword: boolean }) => void)[] = [];
    vi.mocked(getLobby).mockImplementation(() => new Promise((r) => resolvers.push(r)));
    const s = useRoomStore();
    const p1 = s.open("ABCD2345", factory);
    const p2 = s.open("ABCD2345", factory);
    resolvers[1]!({ code: "ABCD2345", name: "Nova", hasPassword: false });
    resolvers[0]!({ code: "ABCD2345", name: "Velha", hasPassword: false });
    await Promise.all([p1, p2]);
    expect(FakeWebSocket.instances).toHaveLength(1);
    expect(s.preview?.name).toBe("Nova");
  });

  it("eventos de uma conexão antiga não afetam a atual", async () => {
    const s = useRoomStore();
    s.code = "ABCD2345";
    s.join("ana", undefined, factory);
    const old = last();
    s.join("ana", undefined, factory);
    expect(old.readyState).toBe(3); // a antiga foi fechada
    last().open();
    last().message("room_state", { lobby, you: "a", members: [A] });
    old.message("removed", { reason: "replaced" });
    old.serverClose(4002, "replaced");
    expect(s.phase).toBe("in_room");
  });

  it("falha de conexão antes de entrar termina com aviso", () => {
    const s = useRoomStore();
    s.code = "ABCD2345";
    s.join("ana", undefined, factory);
    vi.useFakeTimers();
    for (let i = 0; i < 6; i++) {
      last().serverClose(1006);
      vi.advanceTimersByTime(20_000);
    }
    vi.useRealTimers();
    expect(s.phase).toBe("ended");
    expect(s.end).toMatchObject({ title: "Não foi possível conectar à sala", canRetry: true });
  });

  it("open sem nickname pede o nickname", async () => {
    vi.mocked(getLobby).mockResolvedValue({ code: "ABCD2345", name: "Sala", hasPassword: false });
    const s = useRoomStore();
    await s.open("ABCD2345");
    expect(s.phase).toBe("need_nickname");
  });

  it("senha errada volta para need_password com erro", () => {
    const s = useRoomStore();
    s.code = "ABCD2345";
    s.join("ana", "errada", factory);
    last().open();
    last().message("error", { code: "wrong_password", message: "Senha incorreta." });
    last().serverClose(4001, "wrong_password");
    expect(s.phase).toBe("need_password");
    expect(s.joinError).toBe("Senha incorreta.");
  });

  it("rate_limited mostra a espera", () => {
    const s = useRoomStore();
    s.code = "ABCD2345";
    s.join("ana", "x", factory);
    last().open();
    last().message("error", { code: "rate_limited", message: "..." });
    last().serverClose(4001, "rate_limited");
    expect(s.phase).toBe("need_password");
    expect(s.joinError).toBe("Muitas tentativas, espere alguns minutos");
  });

  it("aba substituída termina sem permitir tentar de novo", () => {
    const s = inRoom();
    last().message("removed", { reason: "replaced" });
    last().serverClose(4002, "replaced");
    expect(s.phase).toBe("ended");
    expect(s.end).toMatchObject({ title: "Você abriu esta sala em outra aba", canRetry: false });
  });

  it("expulso pode tentar de novo", () => {
    const s = inRoom();
    last().message("removed", { reason: "kicked" });
    last().serverClose(4002, "kicked");
    expect(s.end).toMatchObject({ title: "Você foi expulso da sala", canRetry: true });
  });

  it("app_status guarda a versão e o protocolo do app; offline limpa", () => {
    const s = inRoom();
    last().message("app_status", { online: true, version: "0.1.12", protocol: 2 });
    expect(s.appOnline).toBe(true);
    expect(s.appVersion).toBe("0.1.12");
    expect(s.appProtocol).toBe(2);
    last().message("app_status", { online: false });
    expect(s.appOnline).toBe(false);
    expect(s.appVersion).toBeNull();
    expect(s.appProtocol).toBeNull();
  });

  it("setPassword(null) envia o campo password explícito", () => {
    const s = inRoom();
    s.setPassword(null);
    expect(JSON.stringify(last().sent.at(-1))).toBe('{"type":"set_password","payload":{"password":null}}');
    s.kick("b");
    expect(last().sent.at(-1)).toEqual({ type: "kick", payload: { memberId: "b" } });
  });
});
