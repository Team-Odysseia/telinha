# Plano 3a: Site das Salas (sem mídia) — Plano de Implementação

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Construir o site Vue onde a pessoa cria uma sala, entra por link (com nickname e senha quando houver), vê quem está na sala em tempo real e, se for dono, modera. O site conversa com o backend do Plano 1. Assistir transmissões fica para o Plano 3b, depois da mídia.

**Architecture:**
- `apps/web` é um app Vite + Vue 3 + TypeScript.
- O estado da sala vive num store Pinia que aplica os envelopes do WebSocket (um reducer puro, fácil de testar).
- A conexão fica numa classe `RoomSocket`, que cuida de entrar, reconectar e decidir quando **não** reconectar (expulso, banido, substituído ou falha de entrada).
- A identidade do dispositivo é um token em `localStorage`.
- Testes:
  - **Vitest** para a lógica: token, API, reducer e política de reconexão.
  - **Playwright** em Chrome e Firefox, contra o backend real: Postgres via `docker compose` e servidor Go.

**Tech Stack:** Vue 3.5, Vite 8, TypeScript, Pinia, Vue Router, Tailwind CSS v4 (`@tailwindcss/vite`), Reka UI (Dialog, ContextMenu, Toast), VueUse, Vitest + jsdom, Playwright, pnpm workspaces, `@telinha/protocol` (tipos gerados pelo Plano 1).

**Spec:** `docs/superpowers/specs/2026-12-21-telinha-design.md` (seções 5.1, 5.2, 5.4 e 8). O protocolo vem de `apps/server/internal/protocol/protocol.go`, com os tipos TS em `packages/protocol/src/index.ts`.

## Global Constraints

- **Interface:** toda em PT-BR. Tema escuro próprio, sem copiar a marca, as cores exatas ou os ícones do Discord. Sem i18n.
- **Só Chrome e Firefox** precisam funcionar. Os testes E2E rodam nos dois.
- **Backend (Plano 1):**
  - `POST /api/lobbies {name, password?, nickname, deviceToken}` → `201 {code}`.
  - `GET /api/lobbies/{code}` → `{code, name, hasPassword}` ou `404 {error:"lobby_not_found"}`.
  - `WS /ws`: a primeira mensagem é `join`. Os envelopes têm o formato `{type, payload}`.
- **Códigos de fechamento do WebSocket:**
  - 4000: tempo de entrada esgotado. Reconecta.
  - 4001: entrada recusada (o `error` chega antes). Não reconecta.
  - 4002: removido (`removed{reason}` chega antes). Não reconecta.
  - Qualquer outro código: reconecta com backoff de 1 s, 2 s, 4 s e 8 s, depois a cada 10 s. Reconectar em até 60 s mantém a sala e dispensa a senha.
- **Token do dispositivo:** chave `telinha.deviceToken` no `localStorage`. São 32 bytes de `crypto.getRandomValues` em base64url, sem padding, criados uma vez.
- **Nickname:** lembrado em `telinha.nickname`. De 1 a 24 caracteres depois do trim, validado no cliente antes de enviar.
- **Senha:** nunca vai em URL nem em `localStorage`. Só fica em memória durante a tentativa de entrar.
- **Link da sala:** `${origin}/l/${code}`.
- **Configuração:** a URL do backend vem de `VITE_API_URL` (por exemplo `http://localhost:8080`). A URL do WebSocket é derivada dela (`http` → `ws`, `https` → `wss`) mais `/ws`.
- **Trocar a senha:** o site sempre envia `{"password": "<nova>"}` ou `{"password": null}` explicitamente. Nunca envia `{}`, que remove a senha.
- **Assistir fica para o Plano 3b.** A área central mostra um placeholder ("Ninguém transmitindo ainda").

## Review Focus

