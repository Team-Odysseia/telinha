import { beforeEach, describe, expect, it } from "vitest";
import { playCue, setSoundsOn, soundsOn, type Cue } from "./sounds";

/** AudioContext mínimo: conta osciladores criados e iniciados. */
class FakeAudioContext {
  static started: number[] = [];
  state = "running";
  currentTime = 0;
  destination = {};
  createOscillator() {
    return {
      type: "sine",
      frequency: { value: 0 },
      connect: (n: unknown) => n,
      start: () => FakeAudioContext.started.push(1),
      stop: () => {},
    };
  }
  createGain() {
    const ramp = () => {};
    return { gain: { value: 0, setValueAtTime: ramp, linearRampToValueAtTime: ramp, exponentialRampToValueAtTime: ramp }, connect: (n: unknown) => n };
  }
  async resume() {}
}

const ctx = () => new FakeAudioContext() as unknown as AudioContext;

describe("sons de aviso", () => {
  beforeEach(() => {
    localStorage.clear();
    setSoundsOn(true);
    FakeAudioContext.started = [];
  });

  it("toca algum tom em cada evento", () => {
    const cues: Cue[] = ["join", "leave", "streamStart", "streamStop", "watch"];
    for (const c of cues) {
      const before = FakeAudioContext.started.length;
      playCue(c, ctx);
      expect(FakeAudioContext.started.length, c).toBeGreaterThan(before);
    }
  });

  it("no mudo não toca nada e a escolha fica salva", () => {
    setSoundsOn(false);
    playCue("join", ctx);
    expect(FakeAudioContext.started).toHaveLength(0);
    expect(soundsOn.value).toBe(false);
    expect(localStorage.getItem("telinha:sounds")).toBe("off");
    setSoundsOn(true);
    expect(localStorage.getItem("telinha:sounds")).toBeNull();
  });

  it("sem Web Audio não quebra", () => {
    expect(() =>
      playCue("join", () => {
        throw new Error("sem AudioContext");
      }),
    ).not.toThrow();
  });
});
