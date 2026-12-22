# Deploy do Telinha

Três peças:

| Peça | Onde | Endereço sugerido |
|---|---|---|
| Backend (Go) + Postgres 18 | Railway | `api.telinha.<seu-dominio>` |
| Site (Vue) | Cloudflare Pages | `telinha.<seu-dominio>` |
| Vídeo | Cloudflare Realtime (já configurado) | — |

## 1. Railway: banco

1. Crie um projeto no Railway → **New → Database → PostgreSQL**.
2. No serviço do banco, em **Settings → Source → Image**, troque para
   `ghcr.io/railwayapp-templates/postgres-ssl:18` (o Telinha usa `uuidv7()`, que só existe no 18).

## 2. Railway: backend

1. **New → GitHub Repo → Team-Odysseia/telinha**.
2. Em **Settings**:
   - **Root Directory:** `apps/server`
   - **Config file path:** `/apps/server/railway.json` (já define Dockerfile, healthcheck em `/healthz` e 1 réplica)
3. Em **Variables** (copie os valores do seu `apps/server/.env` local):

   ```
   DATABASE_URL=${{Postgres.DATABASE_URL}}
   ALLOWED_ORIGINS=https://telinha.<seu-dominio>
   CLIENT_IP_HEADER=X-Real-IP
   CLOUDFLARE_REALTIME_APP_ID=...
   CLOUDFLARE_REALTIME_APP_TOKEN=...
   CLOUDFLARE_TURN_KEY_ID=...
   CLOUDFLARE_TURN_KEY_API_TOKEN=...
   ADMIN_SECRET=...            # gere um novo: openssl rand -base64 32
   BUDGET_FREE_GB=1000
   BUDGET_LOCK_GB=900
   BUDGET_WARN_PERCENT=75
   DEV_BROWSER_PUBLISH=false
   ```

   O Railway define `PORT` sozinho.
4. Em **Settings → Networking → Custom Domain**, adicione `api.telinha.<seu-dominio>`.
   O Railway mostra um CNAME: crie-o na Cloudflare (DNS) **com a nuvem cinza (DNS only)**.
   Assim o Railway vê o IP real de quem acessa (`X-Real-IP`).
5. Ainda em Networking, **remova o domínio `*.up.railway.app`** gerado: com ele, dá para
   acessar o backend por fora do domínio próprio.

## 3. Cloudflare Pages: site

1. **Workers & Pages → Create → Pages → Connect to Git → Team-Odysseia/telinha**.
2. Configuração de build:
   - **Framework preset:** None
   - **Build command:** `npx -y pnpm@12.30.1 install --frozen-lockfile && npx -y pnpm@12.30.1 --filter @telinha/web build`
   - **Build output directory:** `apps/web/dist`
3. **Environment variables (Production):**

   ```
   VITE_API_URL=https://api.telinha.<seu-dominio>
   VITE_DEV_PUBLISH=false
   NODE_VERSION=22
   SKIP_DEPENDENCY_INSTALL=1
   ```

4. **Custom domains → `telinha.<seu-dominio>`** (a Cloudflare cria o DNS sozinha).

Rotas como `/l/ABCD2345` e `/admin` funcionam porque o Pages trata o projeto como SPA
(não há `404.html`).

## 4. Conferir

- `https://api.telinha.<seu-dominio>/healthz` responde `ok`.
- Abra o site, crie uma sala, entre pelo link noutro navegador.
- `https://telinha.<seu-dominio>/admin` com o `ADMIN_SECRET`: consumo do mês e a sala aparecem;
  o IP mostrado deve ser o seu IP real, não um IP do Railway.

## Depois do primeiro deploy

O fluxo de git muda: trabalho vai para a branch `dev` e só entra na `main` (que faz deploy) por merge.
