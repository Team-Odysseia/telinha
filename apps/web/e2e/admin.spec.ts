import { expect, test, type Page } from "@playwright/test";
import { createRoom, joinRoom, person } from "./helpers";

async function adminLogin(page: Page) {
  await page.goto("/admin");
  await page.fill('input[name="secret"]', "segredo-e2e");
  await page.getByRole("button", { name: "Entrar" }).click();
  await expect(page.getByText("Consumo do mês")).toBeVisible();
}

test("admin apaga uma sala e quem está nela é avisado", async ({ browser }) => {
  const a = await person(browser);
  const admin = await person(browser);
  await createRoom(a.page, "Apagável", "ana");
  await adminLogin(admin.page);
  const room = admin.page.locator("div.rounded-xl", { hasText: "Apagável" });
  await expect(room).toBeVisible();
  admin.page.once("dialog", (d) => d.accept());
  await room.getByRole("button", { name: "Apagar sala" }).click();
  await expect(a.page.getByText("Essa sala foi apagada pelo administrador")).toBeVisible();
});

test("ban global tira a pessoa e impede de voltar", async ({ browser }) => {
  const a = await person(browser);
  const b = await person(browser);
  const admin = await person(browser);
  const url = await createRoom(a.page, "Banimento", "ana");
  await joinRoom(b.page, url, "zezinho");
  await expect(b.page.locator("[data-member]", { hasText: "zezinho" })).toBeVisible();

  await adminLogin(admin.page);
  const row = admin.page.locator("li", { hasText: "zezinho" });
  await row.getByRole("button", { name: "Banir global…" }).click();
  await admin.page.getByRole("button", { name: "Confirmar ban" }).click();

  await expect(b.page.getByText("Você foi banido desta sala")).toBeVisible();
  await b.page.goto(url);
  await expect(b.page.getByText("Você está banido desta sala")).toBeVisible();
  await expect(admin.page.getByText("Bans globais (1)")).toBeVisible();
  await admin.page.getByRole("button", { name: "Remover" }).click();
  await expect(admin.page.getByText("Bans globais (0)")).toBeVisible();
});

test("segredo errado não entra no painel", async ({ page }) => {
  await page.goto("/admin");
  await page.fill('input[name="secret"]', "errado");
  await page.getByRole("button", { name: "Entrar" }).click();
  await expect(page.getByText("Segredo incorreto")).toBeVisible();
});
