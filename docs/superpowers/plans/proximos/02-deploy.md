# 02 — Deploy (Railway + Cloudflare Pages)

**Guia passo a passo já pronto:** `docs/deploy.md`. Arquivos: `apps/server/railway.json`,
`apps/web/public/_headers`, avisos de config em `cmd/telinha/main.go`.

## Precisa do usuário

- Login no Railway e na Cloudflare (dashboard, ou instalar `railway` CLI / `wrangler` — **perguntar antes de instalar**).
- Domínio e subdomínios finais.
- Decisão sobre `DEV_BROWSER_PUBLISH` em produção.

## Tarefas

- [ ] Railway: Postgres com a imagem `ghcr.io/railwayapp-templates/postgres-ssl:18`; serviço do backend
      (root `apps/server`, config `/apps/server/railway.json`); variáveis do guia; **novo** `ADMIN_SECRET`
      (`openssl rand -base64 32`), não reaproveitar o local.
- [ ] DNS: `api.telinha.<dominio>` CNAME para o Railway **DNS only (nuvem cinza)**; remover o domínio
      `*.up.railway.app`; `CLIENT_IP_HEADER=X-Real-IP`.
- [ ] **Verificar o IP real**: o fórum do Railway diverge sobre o `X-Real-IP` ser sobrescrito. Com o deploy no ar,
      mandar uma requisição com `X-Real-IP: 1.2.3.4` falso e conferir no `/admin` que aparece o IP verdadeiro.
      Se aparecer o falso, trocar para o último item do `X-Forwarded-For` (o `ClientIP` já trata) e repetir.
- [ ] Cloudflare Pages: build `npx -y pnpm@12.30.1 install --frozen-lockfile && npx -y pnpm@12.30.1 --filter @telinha/web build`,
      saída `apps/web/dist`, variáveis `VITE_API_URL`, `VITE_DEV_PUBLISH=false`, `NODE_VERSION=22`,
      `SKIP_DEPENDENCY_INSTALL=1`, `VITE_APP_DOWNLOAD_URL` (página de download do app, ver 07).
- [ ] Alerta de gasto na Cloudflare (Billing → Notificações, ~US$ 1).
- [ ] Smoke test: `/healthz`; criar sala; entrar por outro navegador; `/admin` com consumo e IP certos;
      parear o app e transmitir.
- [ ] Build do app para produção: `TELINHA_API_URL=https://api.telinha.<dominio> just desktop-build`
      (o `build.rs` embute o endereço; sem a variável usa `apps/desktop/.env`).
- [ ] Ligar o CI: depois do `gh auth refresh -h github.com -s workflow`, mover `ci/server.yml` para
      `.github/workflows/` (Go + Postgres via testcontainers); acrescentar job do site (vitest + build).
- [ ] Depois do primeiro deploy funcional: criar a branch `dev`, proteger a `main`; dali em diante tudo vai para
      `dev` e entra na `main` por merge (o deploy sai da `main`).
- [ ] Backlog que pertence ao deploy: M-8 (validar `BUDGET_LOCK_GB` ≤ `BUDGET_FREE_GB` no boot).
