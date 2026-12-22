import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { createPinia, setActivePinia } from "pinia";
import { FakeWebSocket } from "../lib/fakeWebSocket";
import { FakeRTCPeerConnection } from "../lib/fakeRtc";
import { setPeerConnectionFactory } from "../lib/rtc";
import { RoomSocket, type RoomSocketOptions } from "../lib/roomSocket";
import { useRoomStore } from "./room";
import { useMediaStore } from "./media";
import { useToast } from "../lib/toast";

const factory = (o: RoomSocketOptions) =>
  new RoomSocket({ ...o, WebSocketImpl: FakeWebSocket as unknown as typeof WebSocket });
const ws = () => FakeWebSocket.instances[FakeWebSocket.instances.length - 1]!;
const pcs = () => FakeRTCPeerConnection.instances;

const A = { id: "a", nickname: "ana", isOwner: true, canShare: true, joinedAt: "2026-12-21T10:00:00Z" };
const B = { id: "b", nickname: "bia", isOwner: false, canShare: true, joinedAt: "2026-12-21T10:01:00Z" };
const C = { id: "c", nickname: "cau", isOwner: false, canShare: true, joinedAt: "2026-12-21T10:02:00Z" };
const lobby = { code: "ABCD2345", name: "Sala", hasPassword: false, sharePolicy: "everyone", maxMembers: 15 };
const s1 = { id: "s1", memberId: "b", hasAudio: true, viewers: 0, startedAt: "2026-12-21T10:05:00Z" };
const s2 = { id: "s2", memberId: "c", hasAudio: false, viewers: 0, startedAt: "2026-12-21T10:06:00Z" };

type Sent = { type: string; payload?: Record<string, unknown> };
const sent = () => ws().sent as Sent[];
const sentOf = (type: string) => sent().filter((m) => m.type === type);

function inRoom(streams = [s1, s2]) {
  const room = useRoomStore();
  room.code = "ABCD2345";
  room.join("ana", undefined, factory);
  ws().open();
  ws().message("room_state", { lobby, you: "a", members: [A, B, C], streams });
  ws().message("ice_servers", { iceServers: [{ urls: ["stun:x"] }] });
  return { room, media: useMediaStore() };
}

async function goLive(id: string) {
  const media = useMediaStore();
  ws().message("watch_offer", { streamId: id, offer: "SFU-OFFER-" + id });
  await vi.waitFor(() => expect(sentOf("watch_answer").some((m) => m.payload?.streamId === id)).toBe(true));
  ws().message("watch_ready", { streamId: id });
  expect(media.watching[id]?.phase).toBe("live");
}

