// Spike descartável: publica no Chromium e assiste no Chromium e no Firefox via Playwright.
import { createRequire } from "node:module";
const require = createRequire(new URL("../../apps/web/package.json", import.meta.url));
const { chromium, firefox } = require("@playwright/test");

const BASE = "http://localhost:8099";
const codec = process.argv[2] ?? "vp8";
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
const log = (...a) => console.log(new Date().toISOString().slice(11, 19), ...a);

const cb = await chromium.launch({ args: ["--autoplay-policy=no-user-gesture-required"] });
const fb = await firefox.launch({ firefoxUserPrefs: { "media.autoplay.default": 0, "media.navigator.permission.disabled": true } });
async function open(browser, path, name) {
  const page = await (await browser.newContext()).newPage();
  page.on("console", (m) => m.type() === "error" && log(`[${name}] console:`, m.text()));
  page.on("pageerror", (e) => log(`[${name}] erro:`, e.message));
  await page.goto(BASE + path);
  await page.waitForFunction(() => window.ready === true, null, { timeout: 30_000 });
  log(`${name} pronto`);
  return page;
}
try {
  const pub = await open(cb, `/publish.html?codec=${codec}`, "publicador");
  await sleep(2000);
  const vc = await open(cb, "/view.html?rid=a", "chrome");
  const vf = await open(fb, "/view.html?rid=a", "firefox");
  const snap = async (label) => {
    log(`── ${label}`);
    log("  pub", JSON.stringify(await pub.evaluate(() => window.pubStats())));
    for (const [n, p] of [["chrome", vc], ["firefox", vf]]) log(`  ${n}`, JSON.stringify(await p.evaluate(() => window.viewStats())));
  };
  for (const p of [vc, vf]) await p.evaluate(() => window.viewStats());
  await sleep(10_000);
  await snap("camada a (720p), 10 s");
  for (const p of [vc, vf]) await p.evaluate(() => window.resetLat());
  await sleep(20_000);
  await snap("camada a (720p), +20 s");

  log("trocando ambos para camada b (360p)");
  for (const p of [vc, vf]) { await p.evaluate(() => window.setLayer("b")); await p.evaluate(() => window.resetLat()); }
  await sleep(8000);
  for (const p of [vc, vf]) await p.evaluate(() => window.viewStats());
  await sleep(5000);
  await snap("camada b");

  log("voltando para camada a");
  for (const p of [vc, vf]) { await p.evaluate(() => window.setLayer("a")); await p.evaluate(() => window.resetLat()); }
  await sleep(8000);
  for (const p of [vc, vf]) await p.evaluate(() => window.viewStats());
  await sleep(5000);
  await snap("camada a de novo");
} finally {
  await cb.close();
  await fb.close();
}
