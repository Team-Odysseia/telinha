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

/** Simulcast: a = 720p até 2 Mbps, b = 360p até 0,6 Mbps, ambos a 30 fps. */
export const SIMULCAST_ENCODINGS: RTCRtpEncodingParameters[] = [
  { rid: "a", maxBitrate: 2_000_000, maxFramerate: 30 },
  { rid: "b", scaleResolutionDownBy: 2, maxBitrate: 600_000, maxFramerate: 30 },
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
