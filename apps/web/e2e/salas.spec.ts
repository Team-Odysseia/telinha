import { expect, test } from "@playwright/test";
import { createRoom, joinRoom, person } from "./helpers";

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

test("dono bloqueia e desbloqueia quem transmite", async ({ browser }) => {
  const a = await person(browser);
  const b = await person(browser);
  const url = await createRoom(a.page, "Bloqueio", "ana");
  await joinRoom(b.page, url, "bia");
  await expect(b.page.getByRole("button", { name: "Transmitir", exact: true })).toBeVisible();

  await a.page.locator("[data-member]", { hasText: "bia" }).click({ button: "right" });
  await a.page.getByRole("menuitem", { name: "Bloquear de transmitir" }).click();
  await expect(b.page.locator('[data-test="share-blocked"]')).toHaveText("Sem permissão para transmitir");

  await a.page.locator("[data-member]", { hasText: "bia" }).click({ button: "right" });
  await a.page.getByRole("menuitem", { name: "Desbloquear" }).click();
  await expect(b.page.getByRole("button", { name: "Transmitir", exact: true })).toBeVisible();
});

test("sala criada no modo lista de liberação", async ({ browser }) => {
  const a = await person(browser);
  const b = await person(browser);
  const url = await createRoom(a.page, "Liberação", "ana", "", true);
  await joinRoom(b.page, url, "bia");
  await expect(b.page.locator('[data-test="share-blocked"]')).toHaveText("Sem permissão para transmitir");

  await a.page.locator("[data-member]", { hasText: "bia" }).click({ button: "right" });
  await a.page.getByRole("menuitem", { name: "Liberar para transmitir" }).click();
  await expect(b.page.getByRole("button", { name: "Transmitir", exact: true })).toBeVisible();
});

test("link de sala morta", async ({ browser }) => {
  const a = await person(browser);
  const b = await person(browser);
  const url = await createRoom(a.page, "Efêmera", "ana");
  // goto recarrega a página (como fechar a aba): a sala morre depois da tolerância
  // do membro (MEMBER_GRACE 2 s) mais a da sala vazia (LOBBY_EMPTY_GRACE 2 s).
  await a.page.goto("/");
  await a.page.waitForTimeout(5000);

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

test("home: entra pelo código digitado e pelo link colado", async ({ browser }) => {
  const a = await person(browser);
  const b = await person(browser);
  const url = await createRoom(a.page, "Convite", "ana");
  const code = url.split("/l/")[1]!;

  // Código em minúsculas e com hífen.
  await b.page.goto("/");
  await b.page.fill('input[name="invite"]', `${code.slice(0, 4).toLowerCase()}-${code.slice(4).toLowerCase()}`);
  await b.page.getByRole("button", { name: "Entrar", exact: true }).click();
  await expect(b.page).toHaveURL(new RegExp(`/l/${code}$`));
  await b.page.fill('input[name="nickname"]', "bia");
  await b.page.getByRole("button", { name: "Entrar" }).click();
  await expect(b.page.locator("[data-member]", { hasText: "bia" })).toContainText("(você)");

  // Link inteiro colado.
  const c = await person(browser);
  await c.page.goto("/");
  await c.page.fill('input[name="invite"]', url);
  await c.page.getByRole("button", { name: "Entrar", exact: true }).click();
  await expect(c.page).toHaveURL(new RegExp(`/l/${code}$`));

  // Inválido: erro e continua na home.
  await c.page.goto("/");
  await c.page.fill('input[name="invite"]', "ABC");
  await c.page.getByRole("button", { name: "Entrar", exact: true }).click();
  await expect(c.page.locator('[data-test="invite-error"]')).toBeVisible();
  await expect(c.page).toHaveURL(/\/$/);
});

test("rodapé mostra a versão do site", async ({ browser }) => {
  const a = await person(browser);
  await a.page.goto("/");
  await expect(a.page.locator('[data-test="versions"]')).toContainText(/Site \S+/);
});
