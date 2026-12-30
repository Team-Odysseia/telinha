import { ref } from "vue";

/** Eventos da sala que tocam um aviso curto. */
export type Cue = "join" | "leave" | "streamStart" | "streamStop" | "watch";

/** Notas de cada aviso: [frequência em Hz, início em ms, duração em ms]. */
const TONES: Record<Cue, [number, number, number][]> = {
  join: [
    [660, 0, 110],
    [880, 90, 150],
  ],
  leave: [
    [880, 0, 110],
    [587, 90, 170],
  ],
  streamStart: [
    [523, 0, 110],
    [659, 90, 110],
    [784, 180, 200],
  ],
  streamStop: [
    [784, 0, 110],
    [659, 90, 110],
    [523, 180, 220],
  ],
  watch: [
    [740, 0, 80],
    [988, 70, 140],
  ],
};

const KEY = "telinha:sounds";
const VOLUME = 0.08;

/** Sons ligados (o mudo fica salvo neste navegador). */
export const soundsOn = ref(readOn());

function readOn(): boolean {
  try {
    return localStorage.getItem(KEY) !== "off";
  } catch {
    return true;
  }
}

export function setSoundsOn(on: boolean): void {
  soundsOn.value = on;
  try {
    if (on) localStorage.removeItem(KEY);
    else localStorage.setItem(KEY, "off");
  } catch {
    // sem localStorage: vale só nesta aba
  }
}

const defaultContext = () => new AudioContext();
let shared: AudioContext | null = null;

/**
 * Toca o aviso do evento com Web Audio (tons gerados, sem arquivos). O navegador só
 * libera o som depois de alguma interação com a página; antes disso, fica mudo.
 */
export function playCue(cue: Cue, createContext: () => AudioContext = defaultContext): void {
  if (!soundsOn.value) return;
  try {
    const ctx = createContext === defaultContext ? (shared ??= createContext()) : createContext();
    if (ctx.state === "suspended") void ctx.resume().catch(() => {});
    const t0 = ctx.currentTime + 0.01;
    for (const [freq, startMs, durMs] of TONES[cue]) {
      const start = t0 + startMs / 1000;
      const end = start + durMs / 1000;
      const osc = ctx.createOscillator();
      const gain = ctx.createGain();
      osc.type = "sine";
      osc.frequency.value = freq;
      // Ataque e queda curtos, para não estalar.
      gain.gain.setValueAtTime(0, start);
      gain.gain.linearRampToValueAtTime(VOLUME, start + 0.015);
      gain.gain.exponentialRampToValueAtTime(0.0001, end);
      osc.connect(gain).connect(ctx.destination);
      osc.start(start);
      osc.stop(end + 0.02);
    }
  } catch {
    // Sem Web Audio: segue sem som.
  }
}
