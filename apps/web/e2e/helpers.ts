import { expect, type Browser, type Page } from "@playwright/test";

export async function person(browser: Browser) {
  const ctx = await browser.newContext();
  return { ctx, page: await ctx.newPage() };
}

export async function createRoom(page: Page, name: string, nick: string, password = "", permitted = false) {
  await page.goto("/");
  await page.fill('input[name="name"]', name);
  await page.fill('input[name="nickname"]', nick);
  if (password) await page.fill('input[name="password"]', password);
  if (permitted) await page.getByLabel("Só você (você libera quem quiser)").check();
  await page.getByRole("button", { name: "Criar sala" }).click();
  await expect(page).toHaveURL(/\/l\/[A-Z2-9]{8}$/);
  await expect(page.locator("[data-member]", { hasText: nick })).toBeVisible();
  return page.url();
}

export async function joinRoom(page: Page, url: string, nick: string, password?: string) {
  await page.goto(url);
  await page.fill('input[name="nickname"]', nick);
  if (password !== undefined) await page.fill('input[name="password"]', password);
  await page.getByRole("button", { name: "Entrar" }).click();
}
