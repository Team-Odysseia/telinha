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

  it("open de sala com senha pede a senha", async () => {
    localStorage.setItem("telinha.nickname", "ana");
    vi.mocked(getLobby).mockResolvedValue({ code: "ABCD2345", name: "Sala", hasPassword: true });
    const s = useRoomStore();
    await s.open("ABCD2345");
    expect(s.phase).toBe("need_password");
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

  it("setPassword(null) envia o campo password explícito", () => {
    const s = inRoom();
    s.setPassword(null);
    expect(JSON.stringify(last().sent.at(-1))).toBe('{"type":"set_password","payload":{"password":null}}');
    s.kick("b");
    expect(last().sent.at(-1)).toEqual({ type: "kick", payload: { memberId: "b" } });
  });
});
