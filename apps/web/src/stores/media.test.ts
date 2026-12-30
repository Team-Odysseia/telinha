import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { createPinia, setActivePinia } from "pinia";
import { FakeWebSocket } from "../lib/fakeWebSocket";
import { FakeRTCPeerConnection } from "../lib/fakeRtc";
import { setPeerConnectionFactory } from "../lib/rtc";
import { RoomSocket, type RoomSocketOptions } from "../lib/roomSocket";
import { useRoomStore } from "./room";
import { useMediaStore } from "./media";
import { useToast } from "../lib/toast";
import { setFrameGrabberFactory, type FrameGrabber } from "../lib/preview";
import { PreviewMaxBytes } from "@telinha/protocol";
vi.mock("../lib/sounds", () => ({ playCue: vi.fn() }));
import { playCue } from "../lib/sounds";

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
    setFrameGrabberFactory(() => ({ grab: () => null, close() {} }));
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

  it("toca aviso quando alguém começa ou para de transmitir, e quando o vídeo abre", async () => {
    const { media } = inRoom([]);
    vi.mocked(playCue).mockClear();
    ws().message("stream_started", s1);
    expect(playCue).toHaveBeenLastCalledWith("streamStart");
    media.watch("s1");
    await goLive("s1");
    expect(playCue).toHaveBeenLastCalledWith("watch");
    // Um watch_ready repetido não toca de novo.
    ws().message("watch_ready", { streamId: "s1" });
    expect(vi.mocked(playCue).mock.calls.filter(([c]) => c === "watch")).toHaveLength(1);
    ws().message("stream_ended", { streamId: "s1", reason: "stopped" });
    expect(playCue).toHaveBeenLastCalledWith("streamStop");
    // A própria transmissão (pelo app, que já toca o aviso): o site não repete.
    vi.mocked(playCue).mockClear();
    ws().message("stream_started", { ...s1, id: "mine", memberId: "a" });
    ws().message("stream_ended", { streamId: "mine", reason: "stopped" });
    expect(playCue).not.toHaveBeenCalled();
    // Fim de uma transmissão que não está na lista: sem aviso.
    ws().message("stream_ended", { streamId: "zz", reason: "stopped" });
    expect(playCue).not.toHaveBeenCalled();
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
    // As duas camadas entram ativas na oferta: com o b inativo o navegador o marca
    // como pausado (~b) no SDP e a Cloudflare nunca o encaminha depois de ligado.
    expect(vt.init?.sendEncodings?.map((e) => e.active ?? true)).toEqual([true, true]);
    expect(video.contentHint).toBe("motion");
    expect(sentOf("stream_start")[0]!.payload).toEqual({ offer: "LOCAL-OFFER", videoMid: "0", audioMid: "1", lowOnDemand: true });
    ws().message("stream_answer", { answer: "SFU-ANSWER" });
    await vi.waitFor(() =>
      expect(pc.calls.find((c) => c.method === "setRemoteDescription")?.arg).toEqual({ type: "answer", sdp: "SFU-ANSWER" }),
    );
    pc.connect();
    await p;
    await vi.waitFor(() => expect(sentOf("stream_ready")).toHaveLength(1));
    expect(media.publishing).toBe("live");
    // Depois da resposta o 360p é desligado até o servidor pedir (low_layer).
    expect(vt.sender.encodings.map((e) => [e.rid, e.active ?? true])).toEqual([["a", true], ["b", false]]);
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

  describe("correções da revisão", () => {
    function liveStream() {
      const video = { kind: "video", contentHint: "", addEventListener() {}, stop: vi.fn() };
      return { video, stream: { getVideoTracks: () => [video], getAudioTracks: () => [], getTracks: () => [video] } };
    }

    it("reconexão: refaz as assinaturas e avisa que a transmissão própria caiu", async () => {
      const { media } = inRoom();
      media.watch("s1");
      await goLive("s1");
      const { stream } = liveStream();
      const p = media.startPublishing(stream as unknown as MediaStream);
      await vi.waitFor(() => expect(sentOf("stream_start")).toHaveLength(1));
      ws().message("stream_answer", { answer: "SFU-ANSWER" });
      await vi.waitFor(() => expect(pcs()[1]!.remoteDescription).not.toBeNull());
      pcs()[1]!.connect();
      await p;
      expect(media.publishing).toBe("live");

      vi.useFakeTimers();
      try {
        ws().serverClose(1006);
        vi.advanceTimersByTime(1000);
      } finally {
        vi.useRealTimers();
      }
      ws().open();
      ws().message("room_state", { lobby, you: "a", members: [A, B, C], streams: [s1] });

      expect(pcs()[0]!.closed).toBe(true);
      expect(pcs()[1]!.closed).toBe(true);
      expect(media.publishing).toBe("idle");
      expect(sentOf("watch")).toEqual([{ type: "watch", payload: { streamId: "s1", layer: "high" } }]);
      expect(media.watching.s1?.phase).toBe("connecting");
      expect(useToast().toasts.value.map((t) => t.text)).toContain("Sua transmissão caiu junto com a conexão. Comece de novo.");
    });

    it("falha ao obter os servidores ICE libera quem espera e pede de novo depois", async () => {
      const room = useRoomStore();
      room.code = "ABCD2345";
      room.join("ana", undefined, factory);
      ws().open();
      ws().message("room_state", { lobby, you: "a", members: [A, B, C], streams: [s1] });
      const media = useMediaStore();
      media.watch("s1");
      ws().message("watch_offer", { streamId: "s1", offer: "X" });
      ws().message("error", { code: "media_unavailable", message: "Indisponível agora.", ref: "ice" });
      await vi.waitFor(() => expect(media.watching.s1).toBeUndefined());
      expect(sentOf("unwatch")).toEqual([{ type: "unwatch", payload: { streamId: "s1" } }]);
      expect(useToast().toasts.value.filter((t) => t.text === "Indisponível agora.")).toHaveLength(1);
      expect(sentOf("ice_request")).toHaveLength(1);
      media.watch("s1");
      expect(sentOf("ice_request")).toHaveLength(2);
    });

    it("erro de uma assinatura ativa avisa o servidor (unwatch)", async () => {
      const { media } = inRoom();
      media.watch("s1");
      await goLive("s1");
      ws().message("error", { code: "media_unavailable", message: "x", ref: "s1" });
      expect(sentOf("unwatch")).toEqual([{ type: "unwatch", payload: { streamId: "s1" } }]);
      expect(media.watching.s1).toBeUndefined();
    });

    it("conexão ruim baixa para 360p e volta para 720p depois de 60 s estáveis", async () => {
      vi.useFakeTimers();
      try {
        const { media } = inRoom();
        media.watch("s1");
        ws().message("watch_offer", { streamId: "s1", offer: "O" });
        await vi.advanceTimersByTimeAsync(10);
        ws().message("watch_ready", { streamId: "s1" });
        const pc = pcs()[0]!;
        const stat = (lost: number, recv: number) => [{ type: "inbound-rtp", kind: "video", packetsLost: lost, packetsReceived: recv, freezeCount: 0 }];
        pc.stats = stat(0, 0);
        await vi.advanceTimersByTimeAsync(2000);
        pc.stats = stat(50, 50);
        await vi.advanceTimersByTimeAsync(2000);
        expect(sentOf("set_layer").at(-1)?.payload).toEqual({ streamId: "s1", layer: "low" });
        let recv = 50;
        for (let i = 0; i < 32; i++) {
          pc.stats = stat(50, (recv += 1000));
          await vi.advanceTimersByTimeAsync(2000);
        }
        expect(sentOf("set_layer").at(-1)?.payload).toEqual({ streamId: "s1", layer: "high" });
        expect(media.watching.s1?.layer).toBe("high");
      } finally {
        vi.useRealTimers();
      }
    });

    it("conexão de vídeo que falha para de assistir e avisa", async () => {
      const { media } = inRoom();
      media.watch("s1");
      await goLive("s1");
      pcs()[0]!.fail();
      expect(media.watching.s1).toBeUndefined();
      expect(sentOf("unwatch")).toHaveLength(1);
      expect(useToast().toasts.value.map((t) => t.text)).toContain("A conexão com a transmissão caiu");
    });

    it("cancelar enquanto conecta não ressuscita a transmissão", async () => {
      const room = useRoomStore();
      room.code = "ABCD2345";
      room.join("ana", undefined, factory);
      ws().open();
      ws().message("room_state", { lobby, you: "a", members: [A, B, C], streams: [] });
      const media = useMediaStore();
      const { stream, video } = liveStream();
      const p = media.startPublishing(stream as unknown as MediaStream);
      media.stopPublishing();
      ws().message("ice_servers", { iceServers: [{ urls: ["stun:x"] }] });
      await p;
      expect(sentOf("stream_start")).toHaveLength(0);
      expect(media.publishing).toBe("idle");
      expect(video.stop).toHaveBeenCalled();
    });
  });

  describe("orçamento e ociosidade", () => {
    it("manda usage_report a cada 30 s com o total recebido", async () => {
      vi.useFakeTimers();
      try {
        const { media } = inRoom();
        media.watch("s1");
        ws().message("watch_offer", { streamId: "s1", offer: "O" });
        await vi.advanceTimersByTimeAsync(10);
        ws().message("watch_ready", { streamId: "s1" });
        pcs()[0]!.stats = [
          { type: "inbound-rtp", kind: "video", bytesReceived: 1000, packetsLost: 0, packetsReceived: 10, freezeCount: 0 },
          { type: "inbound-rtp", kind: "audio", bytesReceived: 200 },
        ];
        await vi.advanceTimersByTimeAsync(29_000);
        expect(sentOf("usage_report")).toHaveLength(0);
        await vi.advanceTimersByTimeAsync(1_000);
        expect(sentOf("usage_report")).toEqual([{ type: "usage_report", payload: { streamId: "s1", bytes: 1200 } }]);
      } finally {
        vi.useRealTimers();
      }
    });

    async function publishing() {
      const { media } = inRoom([]);
      const video = { kind: "video", contentHint: "", addEventListener() {}, stop: vi.fn() };
      const stream = { getVideoTracks: () => [video], getAudioTracks: () => [], getTracks: () => [video] };
      const p = media.startPublishing(stream as unknown as MediaStream);
      await vi.waitFor(() => expect(sentOf("stream_start")).toHaveLength(1));
      ws().message("stream_answer", { answer: "A" });
      await vi.waitFor(() => expect(pcs()[0]!.remoteDescription).not.toBeNull());
      pcs()[0]!.connect();
      await p;
      ws().message("stream_started", { ...s1, id: "mine", memberId: "a" });
      return media;
    }

    it("aviso de ociosidade e fim por ociosidade", async () => {
      const media = await publishing();
      ws().message("stream_idle_warning", { streamId: "mine", secondsLeft: 60 });
      expect(useToast().toasts.value.map((t) => t.text)).toContain("Ninguém está assistindo: sua transmissão para em 1 minuto.");
      ws().message("stream_ended", { streamId: "mine", reason: "idle" });
      expect(media.publishing).toBe("idle");
      expect(useToast().toasts.value.map((t) => t.text)).toContain("Sua transmissão parou porque ninguém estava assistindo");
    });

    it("cota acabou avisa quem transmite e quem assiste", async () => {
      const media = await publishing();
      ws().message("stream_ended", { streamId: "mine", reason: "budget_locked" });
      expect(media.publishing).toBe("idle");
      const quota = "A cota de transmissão do mês acabou. Volta no dia 1.";
      expect(useToast().toasts.value.filter((t) => t.text === quota)).toHaveLength(1);

      useToast().toasts.value = [];
      ws().message("stream_started", s1);
      media.watch("s1");
      await goLive("s1");
      ws().message("stream_ended", { streamId: "s1", reason: "budget_locked" });
      ws().message("watch_ended", { streamId: "s1", reason: "budget_locked" });
      expect(useToast().toasts.value.map((t) => t.text)).toEqual([quota]);
    });
  });
  describe("prévia e 360p sob demanda", () => {
    const JPEG = "data:image/jpeg;base64,AAAA";

    it("stream_preview guarda a prévia; stream_ended e room_state limpam", () => {
      const { media } = inRoom();
      ws().message("stream_preview", { streamId: "s1", image: JPEG });
      ws().message("stream_preview", { streamId: "s2", image: JPEG + "B" });
      expect(media.previews).toEqual({ s1: JPEG, s2: JPEG + "B" });
      ws().message("stream_ended", { streamId: "s1", reason: "stopped" });
      expect(media.previews).toEqual({ s2: JPEG + "B" });
      ws().message("room_state", { lobby, you: "a", members: [A, B, C], streams: [s2] });
      expect(media.previews).toEqual({});
    });

    it("prévia chegando logo depois do room_state fica guardada", () => {
      const { media } = inRoom([s1]);
      ws().message("stream_preview", { streamId: "s1", image: JPEG });
      expect(media.previews.s1).toBe(JPEG);
    });

    it("ignora prévia de transmissão desconhecida ou que não é JPEG", () => {
      const { media } = inRoom();
      ws().message("stream_preview", { streamId: "zz", image: JPEG });
      ws().message("stream_preview", { streamId: "s1", image: "javascript:alert(1)" });
      ws().message("stream_preview", { streamId: "s2", image: "data:image/svg+xml;base64,AAAA" });
      expect(media.previews).toEqual({});
    });

    function fakeGrabber(images: (string | null)[]) {
      const g = { quality: [] as number[], closed: false, grab: (q: number) => (g.quality.push(q), images.shift() ?? null), close: () => (g.closed = true) };
      setFrameGrabberFactory(() => g as FrameGrabber);
      return g;
    }

    async function publishLive() {
      const { media } = inRoom([]);
      const video = { kind: "video", contentHint: "", addEventListener() {}, stop: vi.fn() };
      const stream = { getVideoTracks: () => [video], getAudioTracks: () => [], getTracks: () => [video] };
      const p = media.startPublishing(stream as unknown as MediaStream);
      await vi.waitFor(() => expect(sentOf("stream_start")).toHaveLength(1));
      ws().message("stream_answer", { answer: "A" });
      await vi.waitFor(() => expect(pcs()[0]!.remoteDescription).not.toBeNull());
      pcs()[0]!.connect();
      await p;
      ws().message("stream_started", { ...s1, id: "mine", memberId: "a" });
      return media;
    }

    it("low_layer liga e desliga a camada b e confirma depois de aplicar", async () => {
      await publishLive();
      const sender = pcs()[0]!.transceivers[0]!.sender;
      ws().message("low_layer", { enabled: true });
      await vi.waitFor(() => expect(sentOf("low_layer_ack")).toEqual([{ type: "low_layer_ack", payload: { enabled: true } }]));
      expect(sender.encodings.map((e) => [e.rid, e.active ?? true])).toEqual([["a", true], ["b", true]]);
      ws().message("low_layer", { enabled: false });
      await vi.waitFor(() => expect(sentOf("low_layer_ack")).toHaveLength(2));
      expect(sentOf("low_layer_ack")[1]!.payload).toEqual({ enabled: false });
      expect(sender.encodings.find((e) => e.rid === "b")?.active).toBe(false);
    });

    it("low_layer sem transmissão é ignorado", async () => {
      inRoom([]);
      ws().message("low_layer", { enabled: true });
      await new Promise((r) => setTimeout(r, 10));
      expect(sentOf("low_layer_ack")).toHaveLength(0);
    });

    it("ao vivo, manda a primeira prévia logo e depois a cada 60 s; para junto com a transmissão", async () => {
      const g = fakeGrabber([null, JPEG, JPEG + "2", JPEG + "3"]);
      vi.useFakeTimers({ toFake: ["setInterval", "clearInterval"] });
      try {
        const media = await publishLive();
        await vi.advanceTimersByTimeAsync(3000); // sem quadro ainda: tenta de novo em 3 s
        expect(sentOf("stream_preview_send")).toHaveLength(0);
        await vi.advanceTimersByTimeAsync(3000);
        expect(sentOf("stream_preview_send")).toEqual([{ type: "stream_preview_send", payload: { image: JPEG } }]);
        expect(g.quality.at(-1)).toBe(0.6);
        await vi.advanceTimersByTimeAsync(57_000);
        expect(sentOf("stream_preview_send")).toHaveLength(1);
        await vi.advanceTimersByTimeAsync(3000);
        expect(sentOf("stream_preview_send")).toHaveLength(2);
        media.stopPublishing();
        expect(g.closed).toBe(true);
        await vi.advanceTimersByTimeAsync(120_000);
        expect(sentOf("stream_preview_send")).toHaveLength(2);
      } finally {
        vi.useRealTimers();
      }
    });

    it("prévia grande demais tenta com qualidade menor e desiste se não couber", async () => {
      const big = "data:image/jpeg;base64," + "A".repeat(PreviewMaxBytes);
      const g = fakeGrabber([big, JPEG, big, big]);
      vi.useFakeTimers({ toFake: ["setInterval", "clearInterval"] });
      try {
        await publishLive();
        await vi.advanceTimersByTimeAsync(3000);
        expect(g.quality).toEqual([0.6, 0.4]);
        expect(sentOf("stream_preview_send")).toEqual([{ type: "stream_preview_send", payload: { image: JPEG } }]);
        await vi.advanceTimersByTimeAsync(3000);
        expect(sentOf("stream_preview_send")).toHaveLength(1);
      } finally {
        vi.useRealTimers();
      }
    });
  });
});
