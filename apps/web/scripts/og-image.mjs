// Gera public/og.png (1200×630), a imagem do embed dos links (Discord, WhatsApp...).
// Rodar de apps/web: node scripts/og-image.mjs
import { readFileSync } from "node:fs";
import { dirname, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import { chromium } from "@playwright/test";

const here = dirname(fileURLToPath(import.meta.url));
const icon = readFileSync(resolve(here, "../../desktop/src-tauri/icons/source.png")).toString("base64");
const out = resolve(here, "../public/og.png");

const html = `<!doctype html><html><head><style>
  html, body { margin: 0; width: 1200px; height: 630px; }
  body {
    background: radial-gradient(circle at 78% 30%, #2a1c17 0%, #121318 60%);
    color: #e8e9ee; font-family: "Inter", "Helvetica Neue", Arial, sans-serif;
    display: flex; align-items: center; gap: 72px; padding: 0 110px; box-sizing: border-box;
  }
  img { width: 300px; height: 300px; flex: none; }
  h1 { margin: 0; font-size: 150px; font-weight: 900; letter-spacing: -6px; line-height: 1; }
  h1 span { color: #ff7a45; }
  p { margin: 28px 0 0; font-size: 42px; color: #9aa0b0; line-height: 1.25; }
</style></head><body>
  <img src="data:image/png;base64,${icon}" alt="" />
  <div><h1><span>tel</span>inha</h1><p>Compartilhe a tela com os amigos, com qualidade.</p></div>
</body></html>`;

const browser = await chromium.launch();
const page = await browser.newPage({ viewport: { width: 1200, height: 630 } });
await page.setContent(html);
await page.screenshot({ path: out });
await browser.close();
console.log(`gerado: ${out}`);
