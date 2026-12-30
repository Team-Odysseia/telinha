import { ref } from "vue";

/** Avisos do app: a transmissão começou ou terminou. Tons gerados, sem arquivos. */
export type Cue = "start" | "stop";

const TONES: Record<Cue, [number, number, number][]> = {
  start: [
    [523, 0, 110],
    [659, 90, 110],
    [784, 180, 200],
  ],
  stop: [
    [784, 0, 110],
    [659, 90, 110],
    [523, 180, 220],
  ],
};

const KEY = "telinha:sounds";
const VOLUME = 0.08;

export const soundsOn = ref(localStorage.getItem(KEY) !== "off");

export function setSoundsOn(on: boolean): void {
  soundsOn.value = on;
  if (on) localStorage.removeItem(KEY);
  else localStorage.setItem(KEY, "off");
}

/** Aviso para a mudança de estado da transmissão (null: nenhum). */
export function cueFor(prev: string | undefined, cur: string | undefined): Cue | null {
  if (cur === "live" && prev !== "live" && prev !== undefined) return "start";
  if (prev === "live" && cur === "idle") return "stop";
  return null;
}

let ctx: AudioContext | null = null;

export function playCue(cue: Cue): void {
  if (!soundsOn.value) return;
  try {
    ctx ??= new AudioContext();
    if (ctx.state === "suspended") void ctx.resume().catch(() => {});
    const t0 = ctx.currentTime + 0.01;
    for (const [freq, startMs, durMs] of TONES[cue]) {
      const start = t0 + startMs / 1000;
      const end = start + durMs / 1000;
      const osc = ctx.createOscillator();
      const gain = ctx.createGain();
      osc.frequency.value = freq;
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