1. **Duas abas da mesma pessoa:** a aba antiga recebe `removed{replaced}` e mostra "Você abriu esta sala em outra aba", **sem reconectar**. Se reconectasse, as abas ficariam se derrubando em loop. Teste na Task 3.
2. **Queda de rede curta:** um fechamento 1006 reconecta sozinho e volta à sala sem pedir a senha. Teste na Task 3.
3. **Link de sala que não existe mais:** a tela mostra "Essa sala não existe mais" com um botão para criar outra. Não fica carregando para sempre. Teste nas Tasks 4 e 6.
4. **Senha errada:** a mensagem aparece, o campo continua preenchido para corrigir, e o `rate_limited` mostra "Muitas tentativas, espere alguns minutos". Teste na Task 6.
5. **Nickname inválido** (vazio, só espaços, 25 caracteres): o formulário bloqueia antes de enviar. Teste na Task 2.

---

## Estrutura de arquivos

```
docker-compose.yml                     # postgres:18 para desenvolvimento e E2E
justfile                               # atalhos: db, server, web, test, e2e
apps/web/
  package.json, vite.config.ts, tsconfig.json, index.html, .env.example
  playwright.config.ts
  src/main.ts, src/App.vue, src/router.ts, src/style.css
  src/lib/device.ts                    # token do dispositivo e nickname
  src/lib/api.ts                       # createLobby, getLobby
  src/lib/roomSocket.ts                # conexão, entrada e reconexão
  src/stores/room.ts                   # estado da sala (reducer + ações)
  src/views/HomeView.vue               # criar sala
  src/views/LobbyView.vue              # entrar e ver a sala
  src/components/JoinForm.vue          # nickname e senha
  src/components/MemberList.vue        # lista e menu do dono
  src/components/LobbySettingsDialog.vue
  src/components/StagePlaceholder.vue
  src/components/ToastHost.vue
  src/lib/*.test.ts, src/stores/*.test.ts
  e2e/salas.spec.ts
```

---

### Task 1: Esqueleto do site, docker compose e justfile

**Files:**
- Create: `docker-compose.yml`, `justfile`, `apps/web/package.json`, `apps/web/vite.config.ts`, `apps/web/tsconfig.json`, `apps/web/index.html`, `apps/web/.env.example`, `apps/web/src/main.ts`, `apps/web/src/App.vue`, `apps/web/src/router.ts`, `apps/web/src/style.css`
- Test: `apps/web/src/router.test.ts`

**Interfaces:**
- Produces:
  - **Rotas:** `/` → `HomeView`, `/l/:code` → `LobbyView`, e qualquer outra → redireciona para `/`.
  - `createAppRouter(history?)` em `router.ts`, para os testes usarem `createMemoryHistory()`.
  - **`docker-compose.yml`:** serviço `db` com `postgres:18`, usuário, senha e banco `telinha`, porta `5432` e volume nomeado `telinha-db`. Isso bate com o `DATABASE_URL` do `.env.example` do servidor.
  - **`justfile`:**
    - `db` (`docker compose up -d db`)
    - `server` (`cd apps/server && go run ./cmd/telinha`)
    - `web` (`pnpm --filter @telinha/web dev`)
    - `test` (`go test` mais o `vitest run`)
    - `e2e` (Playwright)
  - **`apps/web/package.json`:**
    - `name: "@telinha/web"`.
    - Dependências: `@telinha/protocol: "workspace:*"`, mais Vue, Pinia, Vue Router, Reka UI e VueUse.
    - Dependências de desenvolvimento: Vite, `@vitejs/plugin-vue`, TypeScript, `vue-tsc`, Tailwind, `@tailwindcss/vite`, Vitest, jsdom, `@vue/test-utils` e `@playwright/test`.
    - Scripts: `dev`, `build` (`vue-tsc --noEmit && vite build`), `test` (`vitest run`) e `e2e` (`playwright test`).
  - **Servidor de dev:** porta 5173. `.env.example` com `VITE_API_URL=http://localhost:8080`.

- [ ] **Step 1: Escrever o teste que falha.** `router.test.ts`:
  - `/` resolve para a rota `home`.
  - `/l/ABCD2345` resolve para `lobby` com `params.code === "ABCD2345"`.
  - `/qualquer` redireciona para `/`.
