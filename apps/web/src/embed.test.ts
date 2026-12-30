import { existsSync, readFileSync } from "node:fs";
import { resolve } from "node:path";
import { describe, expect, it } from "vitest";

// O Discord, o WhatsApp e afins não rodam JavaScript: o embed sai das tags do index.html.
const root = resolve(__dirname, "..");
const doc = new DOMParser().parseFromString(readFileSync(resolve(root, "index.html"), "utf8"), "text/html");
const meta = (attr: "property" | "name", key: string) => doc.querySelector(`meta[${attr}="${key}"]`)?.getAttribute("content");

describe("embed dos links", () => {
  it("tem título, descrição e imagem grande no Open Graph", () => {
    expect(meta("property", "og:title")).toBe("Telinha");
    expect(meta("property", "og:description")).toBeTruthy();
    expect(meta("property", "og:type")).toBe("website");
    expect(meta("name", "description")).toBe(meta("property", "og:description"));
    expect(meta("name", "twitter:card")).toBe("summary_large_image");
  });

  it("aponta a imagem por URL absoluta para um arquivo que existe", () => {
    const img = meta("property", "og:image")!;
    expect(img).toMatch(/^https:\/\/telinha\.odysseia\.dev\//);
    expect(existsSync(resolve(root, "public", new URL(img).pathname.slice(1)))).toBe(true);
    expect(meta("property", "og:image:width")).toBe("1200");
    expect(meta("property", "og:image:height")).toBe("630");
    expect(meta("name", "twitter:image")).toBe(img);
  });

  it("pinta a barra do embed com a cor do Telinha", () => {
    expect(meta("name", "theme-color")).toBe("#ff7a45");
  });
});
