import { describe, expect, it } from "vitest";
import { opusStereo } from "./rtc";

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
