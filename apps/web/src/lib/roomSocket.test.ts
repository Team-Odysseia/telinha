import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { FakeWebSocket } from "./fakeWebSocket";
import { RoomSocket, type EndReason, type SocketStatus } from "./roomSocket";

const roomState = { lobby: { code: "ABCD2345", name: "S", hasPassword: false, sharePolicy: "everyone", maxMembers: 15 }, you: "x", members: [] };

function make(password?: string) {
  const ends: EndReason[] = [];
  const statuses: SocketStatus[] = [];
  const s = new RoomSocket({
    code: "ABCD2345",
    nickname: "ana",
    password,
    WebSocketImpl: FakeWebSocket as unknown as typeof WebSocket,
  });
  s.onEnd((r) => ends.push(r));
  s.onStatus((st) => statuses.push(st));
  s.connect();
  return { s, ends, statuses };
}

const last = () => FakeWebSocket.instances[FakeWebSocket.instances.length - 1]!;

describe("RoomSocket", () => {
  beforeEach(() => {
    vi.useFakeTimers();
    FakeWebSocket.reset();
    localStorage.clear();
    vi.stubEnv("VITE_API_URL", "http://localhost:8080");
  });
  afterEach(() => {
    vi.useRealTimers();
    vi.unstubAllEnvs();
  });

  it("envia join ao abrir", () => {
    make("segredo");
    last().open();
    expect(last().url).toBe("ws://localhost:8080/ws");
    expect(last().sent[0]).toMatchObject({
      type: "join",
      payload: { lobbyCode: "ABCD2345", nickname: "ana", password: "segredo" },
    });
    expect((last().sent[0] as { payload: { deviceToken: string } }).payload.deviceToken).toHaveLength(43);
  });

  it("falha de entrada não reconecta", () => {
    const { ends } = make();
    last().open();
    last().message("error", { code: "wrong_password", message: "Senha incorreta." });
    last().serverClose(4001, "wrong_password");
    expect(ends).toEqual([{ kind: "join_failed", error: { code: "wrong_password", message: "Senha incorreta." } }]);
    vi.advanceTimersByTime(30_000);
    expect(FakeWebSocket.instances).toHaveLength(1);
  });

  it("aba substituída não reconecta", () => {
    const { ends } = make();
    last().open();
    last().message("room_state", roomState);
    last().message("removed", { reason: "replaced" });
    last().serverClose(4002, "replaced");
    expect(ends).toEqual([{ kind: "removed", reason: "replaced" }]);
    vi.advanceTimersByTime(30_000);
    expect(FakeWebSocket.instances).toHaveLength(1);
  });

  it("queda anormal reconecta sem reenviar a senha", () => {
    const { statuses } = make("segredo");
    last().open();
    last().message("room_state", roomState);
    last().serverClose(1006);
    expect(statuses.at(-1)).toBe("reconnecting");
    vi.advanceTimersByTime(999);
    expect(FakeWebSocket.instances).toHaveLength(1);
    vi.advanceTimersByTime(1);
    expect(FakeWebSocket.instances).toHaveLength(2);
    last().open();
    const join = last().sent[0] as { payload: Record<string, unknown> };
    expect(join.payload).not.toHaveProperty("password");
  });

  it("backoff cresce entre falhas antes do room_state", () => {
    make();
    last().serverClose(1006);
    vi.advanceTimersByTime(1000);
    expect(FakeWebSocket.instances).toHaveLength(2);
    last().serverClose(1006);
    vi.advanceTimersByTime(1999);
    expect(FakeWebSocket.instances).toHaveLength(2);
    vi.advanceTimersByTime(1);
    expect(FakeWebSocket.instances).toHaveLength(3);
    last().serverClose(1006);
    vi.advanceTimersByTime(3999);
    expect(FakeWebSocket.instances).toHaveLength(3);
    vi.advanceTimersByTime(1);
    expect(FakeWebSocket.instances).toHaveLength(4);
  });

  it("close() do usuário encerra sem reconectar", () => {
    const { s, ends } = make();
    last().open();
    s.close();
    expect(ends).toEqual([{ kind: "closed_by_user" }]);
    vi.advanceTimersByTime(30_000);
    expect(FakeWebSocket.instances).toHaveLength(1);
  });

  it("repassa envelopes", () => {
    const got: string[] = [];
    const { s } = make();
    s.onEnvelope((e) => got.push(e.type));
    last().open();
    last().message("room_state", roomState);
    last().message("member_joined", {});
    expect(got).toEqual(["room_state", "member_joined"]);
  });

  it("desiste depois de várias falhas antes de entrar", () => {
    const { ends } = make();
    for (let i = 0; i < 5; i++) {
      last().serverClose(1006);
      vi.advanceTimersByTime(20_000);
    }
    expect(ends).toEqual([{ kind: "join_failed", error: { code: "network", message: "" } }]);
    const n = FakeWebSocket.instances.length;
    vi.advanceTimersByTime(60_000);
    expect(FakeWebSocket.instances).toHaveLength(n);
  });

  it("erro de entrada numa reconexão chega com a mensagem do servidor", () => {
    const { ends } = make();
    last().open();
    last().message("room_state", roomState);
    last().serverClose(1006);
    vi.advanceTimersByTime(1000);
    last().open();
    last().message("error", { code: "password_required", message: "Essa sala tem senha." });
    last().serverClose(4001, "password_required");
    expect(ends).toEqual([{ kind: "join_failed", error: { code: "password_required", message: "Essa sala tem senha." } }]);
  });
});
