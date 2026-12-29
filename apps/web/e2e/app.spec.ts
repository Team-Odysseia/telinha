import { spawn, type ChildProcess } from "node:child_process";
import { existsSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { expect, test, type Page } from "@playwright/test";
import { createRoom, joinRoom, person } from "./helpers";

// Roda o app desktop de verdade (build de release) com a fonte sintética e a
// Cloudflare de verdade. Só com TELINHA_E2E_APP=1; gasta ~10 MB da cota.
const APP_BIN =
  process.env.TELINHA_APP_BIN ??
  fileURLToPath(
    new URL(
      "../../desktop/src-tauri/target/release/bundle/macos/Telinha.app/Contents/MacOS/telinha-desktop",
      import.meta.url,
    ),
  );
test.skip(!process.env.TELINHA_E2E_APP, "defina TELINHA_E2E_APP=1 (e faça o build do app) para testar o app desktop");

let app: ChildProcess | null = null;
test.afterEach(() => {
  app?.kill("SIGTERM");
  app = null;
});

const videoWidth = (page: Page) => page.locator("video").first().evaluate((v: HTMLVideoElement) => v.videoWidth);

// Pico do áudio recebido (0 a 1) medido por ~1 s com WebAudio.
const audioPeak = (page: Page) =>
  page
    .locator("video")
    .first()
    .evaluate(async (v: HTMLVideoElement) => {
      const src = v.srcObject as MediaStream | null;
      const tracks = src?.getAudioTracks() ?? [];
      if (!tracks.length) return -1;
      const ctx = new AudioContext();
      await ctx.resume();
      const an = ctx.createAnalyser();
      ctx.createMediaStreamSource(new MediaStream(tracks)).connect(an);
      const buf = new Float32Array(an.fftSize);
      let peak = 0;
      for (let i = 0; i < 20; i++) {
        await new Promise((r) => setTimeout(r, 50));
        an.getFloatTimeDomainData(buf);
        for (const x of buf) peak = Math.max(peak, Math.abs(x));
      }
      await ctx.close();
      return peak;
    });

test("app pareado transmite na sala do navegador", async ({ browser }) => {
  expect(existsSync(APP_BIN), `app não encontrado em ${APP_BIN}`).toBe(true);
  const a = await person(browser);
  const b = await person(browser);
  const url = await createRoom(a.page, "Pelo app", "ana");

  // Sem app: "Transmitir" abre o pareamento com o código.
  await a.page.getByRole("button", { name: "Transmitir", exact: true }).click();
  const codeEl = a.page.locator('[data-test="pair-code"]');
  await expect(codeEl).toHaveText(/^[A-Z2-9]{4}-[A-Z2-9]{4}$/);
  const code = (await codeEl.textContent())!.trim();
  await expect(a.page.locator('a[href^="telinha://pair"]')).toHaveAttribute("href", `telinha://pair?code=${code}`);

  app = spawn(APP_BIN, ["--pair", code, "--autostart", "synthetic"], {
    env: { ...process.env, TELINHA_TEST_SOURCES: "1" },
    stdio: "inherit",
  });
  // O app conecta: o diálogo fecha e aparece o indicador.
  await expect(a.page.getByTitle("App do Telinha conectado")).toBeVisible({ timeout: 30_000 });
  await expect(codeEl).toBeHidden();

  // Transmitir pede ao app, que começa sozinho (--autostart).
  await a.page.getByRole("button", { name: "Transmitir", exact: true }).click();
  await expect(a.page.getByRole("button", { name: "Parar transmissão" })).toBeVisible({ timeout: 30_000 });

  await joinRoom(b.page, url, "bia");
  await b.page.locator("[data-member]", { hasText: "ana" }).click();
  await expect.poll(() => videoWidth(b.page), { timeout: 30_000 }).toBe(1280);
  await expect(a.page.locator("[data-member]", { hasText: "ana" }).locator("[data-viewers]")).toHaveText("👁 1");
  // O tom de 440 Hz do app chega com som (amplitude 0,3 na origem).
  await expect.poll(() => audioPeak(b.page), { timeout: 30_000 }).toBeGreaterThan(0.1);

  // Fechar o app encerra a transmissão para todos.
  app.kill("SIGTERM");
  app = null;
  await expect(b.page.locator("video")).toHaveCount(0, { timeout: 30_000 });
  await expect(a.page.getByRole("button", { name: "Transmitir", exact: true })).toBeVisible();
});