- [ ] **Step 2: Rodar e ver falhar.** `pnpm --filter @telinha/web test`
- [ ] **Step 3: Implementar** o esqueleto. Rodar `pnpm install` na raiz. `App.vue` só tem `<RouterView/>` e `<ToastHost/>`; o ToastHost pode ficar vazio nesta task. O `style.css` importa o Tailwind e define as cores do tema escuro.
- [ ] **Step 4: Rodar e ver passar.** Os testes passam, `pnpm --filter @telinha/web build` termina sem erro de tipo, e `docker compose config` valida.
- [ ] **Step 5: Commit.** `git commit -m "feat(web): esqueleto do site, compose e justfile"`

---

### Task 2: Identidade do dispositivo e cliente da API

**Files:**
- Create: `apps/web/src/lib/device.ts`, `apps/web/src/lib/api.ts`
- Test: `apps/web/src/lib/device.test.ts`, `apps/web/src/lib/api.test.ts`

**Interfaces:**
- Produces:
  - **`device.ts`:**
    - `getDeviceToken(): string`: cria o token e guarda, ou devolve o já guardado.
    - `getNickname(): string`
    - `setNickname(n: string): void`
    - `validateNickname(n: string): string | null`: devolve a mensagem de erro em PT-BR, ou `null` se for válido. A regra é trim e de 1 a 24 caracteres (contados como code points), sem caracteres de controle.
  - **`api.ts`:**
    - `apiBase(): string` (de `import.meta.env.VITE_API_URL`) e `wsUrl(): string`.
    - `class ApiError extends Error { code: string; status: number }`.
    - `createLobby(input: {name: string; nickname: string; password?: string}): Promise<string>`: injeta o `deviceToken` e devolve o `code`.
    - `getLobby(code: string): Promise<{code: string; name: string; hasPassword: boolean}>`. Um 404 vira `ApiError{code:"lobby_not_found"}`.

- [ ] **Step 1: Escrever os testes que falham.**
  - `getDeviceToken`: chamado duas vezes, devolve o mesmo valor. Tem 43 caracteres, só `[A-Za-z0-9_-]`, e fica em `localStorage["telinha.deviceToken"]`.
  - `validateNickname`:
    - `""`, `"   "` e 25×`"a"` devolvem erro;
    - `"  ana "` devolve `null`;
    - 24 emojis devolvem `null`.
  - **`createLobby`, com `fetch` mockado:**
    - Faz `POST ${VITE_API_URL}/api/lobbies` com o corpo contendo `deviceToken`.
    - Um 201 resolve para o `code`.
    - Um 429 rejeita com `ApiError{code:"rate_limited", status:429}`.
  - **`getLobby`:** um 404 rejeita com `code:"lobby_not_found"`.
  - **`wsUrl`:** com `VITE_API_URL=https://api.x.com`, devolve `wss://api.x.com/ws`.
- [ ] **Step 2: Rodar e ver falhar.**
- [ ] **Step 3: Implementar.**
- [ ] **Step 4: Rodar e ver passar.**
- [ ] **Step 5: Commit.** `git commit -m "feat(web): identidade do dispositivo e cliente da API"`

---

### Task 3: RoomSocket: entrar, eventos e reconexão

**Files:**
- Create: `apps/web/src/lib/roomSocket.ts`
- Test: `apps/web/src/lib/roomSocket.test.ts`

**Interfaces:**
- Consumes: `wsUrl()`, `getDeviceToken()` e os tipos de `@telinha/protocol` (`Envelope`, `JoinRequest`, `Error`, `Removed`).
- Produces:
  - `type SocketStatus = "connecting" | "open" | "reconnecting" | "closed"`.
  - `type EndReason = {kind: "join_failed"; error: Error} | {kind: "removed"; reason: string} | {kind: "closed_by_user"}`.
  - **`class RoomSocket`:**
    - `constructor(opts: {code: string; nickname: string; password?: string; WebSocketImpl?: typeof WebSocket; backoffMs?: number[]})`.
    - `onEnvelope(cb: (e: Envelope) => void)`, `onStatus(cb: (s: SocketStatus) => void)` e `onEnd(cb: (r: EndReason) => void)`.
    - `connect(): void`, `send(type: string, payload?: unknown): void` e `close(): void`.
  - **Comportamento:**
    - Ao abrir, envia `join` com code, nickname, deviceToken e password.
    - Chegou um `error` antes de `room_state` → guarda esse erro e, quando a conexão fechar com 4001, emite `onEnd({kind:"join_failed", error})`.
    - Chegou um `removed` → guarda o motivo e, no fechamento 4002, emite `onEnd({kind:"removed", reason})`.
    - Fechamento 4000 ou qualquer outro código que não seja 4001 nem 4002 → status `reconnecting`, e reconecta seguindo `backoffMs` (padrão `[1000,2000,4000,8000,10000]`, repetindo o último).
    - Ao reconectar, **não reenvia a senha**: o backend dispensa a senha em até 60 s. Se vier `password_required`, termina como `join_failed`, e a tela pede a senha de novo.
    - `close()` não reconecta e emite `closed_by_user`.
    - Um `room_state` zera o contador de backoff.

