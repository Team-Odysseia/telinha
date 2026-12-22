import { chromium, expect, test, type Browser, type Page } from "@playwright/test";
import { createRoom, joinRoom, person } from "./helpers";

// Fala com a Cloudflare de verdade: só roda com TELINHA_E2E_MEDIA=1 e as
// credenciais em apps/server/.env. Cada execução gasta ~15 MB da cota.
test.skip(!process.env.TELINHA_E2E_MEDIA, "defina TELINHA_E2E_MEDIA=1 para testar transmissões");

let publisherBrowser: Browser;
test.beforeAll(async () => {
  // O publicador é sempre Chromium (canvas.captureStream validado no protótipo);
  // quem assiste usa o navegador do projeto (Chromium ou Firefox).
  publisherBrowser = await chromium.launch();
});
test.afterAll(async () => {
  await publisherBrowser?.close();
});

async function startTestStream(page: Page) {
  await page.getByRole("button", { name: "Transmitir (teste)" }).click();
  await page.getByLabel("Padrão de teste").check();
  await page.getByRole("button", { name: "Iniciar" }).click();
  await expect(page.getByRole("button", { name: "Parar transmissão" })).toBeVisible({ timeout: 20_000 });
}

const videoWidth = (page: Page, nth = 0) =>
  page
    .locator("video")
    .nth(nth)
    .evaluate((v: HTMLVideoElement) => v.videoWidth);

function tileOf(page: Page, nick: string) {
  return page.locator("div.group", { hasText: nick });
}

test("assiste em 720p e troca para 360p", async ({ browser }) => {
  const a = await person(publisherBrowser);
  const b = await person(browser);
  const url = await createRoom(a.page, "Transmissão", "ana");
  await startTestStream(a.page);

  await joinRoom(b.page, url, "bia");
  await b.page.locator("[data-member]", { hasText: "ana" }).click();
  await expect.poll(() => videoWidth(b.page), { timeout: 20_000 }).toBe(1280);
  await expect(a.page.locator("[data-member]", { hasText: "ana" }).locator("[data-viewers]")).toHaveText("👁 1");

  await b.page.locator('input[name="forceLow"]').check();
  await expect.poll(() => videoWidth(b.page), { timeout: 15_000 }).toBe(640);
  await expect(b.page.locator("[data-layer]")).toHaveText("360p");
});

test("grade com duas transmissões fica em 360p", async ({ browser }) => {
  const a = await person(publisherBrowser);
  const b = await person(publisherBrowser);
  const c = await person(browser);
  const url = await createRoom(a.page, "Grade", "ana");
  await joinRoom(b.page, url, "bia");
  await expect(b.page.locator("[data-member]", { hasText: "bia" })).toBeVisible();
  await startTestStream(a.page);
  await startTestStream(b.page);

  await joinRoom(c.page, url, "cau");
  await c.page.locator("[data-member]", { hasText: "ana" }).click();
  await c.page.locator("[data-member]", { hasText: "bia" }).click();
  await expect(c.page.locator("video")).toHaveCount(2);
  await expect.poll(() => videoWidth(c.page, 0), { timeout: 20_000 }).toBe(640);
  await expect.poll(() => videoWidth(c.page, 1), { timeout: 20_000 }).toBe(640);

  await tileOf(c.page, "bia").getByRole("button", { name: "Fechar" }).click();
  await expect(c.page.locator("video")).toHaveCount(1);
  await expect.poll(() => videoWidth(c.page, 0), { timeout: 15_000 }).toBe(1280);
});

test("fim da transmissão avisa quem assiste", async ({ browser }) => {
  const a = await person(publisherBrowser);
  const b = await person(browser);
  const url = await createRoom(a.page, "Fim", "ana");
  await startTestStream(a.page);
  await joinRoom(b.page, url, "bia");
  await b.page.locator("[data-member]", { hasText: "ana" }).click();
  await expect.poll(() => videoWidth(b.page), { timeout: 20_000 }).toBe(1280);

  await a.page.getByRole("button", { name: "Parar transmissão" }).click();
  await expect(b.page.getByText("A transmissão terminou")).toBeVisible();
  await expect(b.page.locator("video")).toHaveCount(0);
  await expect(b.page.locator("[data-member]", { hasText: "ana" }).locator("[data-viewers]")).toHaveCount(0);
});

test("dono encerra transmissão de outro", async ({ browser }) => {
  const a = await person(browser);
  const b = await person(publisherBrowser);
  const url = await createRoom(a.page, "Moderada", "ana");
  await joinRoom(b.page, url, "bia");
  await expect(b.page.locator("[data-member]", { hasText: "bia" })).toBeVisible();
  await startTestStream(b.page);

  const row = a.page.locator("[data-member]", { hasText: "bia" });
  await expect(row).toContainText("🔴");
  await row.click({ button: "right" });
  await a.page.getByRole("menuitem", { name: "Encerrar transmissão" }).click();
  await expect(b.page.getByText("O dono encerrou sua transmissão")).toBeVisible();
  await expect(b.page.getByRole("button", { name: "Transmitir (teste)" })).toBeVisible();
});
