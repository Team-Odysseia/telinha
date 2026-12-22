import { describe, expect, it } from "vitest";
import { chooseLayer, QualityMonitor } from "./layer";

describe("chooseLayer", () => {
  it("uma transmissão sozinha vai em high", () => {
    expect(chooseLayer({ watching: 1, forcedLow: false, degraded: false })).toBe("high");
  });
  it("duas ou mais vão em low", () => {
    expect(chooseLayer({ watching: 2, forcedLow: false, degraded: false })).toBe("low");
  });
  it("forçar 360p ou conexão ruim vão em low", () => {
    expect(chooseLayer({ watching: 1, forcedLow: true, degraded: false })).toBe("low");
    expect(chooseLayer({ watching: 1, forcedLow: false, degraded: true })).toBe("low");
  });
});

describe("QualityMonitor", () => {
  function monitor() {
    let t = 0;
    const m = new QualityMonitor(() => t);
    return { m, at: (ms: number) => (t = ms) };
  }

  it("perda acima de 5% em 10 s degrada", () => {
    const { m, at } = monitor();
    m.sample({ packetsLost: 0, packetsReceived: 0, freezeCount: 0 });
    at(10_000);
    m.sample({ packetsLost: 6, packetsReceived: 94, freezeCount: 0 });
    expect(m.degraded).toBe(true);
  });

  it("perda de 4% não degrada", () => {
    const { m, at } = monitor();
    m.sample({ packetsLost: 0, packetsReceived: 0, freezeCount: 0 });
    at(10_000);
    m.sample({ packetsLost: 4, packetsReceived: 96, freezeCount: 0 });
    expect(m.degraded).toBe(false);
  });

  it("2 congelamentos degradam", () => {
    const { m, at } = monitor();
    m.sample({ packetsLost: 0, packetsReceived: 0, freezeCount: 0 });
    at(5_000);
    m.sample({ packetsLost: 0, packetsReceived: 500, freezeCount: 2 });
    expect(m.degraded).toBe(true);
  });

  it("volta ao normal só depois de 60 s sem problemas", () => {
    const { m, at } = monitor();
    m.sample({ packetsLost: 0, packetsReceived: 0, freezeCount: 0 });
    at(10_000);
    m.sample({ packetsLost: 10, packetsReceived: 90, freezeCount: 0 });
    let recv = 90;
    for (let t = 20_000; t <= 69_000; t += 10_000) {
      at(t);
      m.sample({ packetsLost: 10, packetsReceived: (recv += 1000), freezeCount: 0 });
    }
    at(69_000);
    m.sample({ packetsLost: 10, packetsReceived: (recv += 1000), freezeCount: 0 });
    expect(m.degraded).toBe(true);
    at(71_000);
    m.sample({ packetsLost: 10, packetsReceived: (recv += 1000), freezeCount: 0 });
    expect(m.degraded).toBe(false);
  });
});