describe("media store", () => {
  beforeEach(() => {
    setActivePinia(createPinia());
    FakeWebSocket.reset();
    FakeRTCPeerConnection.reset();
    setPeerConnectionFactory((c) => new FakeRTCPeerConnection(c) as unknown as RTCPeerConnection);
    localStorage.clear();
    vi.stubEnv("VITE_API_URL", "http://localhost:8080");
    useToast().toasts.value = [];
  });
  afterEach(() => vi.unstubAllEnvs());

  it("room_state traz as transmissões e pede os servidores ICE", () => {
    const { media } = inRoom();
    expect(Object.keys(media.streams).sort()).toEqual(["s1", "s2"]);
    expect(sentOf("ice_request")).toHaveLength(1);
  });

  it("assistir: watch → oferta → resposta → ao vivo", async () => {
    const { media } = inRoom();
    media.watch("s1");
    expect(sentOf("watch")).toEqual([{ type: "watch", payload: { streamId: "s1", layer: "high" } }]);
    expect(media.watching.s1?.phase).toBe("connecting");
    ws().message("watch_offer", { streamId: "s1", offer: "SFU-OFFER" });
    await vi.waitFor(() => expect(sentOf("watch_answer")).toHaveLength(1));
    const pc = pcs()[0]!;
    expect(pc.config.iceServers).toEqual([{ urls: ["stun:x"] }]);
    expect(pc.calls.find((c) => c.method === "setRemoteDescription")?.arg).toEqual({ type: "offer", sdp: "SFU-OFFER" });
    expect(sentOf("watch_answer")[0]!.payload).toEqual({ streamId: "s1", answer: "LOCAL-ANSWER" });
    ws().message("watch_ready", { streamId: "s1" });
    expect(media.watching.s1?.phase).toBe("live");
  });

  it("não assiste à própria transmissão", () => {
    const { media } = inRoom([{ ...s1, memberId: "a" }]);
    media.watch("s1");
    expect(sentOf("watch")).toHaveLength(0);
  });

  it("assistir a uma segunda baixa as duas para 360p", async () => {
    const { media } = inRoom();
    media.watch("s1");
    await goLive("s1");
    media.watch("s2");
    expect(sentOf("set_layer")).toEqual([{ type: "set_layer", payload: { streamId: "s1", layer: "low" } }]);
    expect(sentOf("watch")[1]!.payload).toEqual({ streamId: "s2", layer: "low" });
    expect(media.watching.s1?.layer).toBe("low");
  });

  it("quando uma da grade acaba, a outra volta para 720p", async () => {
    const { media } = inRoom();
    media.watch("s1");
    await goLive("s1");
    media.watch("s2");
    await goLive("s2");
    ws().message("watch_ended", { streamId: "s2", reason: "stopped" });
    expect(media.watching.s2).toBeUndefined();
    expect(sentOf("set_layer").at(-1)).toEqual({ type: "set_layer", payload: { streamId: "s1", layer: "high" } });
  });

  it("forçar 360p continua valendo quando a grade diminui", async () => {
    const { media } = inRoom();
    media.watch("s1");
    await goLive("s1");
    media.setForcedLow("s1", true);
    expect(sentOf("set_layer").at(-1)?.payload).toEqual({ streamId: "s1", layer: "low" });
    media.watch("s2");
    await goLive("s2");
    ws().message("watch_ended", { streamId: "s2", reason: "stopped" });
    expect(media.watching.s1?.layer).toBe("low");
    expect(sentOf("set_layer").filter((m) => m.payload?.layer === "high")).toHaveLength(0);
  });

  it("stream_ended remove a transmissão, fecha a conexão e avisa", async () => {
    const { media } = inRoom();
    media.watch("s1");
    await goLive("s1");
    ws().message("stream_ended", { streamId: "s1", reason: "stopped" });
    ws().message("watch_ended", { streamId: "s1", reason: "stopped" });
    expect(media.streams.s1).toBeUndefined();
    expect(media.watching.s1).toBeUndefined();
    expect(pcs()[0]!.closed).toBe(true);
    expect(useToast().toasts.value.filter((t) => t.text === "A transmissão terminou")).toHaveLength(1);
  });

  it("erro com ref desfaz a assinatura e mostra o motivo", async () => {
    const { media } = inRoom();
    media.watch("s1");
    ws().message("error", { code: "media_unavailable", message: "Indisponível.", ref: "s1" });
    expect(media.watching.s1).toBeUndefined();
    expect(useToast().toasts.value.map((t) => t.text)).toContain("Indisponível.");
  });

  it("stream_viewers e stream_started atualizam a lista", () => {
    const { media } = inRoom([]);
    ws().message("stream_started", s1);
    ws().message("stream_viewers", { streamId: "s1", viewers: 3 });
    expect(media.streams.s1?.viewers).toBe(3);
    expect(media.streamOf("b")?.id).toBe("s1");
  });

  it("unwatch avisa o servidor e fecha a conexão", async () => {
    const { media } = inRoom();
    media.watch("s1");
    await goLive("s1");
    media.unwatch("s1");
    expect(sentOf("unwatch")).toEqual([{ type: "unwatch", payload: { streamId: "s1" } }]);
    expect(pcs()[0]!.closed).toBe(true);
    expect(media.watching.s1).toBeUndefined();
  });

  it("sair da sala fecha todas as conexões", async () => {
    const { room, media } = inRoom();
    media.watch("s1");
    await goLive("s1");
    room.leave();
    expect(pcs()[0]!.closed).toBe(true);
    expect(media.watching).toEqual({});
    expect(media.streams).toEqual({});
  });

  it("publicar: oferta com simulcast, resposta e pronto ao conectar", async () => {
    const { media } = inRoom([]);
    const video = { kind: "video", contentHint: "", addEventListener() {}, stop() {} };
    const audio = { kind: "audio", addEventListener() {}, stop() {} };
    const stream = { getVideoTracks: () => [video], getAudioTracks: () => [audio], getTracks: () => [video, audio] };
    const p = media.startPublishing(stream as unknown as MediaStream);
    await vi.waitFor(() => expect(sentOf("stream_start")).toHaveLength(1));
    const pc = pcs()[0]!;
    const vt = pc.transceivers[0]!;
    expect(vt.init?.direction).toBe("sendonly");
    expect(vt.init?.sendEncodings?.map((e) => e.rid)).toEqual(["a", "b"]);
    expect(video.contentHint).toBe("motion");
    expect(sentOf("stream_start")[0]!.payload).toEqual({ offer: "LOCAL-OFFER", videoMid: "0", audioMid: "1" });
    ws().message("stream_answer", { answer: "SFU-ANSWER" });
    await vi.waitFor(() =>
      expect(pc.calls.find((c) => c.method === "setRemoteDescription")?.arg).toEqual({ type: "answer", sdp: "SFU-ANSWER" }),
    );
    pc.connect();
    await p;
    await vi.waitFor(() => expect(sentOf("stream_ready")).toHaveLength(1));
    expect(media.publishing).toBe("live");
  });

  it("dono encerra minha transmissão: para e avisa", async () => {
    const { media } = inRoom([]);
    const video = { kind: "video", contentHint: "", addEventListener() {}, stop: vi.fn() };
    const stream = { getVideoTracks: () => [video], getAudioTracks: () => [], getTracks: () => [video] };
    const p = media.startPublishing(stream as unknown as MediaStream);
    await vi.waitFor(() => expect(sentOf("stream_start")).toHaveLength(1));
    ws().message("stream_answer", { answer: "SFU-ANSWER" });
    await vi.waitFor(() => expect(pcs()[0]!.remoteDescription).not.toBeNull());
    pcs()[0]!.connect();
    await p;
    ws().message("stream_started", { ...s1, id: "mine", memberId: "a" });
    ws().message("stream_ended", { streamId: "mine", reason: "ended_by_owner" });
    expect(media.publishing).toBe("idle");
    expect(pcs()[0]!.closed).toBe(true);
    expect(video.stop).toHaveBeenCalled();
    expect(useToast().toasts.value.map((t) => t.text)).toContain("O dono encerrou sua transmissão");
  });
});
