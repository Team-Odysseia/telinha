# Deploy do Telinha

Três peças:

| Peça | Onde | Endereço sugerido |
|---|---|---|
| Backend (Go) + Postgres 18 | Railway | `api.telinha.odysseia.dev` |
| Site (Vue) | Cloudflare Pages | `telinha.odysseia.dev` |
| Vídeo | Cloudflare Realtime (já configurado) | — |

## 1. Railway: banco

1. Crie um projeto no Railway → **New → Database → PostgreSQL**.
2. No serviço do banco, em **Settings → Source → Image**, troque para
   `ghcr.io/railwayapp-templates/postgres-ssl:18` (o Telinha usa `uuidv7()`, que só existe no 18).

## 2. Railway: backend

1. **New → GitHub Repo → Team-Odysseia/telinha**.
2. Em **Settings**:
   - **Source → Branch:** `main` (só o merge da `dev` publica)
   - **Root Directory:** `apps/server`
   - **Config file path:** `/apps/server/railway.json` (já define Dockerfile, healthcheck em `/healthz` e 1 réplica)
3. Em **Variables** (copie os valores do seu `apps/server/.env` local):

   ```
   DATABASE_URL=${{Postgres.DATABASE_URL}}
   ALLOWED_ORIGINS=https://telinha.odysseia.dev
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
   MEMBER_GRACE=15s            # refresh/queda: tempo que o membro (e a transmissão do app) espera voltar
   ```

   Consumo: o 720p vai a até 3,5 Mbps no modo "Movimento" (era 2 Mbps), ou ~1,6 GB por espectador-hora no
   pior caso; com a tela parada cai bastante. Com `BUDGET_FREE_GB=1000` isso dá ~600 espectador-horas de ação
   por mês antes da trava (eram ~1100 com 2 Mbps).

   O Railway define `PORT` sozinho.
4. Em **Settings → Networking → Custom Domain**, adicione `api.telinha.odysseia.dev`.
   O Railway mostra um CNAME: crie-o na Cloudflare (DNS) **com a nuvem cinza (DNS only)**.
   Assim o Railway vê o IP real de quem acessa (`X-Real-IP`).
5. Ainda em Networking, **remova o domínio `*.up.railway.app`** gerado: com ele, dá para
   acessar o backend por fora do domínio próprio.

## 3. Site

**Em uso: Vercel** (decisão do usuário em 2026-12-29). Projeto com **Root Directory** `apps/web` e branch de
produção `main`; variáveis `VITE_API_URL=https://api.telinha.odysseia.dev` e `VITE_DEV_PUBLISH=false`; domínio
`telinha.odysseia.dev`. O `apps/web/vercel.json` manda toda rota para o `index.html` (sem isso, abrir
`/l/CODIGO` direto dá 404) e define os cabeçalhos de segurança.

Alternativa (não usada): Cloudflare Pages, abaixo.

### Cloudflare Pages

1. **Workers & Pages → Create → Pages → Connect to Git → Team-Odysseia/telinha**.
2. Configuração de build (**Production branch:** `main`; em **Preview deployments**, deixe só a `dev` ou desligue):
   - **Framework preset:** None
   - **Build command:** `npx -y pnpm@12.30.1 install --frozen-lockfile && npx -y pnpm@12.30.1 --filter @telinha/web build`
   - **Build output directory:** `apps/web/dist`
3. **Environment variables (Production):**

   ```
   VITE_API_URL=https://api.telinha.odysseia.dev
   VITE_DEV_PUBLISH=false
   NODE_VERSION=22
   SKIP_DEPENDENCY_INSTALL=1
   VITE_APP_DOWNLOAD_URL=https://telinha.odysseia.dev/baixar
   ```

4. **Custom domains → `telinha.odysseia.dev`** (a Cloudflare cria o DNS sozinha).

Rotas como `/l/ABCD2345` e `/admin` funcionam porque o Pages trata o projeto como SPA
(não há `404.html`).

## 4. Conferir

- `https://api.telinha.odysseia.dev/healthz` responde `ok`.
- Abra o site, crie uma sala, entre pelo link noutro navegador.
- `https://telinha.odysseia.dev/admin` com o `ADMIN_SECRET`: consumo do mês e a sala aparecem;
  o IP mostrado deve ser o seu IP real, não um IP do Railway.

## 5. GitHub

- **Settings → Secrets and variables → Actions → Variables:** `TELINHA_API_URL=https://api.telinha.odysseia.dev`
  (o CI embute esse endereço no app do Windows).
- Depois do primeiro merge: **Settings → Branches → proteger a `main`** (só entra por PR).

## Fluxo

Trabalho vai para a branch `dev`; PR `dev` → `main` quando estiver testado. O merge na `main` publica o backend
(Railway), o site (Pages) e, se o app mudou, a release do Windows.
