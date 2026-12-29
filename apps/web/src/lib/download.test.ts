import { describe, expect, it } from "vitest";
import { detectOS, WINDOWS_DOWNLOAD_URL } from "./download";

describe("detectOS", () => {
  it("reconhece Windows, Mac e o resto", () => {
    expect(detectOS("Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 Chrome/131")).toBe("windows");
    expect(detectOS("Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) Gecko/20100101 Firefox/133.0")).toBe("mac");
    expect(detectOS("Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X)")).toBe("other");
    expect(detectOS("Mozilla/5.0 (X11; Linux x86_64)")).toBe("other");
  });
});

describe("WINDOWS_DOWNLOAD_URL", () => {
  it("aponta para o exe portátil da última release", () => {
    expect(WINDOWS_DOWNLOAD_URL).toBe("https://github.com/Team-Odysseia/telinha/releases/latest/download/Telinha.exe");
  });
});
