import { describe, expect, it } from "vitest";
import { opusStereo, SIMULCAST_ENCODINGS, smoothPlayback } from "./rtc";

describe("opusStereo", () => {
  it("liga o estéreo no fmtp do Opus", () => {
    const sdp = "v=0\r\na=rtpmap:109 opus/48000/2\r\na=fmtp:109 maxplaybackrate=48000;stereo=0;useinbandfec=1\r\na=rtpmap:120 VP8/90000\r\n";
    expect(opusStereo(sdp)).toBe(
      "v=0\r\na=rtpmap:109 opus/48000/2\r\na=fmtp:109 maxplaybackrate=48000;useinbandfec=1;stereo=1;sprop-stereo=1\r\na=rtpmap:120 VP8/90000\r\n",
    );
  });

  it("sem Opus fica igual", () => {
    const sdp = "v=0\r\na=rtpmap:120 VP8/90000\r\n";
    expect(opusStereo(sdp)).toBe(sdp);
  });
});

describe("SIMULCAST_ENCODINGS", () => {
  it("usa os mesmos tetos do app no modo Movimento (720p a 3,5 Mbps, 360p a 800 kbps)", () => {
    expect(SIMULCAST_ENCODINGS).toEqual([
      { rid: "a", maxBitrate: 3_500_000, maxFramerate: 30 },
      { rid: "b", scaleResolutionDownBy: 2, maxBitrate: 800_000, maxFramerate: 30 },
    ]);
  });
});

describe("smoothPlayback", () => {
  it("pede ~250 ms de buffer onde o navegador suporta", () => {
    const r = { jitterBufferTarget: null as number | null };
    smoothPlayback(r);
    expect(r.jitterBufferTarget).toBe(250);
  });

  it("não quebra sem suporte nem sem receiver", () => {
    const r = {};
    smoothPlayback(r);
    expect(r).toEqual({});
    expect(() => smoothPlayback(undefined)).not.toThrow();
  });
});
