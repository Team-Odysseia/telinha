// Utilidades de WebRTC compartilhadas por assistir e publicar.

export type PCFactory = (config: RTCConfiguration) => RTCPeerConnection;

let pcFactory: PCFactory = (c) => new RTCPeerConnection(c);

/** Troca a fábrica de PeerConnection (os testes usam uma falsa). */
export function setPeerConnectionFactory(f: PCFactory): void {
  pcFactory = f;
}

export function createPeerConnection(iceServers: RTCIceServer[]): RTCPeerConnection {
  return pcFactory({ iceServers, bundlePolicy: "max-bundle" });
}

/**
 * Simulcast: a = 720p até 2 Mbps, b = 360p até 0,6 Mbps, ambos a 30 fps. As
 * duas entram ativas na oferta (com o b inativo o navegador escreve "~b" no SDP,
 * e a Cloudflare não encaminha uma camada pausada mesmo depois de ligada); o
 * publicador desliga o b logo depois da resposta e só religa com low_layer.
 */
export const SIMULCAST_ENCODINGS: RTCRtpEncodingParameters[] = [
  { rid: "a", maxBitrate: 3_500_000, maxFramerate: 30 },
  { rid: "b", scaleResolutionDownBy: 2, maxBitrate: 800_000, maxFramerate: 30 },
];

/** Espera a coleta de candidatos ICE terminar (ou o prazo). */
export function waitIce(pc: RTCPeerConnection, timeoutMs = 3000): Promise<void> {
  if (pc.iceGatheringState === "complete") return Promise.resolve();
  return new Promise((resolve) => {
    const done = () => {
      clearTimeout(timer);
      pc.removeEventListener("icegatheringstatechange", check);
      resolve();
    };
    const check = () => pc.iceGatheringState === "complete" && done();
    const timer = setTimeout(done, timeoutMs);
    pc.addEventListener("icegatheringstatechange", check);
  });
}

/** Espera a conexão ficar "connected"; rejeita se falhar ou fechar. */
export function waitConnected(pc: RTCPeerConnection, timeoutMs = 15_000): Promise<void> {
  if (pc.connectionState === "connected") return Promise.resolve();
  return new Promise((resolve, reject) => {
    const stop = () => {
      clearTimeout(timer);
      pc.removeEventListener("connectionstatechange", check);
    };
    const check = () => {
      if (pc.connectionState === "connected") {
        stop();
        resolve();
      } else if (pc.connectionState === "failed" || pc.connectionState === "closed") {
        stop();
        reject(new Error("conexão " + pc.connectionState));
      }
    };
    const timer = setTimeout(() => {
      stop();
      reject(new Error("tempo esgotado conectando"));
    }, timeoutMs);
    pc.addEventListener("connectionstatechange", check);
  });
}

/**
 * Pede Opus estéreo (o padrão do WebRTC é mono de voz): acrescenta stereo=1 e
 * sprop-stereo=1 no fmtp do Opus. Sem Opus no SDP, devolve igual.
 */
export function opusStereo(sdp: string): string {
  const m = /^a=rtpmap:(\d+) opus\/48000/im.exec(sdp);
  if (!m) return sdp;
  const prefix = `a=fmtp:${m[1]} `;
  return sdp
    .split("\r\n")
    .map((line) => {
      if (!line.startsWith(prefix)) return line;
      const params = line
        .slice(prefix.length)
        .split(";")
        .map((p) => p.trim())
        .filter((p) => p && !/^(stereo|sprop-stereo)=/.test(p));
      return prefix + [...params, "stereo=1", "sprop-stereo=1"].join(";");
    })
    .join("\r\n");
}

/** Buffer de reprodução pedido ao navegador (ms): troca ~¼ s de atraso por vídeo sem travadinhas. */
export const PLAYBACK_BUFFER_MS = 250;

/** Aumenta o buffer do receiver onde há suporte (jitterBufferTarget; Chrome e Firefox recentes). */
export function smoothPlayback(receiver: object | undefined): void {
  if (receiver && "jitterBufferTarget" in receiver) {
    (receiver as { jitterBufferTarget: number | null }).jitterBufferTarget = PLAYBACK_BUFFER_MS;
  }
}
