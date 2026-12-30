import { markRaw, ref } from "vue";
import { defineStore } from "pinia";
import type {
  Envelope,
  ICEServers,
  RoomState,
  StreamAnswer,
  StreamEnded,
  StreamInfo,
  StreamRef,
  StreamViewers,
  WatchEnded,
  WatchOffer,
  LowLayer,
  StreamPreview,
  Error as ProtoError,
} from "@telinha/protocol";
import { chooseLayer, QualityMonitor, type Layer } from "../lib/layer";
import { playCue } from "../lib/sounds";
import { createPeerConnection, SIMULCAST_ENCODINGS, smoothPlayback, waitConnected, waitIce, opusStereo } from "../lib/rtc";
import { useToast } from "../lib/toast";
import { createFrameGrabber, grabPreview, isPreviewImage, PREVIEW_EVERY_MS, PREVIEW_INTERVAL_MS, type FrameGrabber } from "../lib/preview";
import { useRoomStore } from "./room";

export interface WatchState {
  phase: "connecting" | "live";
  layer: Layer;
  forcedLow: boolean;
  stream: MediaStream | null;
}

export type PublishPhase = "idle" | "starting" | "live";

const STATS_INTERVAL_MS = 2000;
const REPORT_EVERY_TICKS = 15; // 30 s
const QUOTA_TEXT = "A cota de transmissão do mês acabou. Volta no dia 1.";

class IceUnavailable extends Error {}

const ownEndMessages: Record<string, string> = {
  ended_by_owner: "O dono encerrou sua transmissão",
  permission_revoked: "Você não tem mais permissão para transmitir",
  failed: "A transmissão não conseguiu conectar",
  idle: "Sua transmissão parou porque ninguém estava assistindo",
  budget_locked: QUOTA_TEXT,
};

const endedText = (reason: string) => (reason === "budget_locked" ? QUOTA_TEXT : "A transmissão terminou");

