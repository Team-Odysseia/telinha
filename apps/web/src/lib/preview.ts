// Foto da transmissão para a sala: o publicador do navegador desenha o vídeo
// num canvas pequeno e manda um JPEG logo no começo e depois a cada 60 s (o
// servidor repassa).
import { PreviewMaxBytes, PreviewPrefix } from "@telinha/protocol";

/** De quanto em quanto tempo tenta pegar um quadro (até sair a primeira foto). */
export const PREVIEW_INTERVAL_MS = 3000;
/** Depois da primeira, uma foto nova a cada 60 s. */
export const PREVIEW_EVERY_MS = 60_000;
export const PREVIEW_WIDTH = 320;
const QUALITIES = [0.6, 0.4];

export interface FrameGrabber {
  /** Data URL JPEG do quadro atual (null: ainda sem imagem). */
  grab(quality: number): string | null;
  close(): void;
}

export type FrameGrabberFactory = (track: MediaStreamTrack) => FrameGrabber;

function canvasGrabber(track: MediaStreamTrack): FrameGrabber {
  const video = document.createElement("video");
  video.muted = true;
  video.playsInline = true;
  video.srcObject = new MediaStream([track]);
  void video.play().catch(() => {});
  const canvas = document.createElement("canvas");
  return {
    grab(quality) {
      if (!video.videoWidth || !video.videoHeight) return null;
      canvas.width = PREVIEW_WIDTH;
      canvas.height = Math.max(1, Math.round((PREVIEW_WIDTH * video.videoHeight) / video.videoWidth));
      const ctx = canvas.getContext("2d");
      if (!ctx) return null;
      ctx.drawImage(video, 0, 0, canvas.width, canvas.height);
      return canvas.toDataURL("image/jpeg", quality);
    },
    close() {
      video.pause();
      video.srcObject = null;
    },
  };
}

let factory: FrameGrabberFactory = canvasGrabber;

/** Troca o capturador de quadros (os testes usam um falso). */
export function setFrameGrabberFactory(f: FrameGrabberFactory): void {
  factory = f;
}

export function createFrameGrabber(track: MediaStreamTrack): FrameGrabber {
  return factory(track);
}

/** Melhor foto que cabe no limite do servidor (null: nenhuma coube). */
export function grabPreview(g: FrameGrabber): string | null {
  for (const q of QUALITIES) {
    const img = g.grab(q);
    if (!img) return null;
    if (img.startsWith(PreviewPrefix) && img.length <= PreviewMaxBytes) return img;
  }
  return null;
}

/** A prévia recebida é uma imagem JPEG em data URL (nada de outros esquemas no <img>)? */
export function isPreviewImage(s: unknown): s is string {
  return typeof s === "string" && s.startsWith(PreviewPrefix) && s.length <= PreviewMaxBytes * 2;
}