- [ ] **Step 1: Escrever os testes que falham**, com uma classe `FakeWebSocket` controlável e `vi.useFakeTimers()`:
  - `TestSendsJoinOnOpen`: o primeiro envio é `{type:"join", payload:{lobbyCode, nickname, deviceToken, password}}`.
  - `TestJoinFailedDoesNotReconnect`: o servidor manda `error{wrong_password}` e fecha com 4001. Deve emitir `onEnd` `join_failed` com `code:"wrong_password"`, e nenhuma conexão nova é criada mesmo depois de 30 s.
  - `TestReplacedDoesNotReconnect`: o servidor manda `removed{replaced}` e fecha com 4002. Deve emitir `onEnd` `removed` com `"replaced"`, sem conexão nova.
  - `TestAbnormalCloseReconnectsWithoutPassword`: o socket abre, recebe `room_state` e fecha com 1006. O status vira `reconnecting`. Depois de 1 s, abre um socket novo cujo `join` vai **sem** `password`.
  - `TestBackoffGrows`: três falhas seguidas antes do `room_state` → as tentativas acontecem em 1 s, 2 s e 4 s.
  - `TestCloseByUser`: `close()` → `onEnd closed_by_user`, sem reconexão.
- [ ] **Step 2: Rodar e ver falhar.**
- [ ] **Step 3: Implementar.**
- [ ] **Step 4: Rodar e ver passar.**
- [ ] **Step 5: Commit.** `git commit -m "feat(web): RoomSocket com entrada e reconexão"`

---

### Task 4: Store da sala (reducer + ações do dono)

**Files:**
- Create: `apps/web/src/stores/room.ts`
- Test: `apps/web/src/stores/room.test.ts`

**Interfaces:**
- Consumes: `RoomSocket` (Task 3) e os tipos do protocolo.
- Produces:
  - **`useRoomStore`** (Pinia, setup store), com o estado:
    - `phase: "idle" | "loading" | "need_nickname" | "need_password" | "joining" | "in_room" | "ended"`
    - `lobby: LobbyInfo | null`, `you: string | null`, `members: Member[]` (ordenados por `joinedAt`), `status: SocketStatus`
    - `end: {title: string; detail: string; canRetry: boolean} | null`
    - `joinError: string | null`
  - **Getters:** `me`, `isOwner`, `owner` e `inviteLink`.
  - **`apply(e: Envelope): void`**, o reducer puro do estado:
    - `room_state` substitui tudo e vai para `in_room`.
    - `member_joined` e `member_updated` fazem upsert por `id`.
    - `member_left` remove.
    - `owner_changed` marca `isOwner` só no novo dono. O `member_updated` vem logo depois; o reducer só precisa ser idempotente.
    - `lobby_updated` substitui `lobby`.
  - **Ações:**
    - `open(code: string)`: chama `getLobby`. Um 404 → `phase="ended"`, com `end.title="Essa sala não existe mais"`. Sem nickname salvo → `need_nickname`. Com `hasPassword` → `need_password`. Senão → `join()`.
    - `join(nickname: string, password?: string)`.
    - `leave()`.
    - `kick(id)`, `ban(id)`, `transferOwner(id)`, `grantShare(id)` e `revokeShare(id)`.
    - `setSharePolicy(p: "everyone" | "permitted")` e `setPassword(pw: string | null)`, que envia o campo `password` sempre presente.
  - **Fim da conexão (`onEnd`), mapeado para `end` em PT-BR:**
    - `replaced` → "Você abriu esta sala em outra aba".
    - `kicked` → "Você foi expulso da sala" (`canRetry` true).
    - `banned` → "Você foi banido desta sala".
    - `join_failed` com `wrong_password` ou `password_required` → volta para `need_password`, com `joinError`.
    - `rate_limited` → `need_password`, com `joinError="Muitas tentativas, espere alguns minutos"`.
    - `lobby_full` → "A sala está cheia".
    - `banned` na entrada → "Você está banido desta sala".
    - `lobby_not_found` → "Essa sala não existe mais".

