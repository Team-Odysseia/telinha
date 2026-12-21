import { expect, test, type Browser, type Page } from "@playwright/test";

async function person(browser: Browser) {
  const ctx = await browser.newContext();
  return { ctx, page: await ctx.newPage() };
}

async function createRoom(page: Page, name: string, nick: string, password = "") {
  await page.goto("/");
  await page.fill('input[name="name"]', name);
  await page.fill('input[name="nickname"]', nick);
  if (password) await page.fill('input[name="password"]', password);
  await page.getByRole("button", { name: "Criar sala" }).click();
  await expect(page).toHaveURL(/\/l\/[A-Z2-9]{8}$/);
  await expect(page.locator('[data-member]', { hasText: nick })).toBeVisible();
  return page.url();
}

async function joinRoom(page: Page, url: string, nick: string, password?: string) {
  await page.goto(url);
  await page.fill('input[name="nickname"]', nick);
  if (password !== undefined) await page.fill('input[name="password"]', password);
  await page.getByRole("button", { name: "Entrar" }).click();
}

test("cria sala e outra pessoa entra pelo link", async ({ browser }) => {
  const a = await person(browser);
  const b = await person(browser);
  const url = await createRoom(a.page, "Teste", "ana");

  await joinRoom(b.page, url, "bia");
  await expect(b.page.locator('[data-member]', { hasText: "bia" })).toContainText("(você)");
  await expect(b.page.locator('[data-member]', { hasText: "ana" })).toContainText("👑");
  await expect(a.page.locator('[data-member]', { hasText: "bia" })).toBeVisible();
});

test("sala com senha", async ({ browser }) => {
  const a = await person(browser);
  const b = await person(browser);
  const url = await createRoom(a.page, "Secreta", "ana", "segredo");

  await joinRoom(b.page, url, "bia", "errada");
  await expect(b.page.getByText("Senha incorreta.")).toBeVisible();
  await expect(b.page.locator('input[name="password"]')).toHaveValue("errada");

  await b.page.fill('input[name="password"]', "segredo");
  await b.page.getByRole("button", { name: "Entrar" }).click();
  await expect(b.page.locator('[data-member]', { hasText: "bia" })).toBeVisible();
});

test("dono expulsa", async ({ browser }) => {
  const a = await person(browser);
  const b = await person(browser);
  const url = await createRoom(a.page, "Moderada", "ana");
  await joinRoom(b.page, url, "bia");
  await expect(a.page.locator('[data-member]', { hasText: "bia" })).toBeVisible();

  await a.page.locator('[data-member]', { hasText: "bia" }).click({ button: "right" });
  await a.page.getByRole("menuitem", { name: "Expulsar" }).click();

  await expect(b.page.getByText("Você foi expulso da sala")).toBeVisible();
  await expect(a.page.locator('[data-member]', { hasText: "bia" })).toHaveCount(0);
});

test("link de sala morta", async ({ browser }) => {
  const a = await person(browser);
  const b = await person(browser);
  const url = await createRoom(a.page, "Efêmera", "ana");
  await a.page.goto("/");
  await a.page.waitForTimeout(3000);

  await b.page.goto(url);
  await expect(b.page.getByText("Essa sala não existe mais")).toBeVisible();
});

test("outra aba não entra em loop", async ({ browser }) => {
  const a = await person(browser);
  const url = await createRoom(a.page, "Abas", "ana");

  const tab2 = await a.ctx.newPage();
  await tab2.goto(url);
  await expect(tab2.locator('[data-member]', { hasText: "ana" })).toBeVisible();

  await expect(a.page.getByText("Você abriu esta sala em outra aba")).toBeVisible();
  await a.page.waitForTimeout(3000);
  await expect(a.page.getByText("Você abriu esta sala em outra aba")).toBeVisible();
  await expect(tab2.locator('[data-member]', { hasText: "ana" })).toBeVisible();
});

test("F5 em sala com senha não pede a senha de novo", async ({ browser }) => {
  const a = await person(browser);
  const b = await person(browser);
  const url = await createRoom(a.page, "Recarrega", "ana", "segredo");
  await joinRoom(b.page, url, "bia", "segredo");
  await expect(b.page.locator('[data-member]', { hasText: "bia" })).toBeVisible();

  await b.page.reload();
  await expect(b.page.locator('[data-member]', { hasText: "bia" })).toContainText("(você)");
  await expect(b.page.locator('input[name="password"]')).toHaveCount(0);
});