export const useMediaStore = defineStore("media", () => {
  const streams = ref<Record<string, StreamInfo>>({});
  const watching = ref<Record<string, WatchState>>({});
  // Última foto (data URL JPEG) de cada transmissão (uma por minuto).
  const previews = ref<Record<string, string>>({});
  const publishing = ref<PublishPhase>("idle");
  const iceServers = ref<RTCIceServer[] | null>(null);
  const { show } = useToast();

  // Estado não reativo por assinatura.
  const pcs = new Map<string, RTCPeerConnection>();
  const sentLayer = new Map<string, Layer>();
  const monitors = new Map<string, QualityMonitor>();
  const statsTimers = new Map<string, ReturnType<typeof setInterval>>();
  let iceWaiters: { resolve: (s: RTCIceServer[]) => void; reject: (e: Error) => void }[] = [];
  let iceRequested = false;

  // Publicação.
  let pubPc: RTCPeerConnection | null = null;
  let pubStream: MediaStream | null = null;
  let myStreamId: string | null = null;
  let answerWaiter: ((sdp: string) => void) | null = null;
  let pubGen = 0; // cada início/parada invalida continuações anteriores
  let pubVideoSender: RTCRtpSender | null = null;
  let lowLayerChain: Promise<void> = Promise.resolve();
  let previewTimer: ReturnType<typeof setInterval> | null = null;
  let grabber: FrameGrabber | null = null;

  const send = (type: string, payload?: unknown) => useRoomStore().send(type, payload);

  /** Pede os servidores ICE se ainda não estão aqui nem foram pedidos. */
  function requestIce() {
    if (iceServers.value || iceRequested) return;
    iceRequested = true;
    send("ice_request");
  }

  function ice(): Promise<RTCIceServer[]> {
    if (iceServers.value) return Promise.resolve(iceServers.value);
    requestIce();
    return new Promise((resolve, reject) => iceWaiters.push({ resolve, reject }));
  }

  function streamOf(memberId: string): StreamInfo | null {
    return Object.values(streams.value).find((s) => s.memberId === memberId) ?? null;
  }

  // ── Camadas ────────────────────────────────────────────────
  function recomputeLayers() {
    const n = Object.keys(watching.value).length;
    for (const [id, w] of Object.entries(watching.value)) {
      const degraded = monitors.get(id)?.degraded ?? false;
      w.layer = chooseLayer({ watching: n, forcedLow: w.forcedLow, degraded });
      if (w.phase === "live" && sentLayer.get(id) !== w.layer) {
        sentLayer.set(id, w.layer);
        monitors.get(id)?.layerChanged();
        send("set_layer", { streamId: id, layer: w.layer });
      }
    }
  }

  function setForcedLow(id: string, v: boolean) {
    const w = watching.value[id];
    if (!w) return;
    w.forcedLow = v;
    recomputeLayers();
  }

  // ── Assistir ───────────────────────────────────────────────
  function watch(id: string) {
    const st = streams.value[id];
    if (!st || watching.value[id] || st.memberId === useRoomStore().you) return;
    watching.value[id] = { phase: "connecting", layer: "high", forcedLow: false, stream: null };
    recomputeLayers();
    const layer = watching.value[id]!.layer;
    sentLayer.set(id, layer);
    send("watch", { streamId: id, layer });
    requestIce();
  }

  function dropWatch(id: string) {
    pcs.get(id)?.close();
    pcs.delete(id);
    sentLayer.delete(id);
    monitors.delete(id);
    const t = statsTimers.get(id);
    if (t) clearInterval(t);
    statsTimers.delete(id);
    if (watching.value[id]) {
      delete watching.value[id];
      recomputeLayers();
    }
  }

  /** Descarta tudo localmente, sem avisar o servidor (ele já descartou). */
  function dropAllWatches() {
    for (const pc of pcs.values()) pc.close();
    for (const t of statsTimers.values()) clearInterval(t);
    pcs.clear();
    sentLayer.clear();
    monitors.clear();
    statsTimers.clear();
    watching.value = {};
  }

  function unwatch(id: string) {
    if (!watching.value[id]) return;
    send("unwatch", { streamId: id });
    dropWatch(id);
  }

  async function onWatchOffer(o: WatchOffer) {
    const w = watching.value[o.streamId];
    if (!w) return;
    let servers: RTCIceServer[];
    try {
      servers = await ice();
    } catch {
      // O aviso já foi dado ao receber o erro dos servidores ICE.
      if (watching.value[o.streamId] === w) unwatch(o.streamId);
      return;
    }
    if (watching.value[o.streamId] !== w) return;
    const pc = createPeerConnection(servers);
    pcs.get(o.streamId)?.close();
    pcs.set(o.streamId, pc);
    pc.addEventListener("connectionstatechange", () => {
      if (pc.connectionState === "failed" && pcs.get(o.streamId) === pc) {
        unwatch(o.streamId);
        show("A conexão com a transmissão caiu", "error");
      }
    });
    const media = typeof MediaStream === "undefined" ? null : new MediaStream();
    if (media) w.stream = markRaw(media);
    pc.ontrack = (ev) => {
      smoothPlayback(ev.receiver);
      media?.addTrack(ev.track);
    };
    try {
      await pc.setRemoteDescription({ type: "offer", sdp: o.offer });
      const answer = await pc.createAnswer();
      // O app manda o som em estéreo; sem isso o navegador decodifica em mono.
      if (answer.sdp) answer.sdp = opusStereo(answer.sdp);
      await pc.setLocalDescription(answer);
      await waitIce(pc);
    } catch {
      if (watching.value[o.streamId] === w) {
        unwatch(o.streamId);
        show("Não foi possível assistir a essa transmissão.", "error");
      }
      return;
    }
    if (watching.value[o.streamId] !== w || pc.connectionState === "closed") return;
    send("watch_answer", { streamId: o.streamId, answer: pc.localDescription?.sdp ?? "" });
  }

  function onWatchReady(id: string) {
    const w = watching.value[id];
    if (!w) return;
    if (w.phase !== "live") playCue("watch");
    w.phase = "live";
    recomputeLayers();
    const pc = pcs.get(id);
    if (pc && typeof pc.getStats === "function") {
      const mon = new QualityMonitor();
      monitors.set(id, mon);
      let ticks = 0;
      statsTimers.set(
        id,
        setInterval(async () => {
          const stats = await pc.getStats();
          let bytes = 0;
          stats.forEach((s) => {
            if (s.type !== "inbound-rtp") return;
            bytes += s.bytesReceived ?? 0;
            if (s.kind === "video") {
              mon.sample({ packetsLost: s.packetsLost ?? 0, packetsReceived: s.packetsReceived ?? 0, freezeCount: s.freezeCount ?? 0 });
            }
          });
          // Consumo real para a trava de orçamento, a cada 30 s.
          if (++ticks % REPORT_EVERY_TICKS === 0 && pcs.get(id) === pc) send("usage_report", { streamId: id, bytes });
          // "degraded" também muda com o tempo (volta ao normal após 60 s).
          if (pcs.get(id) === pc) recomputeLayers();
        }, STATS_INTERVAL_MS),
      );
    }
  }

  // ── Publicar (teste no navegador) ──────────────────────────
  async function startPublishing(stream: MediaStream): Promise<void> {
    if (publishing.value !== "idle") return;
    publishing.value = "starting";
    pubStream = stream;
    const gen = ++pubGen;
    const video = stream.getVideoTracks()[0];
    const audio = stream.getAudioTracks()[0];
    if (!video) {
      stopPublishing();
      return;
    }
    video.contentHint = "motion";
    video.addEventListener("ended", () => stopPublishing());
    try {
      const servers = await ice();
      if (gen !== pubGen) return; // cancelado enquanto esperava
      const pc = createPeerConnection(servers);
      pubPc = pc;
      const vt = pc.addTransceiver(video, { direction: "sendonly", sendEncodings: SIMULCAST_ENCODINGS });
      pubVideoSender = vt.sender;
      const at = audio ? pc.addTransceiver(audio, { direction: "sendonly" }) : null;
      await pc.setLocalDescription(await pc.createOffer());
      await waitIce(pc);
      if (pubPc !== pc) return;
      const answer = new Promise<string>((r) => (answerWaiter = r));
      send("stream_start", {
        offer: pc.localDescription?.sdp ?? "",
        videoMid: vt.mid ?? "",
        ...(at?.mid ? { audioMid: at.mid } : {}),
        // O 360p começa desligado; o servidor manda low_layer quando alguém precisa.
        lowOnDemand: true,
      });
      const sdp = await answer;
      if (pubPc !== pc) return;
      await pc.setRemoteDescription({ type: "answer", sdp });
      // O 360p fica desligado até o servidor pedir (low_layer). Desliga aqui, e
      // não na oferta, para o SDP não marcar a camada como pausada.
      await setLowActive(vt.sender, false).catch(() => {});
      await waitConnected(pc);
      if (pubPc !== pc) return;
      send("stream_ready");
      publishing.value = "live";
      startPreviews(video);
    } catch (e) {
      if (gen !== pubGen) return;
      stopPublishing();
      if (!(e instanceof IceUnavailable)) show("Não foi possível começar a transmissão.", "error");
    }
  }

  /** Foto da transmissão para a sala: a primeira assim que houver quadro, depois uma a cada 60 s. */
  function startPreviews(track: MediaStreamTrack) {
    stopPreviews();
    try {
      grabber = createFrameGrabber(track);
    } catch {
      return; // sem prévia: a sala mostra o card sem imagem
    }
    const g = grabber;
    let sinceLast: number | null = null; // ms desde a última foto enviada (null: nenhuma ainda)
    previewTimer = setInterval(() => {
      if (grabber !== g || publishing.value !== "live") return;
      if (sinceLast !== null) {
        sinceLast += PREVIEW_INTERVAL_MS;
        if (sinceLast < PREVIEW_EVERY_MS) return;
      }
      const image = grabPreview(g);
      if (!image) return;
      send("stream_preview_send", { image });
      sinceLast = 0;
    }, PREVIEW_INTERVAL_MS);
  }

  function stopPreviews() {
    if (previewTimer) clearInterval(previewTimer);
    previewTimer = null;
    grabber?.close();
    grabber = null;
  }

  /** Liga/desliga o encoding rid "b"; false se o sender não tem essa camada. */
  async function setLowActive(sender: RTCRtpSender, active: boolean): Promise<boolean> {
    const params = sender.getParameters();
    const enc = params.encodings?.find((e) => e.rid === "b");
    if (!enc) return false;
    enc.active = active;
    await sender.setParameters(params);
    return true;
  }

  /** Liga/desliga a camada 360p (rid "b") e confirma ao servidor depois de aplicar. */
  function onLowLayer(enabled: boolean) {
    const sender = pubVideoSender;
    if (!sender) return;
    const gen = pubGen;
    lowLayerChain = lowLayerChain.then(async () => {
      if (gen !== pubGen || pubVideoSender !== sender) return;
      try {
        if (!(await setLowActive(sender, enabled))) return;
      } catch {
        return; // sem ack: o servidor segue no 720p
      }
      if (gen === pubGen) send("low_layer_ack", { enabled });
    });
  }

  /** Para a publicação local; avisa o servidor se ele ainda não sabe. */
  function stopPublishing(notify = true) {
    pubGen++;
    stopPreviews();
    pubVideoSender = null;
    if (notify && publishing.value !== "idle") send("stream_stop");
    pubPc?.close();
    pubPc = null;
    pubStream?.getTracks().forEach((t) => t.stop());
    pubStream = null;
    answerWaiter = null;
    myStreamId = null;
    publishing.value = "idle";
  }

  // ── Mensagens do servidor ──────────────────────────────────
  function apply(e: Envelope) {
    switch (e.type) {
      case "room_state": {
        const st = e.payload as RoomState;
        // Numa reconexão o servidor já encerrou nossas assinaturas e a transmissão
        // feita pelo navegador (morrem com a conexão; a do app continua e vem na
        // lista): refaz as assinaturas que ainda existem.
        const rewatch = Object.keys(watching.value);
        dropAllWatches();
        if (publishing.value !== "idle") {
          stopPublishing(false);
          show("Sua transmissão caiu junto com a conexão. Comece de novo.", "error");
        }
        streams.value = Object.fromEntries((st.streams ?? []).map((s) => [s.id, s]));
        previews.value = {};
        requestIce();
        for (const id of rewatch) watch(id);
        break;
      }
      case "ice_servers": {
        iceServers.value = (e.payload as ICEServers).iceServers as RTCIceServer[];
        iceRequested = false;
        const ws = iceWaiters;
        iceWaiters = [];
        ws.forEach((w) => w.resolve(iceServers.value!));
        break;
      }
      case "stream_started": {
        const st = e.payload as StreamInfo;
        // A própria transmissão não toca aqui: o app já avisa (sem eco na mesma máquina).
        if (!streams.value[st.id] && st.memberId !== useRoomStore().you) playCue("streamStart");
        streams.value[st.id] = st;
        if (st.memberId === useRoomStore().you) myStreamId = st.id;
        break;
      }
      case "stream_viewers": {
        const v = e.payload as StreamViewers;
        const st = streams.value[v.streamId];
        if (st) st.viewers = v.viewers;
        break;
      }
      case "stream_ended": {
        const se = e.payload as StreamEnded;
        const mine = se.streamId === myStreamId || (publishing.value !== "idle" && !streams.value[se.streamId]);
        const ended = streams.value[se.streamId];
        if (ended && ended.memberId !== useRoomStore().you) playCue("streamStop");
        delete streams.value[se.streamId];
        delete previews.value[se.streamId];
        if (watching.value[se.streamId]) {
          dropWatch(se.streamId);
          show(endedText(se.reason));
        }
        if (mine && publishing.value !== "idle") {
          stopPublishing(false);
          const msg = ownEndMessages[se.reason];
          if (msg) show(msg, "error");
        }
        break;
      }
      case "stream_idle_warning":
        if (publishing.value !== "idle") show("Ninguém está assistindo: sua transmissão para em 1 minuto.");
        break;
      case "stream_preview": {
        const p = e.payload as StreamPreview;
        if (streams.value[p.streamId] && isPreviewImage(p.image)) previews.value[p.streamId] = p.image;
        break;
      }
      case "low_layer":
        onLowLayer((e.payload as LowLayer).enabled);
        break;
      case "stream_answer":
        answerWaiter?.((e.payload as StreamAnswer).answer);
        answerWaiter = null;
        break;
      case "watch_offer":
        void onWatchOffer(e.payload as WatchOffer);
        break;
      case "watch_ready":
        onWatchReady((e.payload as StreamRef).streamId);
        break;
      case "watch_ended": {
        const we = e.payload as WatchEnded;
        if (watching.value[we.streamId]) {
          dropWatch(we.streamId);
          show(endedText(we.reason));
        }
        break;
      }
      case "error": {
        const err = e.payload as ProtoError;
        if (!err.ref) break;
        if (err.ref === "ice") {
          iceRequested = false;
          const ws = iceWaiters;
          iceWaiters = [];
          ws.forEach((w) => w.reject(new IceUnavailable()));
        } else if (err.ref === "publish") {
          if (publishing.value !== "idle") stopPublishing(false);
        } else if (watching.value[err.ref]) {
          // O servidor pode ainda ter a assinatura (ex.: falha ao trocar camada).
          unwatch(err.ref);
        } else break;
        show(err.message || "Algo deu errado com a transmissão.", "error");
        break;
      }
    }
  }

  function reset() {
    for (const id of [...pcs.keys()]) dropWatch(id);
    watching.value = {};
    streams.value = {};
    previews.value = {};
    stopPublishing(false);
    iceServers.value = null;
    iceRequested = false;
    const ws = iceWaiters;
    iceWaiters = [];
    ws.forEach((w) => w.reject(new IceUnavailable()));
  }

  return {
    streams, watching, previews, publishing, iceServers,
    streamOf, apply, watch, unwatch, setForcedLow, startPublishing, stopPublishing, reset,
    endStream: (memberId: string) => send("end_stream", { memberId }),
  };
});