- [ ] **Step 1: Escrever os testes que falham**, com `setActivePinia(createPinia())`. São testes de `apply` e do `onEnd`, sem socket real: um RoomSocket falso, injetado por um parâmetro opcional `socketFactory` de `join`.
  - `room_state` → `phase in_room`, `members.length` correto e `isOwner` conforme `you`.
  - `member_joined` duas vezes com o mesmo id → um membro só (upsert).
  - `member_left` remove. `owner_changed` move o dono.
  - `lobby_updated{hasPassword:true}` reflete em `lobby`.
  - `open` com `getLobby` rejeitando `lobby_not_found` → `phase ended`, título "Essa sala não existe mais".
  - `open` numa sala com senha e nickname salvo → `need_password`.
  - `onEnd join_failed wrong_password` → `need_password` e `joinError` preenchido.
  - `onEnd removed replaced` → `ended`, com o título da outra aba e `canRetry=false`.
  - `setPassword(null)` envia `set_password` com o payload exatamente `{"password":null}`.
- [ ] **Step 2: Rodar e ver falhar.**
- [ ] **Step 3: Implementar.**
- [ ] **Step 4: Rodar e ver passar.**
- [ ] **Step 5: Commit.** `git commit -m "feat(web): store da sala"`

---

### Task 5: Telas: criar sala, entrar, lista de membros e moderação

**Files:**
- Create: `apps/web/src/views/HomeView.vue`, `apps/web/src/views/LobbyView.vue`, `apps/web/src/components/JoinForm.vue`, `apps/web/src/components/MemberList.vue`, `apps/web/src/components/LobbySettingsDialog.vue`, `apps/web/src/components/StagePlaceholder.vue`, `apps/web/src/components/ToastHost.vue`
- Test: `apps/web/src/components/MemberList.test.ts`, `apps/web/src/components/JoinForm.test.ts`

**Interfaces:**
- Consumes: `useRoomStore` (Task 4), `createLobby` e `validateNickname` (Task 2).
- Produces (o layout segue o esboço da seção 5.4 do spec):
  - **`HomeView`:**
    - Formulário com "Nome da sala" (1 a 40), "Seu nickname" (pré-preenchido) e "Senha (opcional)".
    - Botão **"Criar sala"**: chama `createLobby`, salva o nickname e navega para `/l/:code`.
    - Os erros da API aparecem como toast em PT-BR.
  - **`LobbyView`:**
    - Chama `store.open(code)` ao montar e `store.leave()` ao desmontar.
    - Mostra o `JoinForm` em `need_nickname` e `need_password`.
    - Em `in_room`, mostra a coluna da esquerda (`MemberList`) e a área central (`StagePlaceholder`).
    - O topo tem o nome da sala, um botão **"Copiar link"** (com o toast "Link copiado") e, só para o dono, um botão **"⚙ Sala"** que abre o `LobbySettingsDialog`.
    - Com `status==="reconnecting"`, aparece a faixa "Reconectando…".
    - Em `ended`, mostra `end.title` e `end.detail`, o botão "Tentar de novo" (se `canRetry`) e o botão "Criar outra sala".
  - **`JoinForm`:** props `mode: "nickname" | "password"` e `error?: string`. Emite `submit({nickname, password?})`. Não emite se `validateNickname` devolver erro, e mostra a mensagem. O campo de senha mantém o valor depois de um erro.
  - **`MemberList`:**
    - Cada linha tem: nickname, 👑 para o dono, "(você)" e um selo **"⚠ possível ban evadido"** quando `suspectedEvader`, que só o dono recebe.
    - Com a política `permitted`, aparece um ícone de "pode transmitir" ou "não pode".
    - **Clique direito numa linha** (Reka `ContextMenu`), só para o dono e nunca na própria linha, abre o menu:
      - "Tornar dono";
      - "Permitir transmitir" ou "Remover permissão" (só com a política `permitted`);
      - "Expulsar";
      - "Banir", que pede confirmação num Dialog.
  - **`LobbySettingsDialog`:**
    - Rádio "Quem pode transmitir": *Todos* ou *Só quem eu permitir*.
    - Senha com os botões "Definir senha", "Trocar senha" e "Remover senha".
    - Chama as ações do store.
  - **`ToastHost`:** fila simples de toasts, exposta por `useToast()` (um composable no mesmo arquivo ou em `src/lib/toast.ts`).

