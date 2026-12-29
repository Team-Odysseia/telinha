export type Layer = "high" | "low";

/** Camada de uma transmissão assistida: 720p sozinha, 360p em grade, forçada ou com conexão ruim. */
export function chooseLayer(o: { watching: number; forcedLow: boolean; degraded: boolean }): Layer {
  return o.watching <= 1 && !o.forcedLow && !o.degraded ? "high" : "low";
}

export interface QualitySample {
  packetsLost: number;
  packetsReceived: number;
  freezeCount: number;
}

const WINDOW_MS = 10_000;
const RECOVER_MS = 60_000;
const MAX_LOSS = 0.05;
const MAX_FREEZES = 2;
/** Depois de trocar de camada há congelamentos e um salto de pacotes "perdidos" (a
 * troca acontece no próximo quadro-chave, às vezes vários segundos depois): não conta. */
const SWITCH_GRACE_MS = 12_000;

/**
 * Decide se a conexão está ruim a partir dos contadores cumulativos do
 * getStats(): perda > 5% ou 2+ congelamentos numa janela de 10 s degradam;
 * só volta ao normal depois de 60 s sem problemas.
 */
export class QualityMonitor {
  private history: (QualitySample & { t: number })[] = [];
  private lastBadAt: number | null = null;
  private graceUntil = 0;

  constructor(private now: () => number = () => Date.now()) {}

  /** Avisa que a camada mudou: os próximos segundos não contam como conexão ruim. */
  layerChanged(): void {
    this.graceUntil = this.now() + SWITCH_GRACE_MS;
  }

  sample(s: QualitySample): void {
    const t = this.now();
    if (t < this.graceUntil) {
      // Durante a carência só atualiza a base: o que acontecer aqui fica de fora.
      this.history = [{ ...s, t }];
      return;
    }
    this.history.push({ ...s, t });
    // Mantém uma amostra na borda da janela como base.
    while (this.history.length > 1 && this.history[1]!.t <= t - WINDOW_MS) this.history.shift();
    const base = this.history[0]!;
    const lost = Math.max(0, s.packetsLost - base.packetsLost);
    const recv = Math.max(0, s.packetsReceived - base.packetsReceived);
    const freezes = Math.max(0, s.freezeCount - base.freezeCount);
    const total = lost + recv;
    if ((total > 0 && lost / total > MAX_LOSS) || freezes >= MAX_FREEZES) this.lastBadAt = t;
  }

  get degraded(): boolean {
    return this.lastBadAt !== null && this.now() - this.lastBadAt < RECOVER_MS;
  }
}