- [ ] **Step 1: Escrever os testes que falham** (`@vue/test-utils`):
  - **`MemberList` como dono:**
    - o selo de suspeito aparece;
    - um `contextmenu` na linha de outro membro mostra "Expulsar";
    - clicar em "Expulsar" chama `store.kick(id)`;
    - na própria linha, nenhum menu abre.
  - **`MemberList` como não-dono:** o `contextmenu` não abre menu nenhum.
  - **`JoinForm`:**
    - submeter `"   "` não emite e mostra o erro;
    - submeter `"ana"` emite `{nickname:"ana"}`;
    - em `mode="password"` com `error`, o valor digitado continua no campo.
- [ ] **Step 2: Rodar e ver falhar.**
- [ ] **Step 3: Implementar** as views e os componentes, com Tailwind no tema escuro.
- [ ] **Step 4: Rodar e ver passar.** `vitest run` e `pnpm --filter @telinha/web build`.
- [ ] **Step 5: Commit.** `git commit -m "feat(web): telas de criar, entrar e moderar salas"`

---

### Task 6: E2E em Chrome e Firefox contra o backend real

**Files:**
- Create: `apps/web/playwright.config.ts`, `apps/web/e2e/salas.spec.ts`
- Modify: `justfile` (receita `e2e`)

**Interfaces:**
- **`playwright.config.ts`:**
  - Projetos `chromium` e `firefox`, com `baseURL` `http://localhost:5173`.
  - `webServer` com duas entradas:
    - o servidor Go (`go run ./cmd/telinha` em `../server`), com `DATABASE_URL` do compose, `ALLOWED_ORIGINS=http://localhost:5173`, `LOBBY_EMPTY_GRACE=2s` e `PORT=8080`, esperando `http://localhost:8080/healthz`;
    - o `vite` em 5173.
  - O `just e2e` sobe o `db` antes.
- **Testes,** usando dois `browser.newContext()` para simular duas pessoas (contextos separados têm `localStorage` separado e, portanto, dispositivos diferentes):
  - `cria sala e outra pessoa entra pelo link`: A cria a sala "Teste", B abre o link e informa o nickname "bia". A vê "bia" na lista, e B vê o dono "👑".
  - `sala com senha`:
    - B erra a senha e vê "Senha incorreta", com o campo ainda preenchido;
    - B acerta e entra.
  - `dono expulsa`: A clica com o botão direito em "bia" e escolhe Expulsar. B vê "Você foi expulso da sala", e "bia" some da lista de A.
  - `link de sala morta`: A sai da sala. Depois de 3 s (tolerância de 2 s no E2E), B abre o link e vê "Essa sala não existe mais".
  - `outra aba`: B abre o mesmo link numa segunda página do **mesmo** contexto. A primeira página mostra "Você abriu esta sala em outra aba" e continua assim por 3 s, sem loop de reconexão.

- [ ] **Step 1: Escrever os testes** (eles falham enquanto algo da Task 5 estiver incompleto).
- [ ] **Step 2: Instalar os navegadores** (`pnpm --filter @telinha/web exec playwright install chromium firefox`), rodar `just e2e` e ver o resultado.
- [ ] **Step 3: Corrigir o que falhar.** Usar systematic-debugging; não afrouxar os testes.
- [ ] **Step 4: Rodar e ver passar** nos dois navegadores.
- [ ] **Step 5: Commit.** `git commit -m "test(web): E2E de salas em Chrome e Firefox"`
