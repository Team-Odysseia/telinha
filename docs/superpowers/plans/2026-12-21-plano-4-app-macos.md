# Plano 4 — Pareamento e app desktop (macOS, vídeo) Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Parear o app desktop com o navegador e transmitir a tela/janela do Mac (vídeo 720p30 + 360p30 em simulcast) na sala em que o navegador está.

**Architecture:** O app (Tauri 2 + Vue, núcleo Rust com `libwebrtc`) abre um WebSocket próprio (`/ws/app`) autenticado por uma credencial obtida no pareamento. O backend liga essa conexão ao dispositivo do navegador: as mensagens de transmissão do app entram na sessão da sala daquele dispositivo e as respostas de transmissão voltam para o app. O navegador pede "Transmitir" e o backend repassa `stream_request` ao app.

**Tech Stack:** Go (room/httpapi/ws, Postgres 18), Vue 3 + Pinia, Tauri 2 (`tauri-plugin-store`, `-deep-link`, `-single-instance`, bandeja nativa), `libwebrtc` 0.5.2 (LiveKit), `tokio-tungstenite`.

**Spec:** `docs/superpowers/specs/2026-12-21-telinha-design.md` (§5.2.1 pareamento, §5.3 transmissão, §8 protocolo). Resultado do spike Rust: `spikes/rust-publish/README.md`.

## Global Constraints

- Código de pareamento: curto, fácil de digitar, formato `XXXX-XXXX` (alfabeto sem O/0/I/1), **uso único, expira em 10 min**.
- Deep link: `telinha://pair?code=...`. O app usa o endereço do backend embutido no build (`VITE_API_URL` de `apps/desktop/.env`), nunca um endereço vindo do link.
- A credencial do app fica no `tauri-plugin-store`; no banco, só o hash (SHA-256).
- Uma identidade transmite um stream por vez; a transmissão entra no lobby em que o navegador está.
- Navegador fora de lobby: o app mostra "Entre numa sala pelo navegador". Navegador sai: a transmissão acaba (já é assim no backend).
- Interface do app mínima: estado da conexão e lobby atual, seletor de fonte, iniciar/parar, quantos assistem.
- Vídeo: teto 720p30, simulcast `a` 1280×720 ~2 Mbps e `b` 640×360 ~0,6 Mbps, 30 fps.
- O transmitir pelo app não depende de `DEV_BROWSER_PUBLISH`.
- **Fora deste plano:** áudio (Plano 5: ScreenCaptureKit no macOS), Windows/Linux, auto-update, CI de instaladores.
- Xcode 15 / libc++ 17: `cxx` e `cxx-build` 1.0.206 corrigidos via `[patch.crates-io]` (ver spike).

## Review Focus

1. App conecta antes de o navegador entrar numa sala → `app_state` sem lobby; ao entrar, o app recebe o lobby sem reconectar.
2. Navegador recarrega (F5) com o app transmitindo → a transmissão acaba (troca de presença) e o app volta a "pronto", sem travar.
3. Código usado duas vezes ou expirado → erro claro no app ("Código inválido ou expirado").
4. App perde a conexão no meio da transmissão → o backend encerra a transmissão como se o dono tivesse parado; o app reconecta sozinho.
5. Desparear no site com o app aberto → o app volta para a tela de pareamento.

---

### Task 1: Credenciais do app e códigos de pareamento (backend)

**Files:** Create `internal/db/migrations/00003_app.sql`, `internal/db/queries/app.sql`, `internal/apps/store.go`, `internal/apps/pairing.go` (+ testes); Modify `internal/httpapi/router.go`, Create `internal/httpapi/apps.go` (+ teste).

**Interfaces — Produces:**
- tabela `app_credentials(id uuid pk default uuidv7(), device_id uuid not null references devices on delete cascade, token_hash bytea unique not null, created_at, last_seen_at)`.
- `apps.Store` interface `{ Create(ctx, deviceID) (token string, err); Resolve(ctx, token) (uuid.UUID, error); DeleteForDevice(ctx, deviceID) error }`, `apps.ErrUnknownToken`; impl `apps.PgStore`.
- `apps.Pairing` (em memória): `NewPairing(clock)`, `Code(deviceID) (code string, expiresAt time.Time, err)` (máx. 5 códigos/min por dispositivo → `ErrTooMany`), `Redeem(code) (uuid.UUID, error)` → `ErrBadCode` se inexistente/expirado/usado. Normaliza: maiúsculas, aceita sem hífen.
- `POST /api/app/pair {code}` → `201 {token}`; `400 invalid_code`; limite por IP como a criação de salas.

- [ ] Testes: `TestPairingCodeSingleUse`, `TestPairingCodeExpires` (10 min), `TestPairingCodeNormalizes`, `TestPairingRateLimit`, `TestStoreCreateResolveDelete` (testcontainers), `TestPairEndpoint`.
- [ ] Implementar, `go test -race ./...`, commit `feat(server): pareamento do app`.

### Task 2: Sala aceita transmissão vinda do app (backend)

**Files:** Modify `internal/room/media.go`, `room.go`, `moderation.go`, `manager.go`, `internal/protocol/protocol.go`; Test `internal/room/app_test.go`.

**Interfaces — Produces:**
- Protocolo novo:
  - navegador→servidor: `create_pairing_code`, `stream_request`, `unpair_app`;
  - servidor→navegador: `pairing_code {code, expiresAt}`, `app_status {online}`;
  - app↔servidor: `app_hello {token}`, `app_state {lobby: AppLobby|null}`, `stream_request {lobbyCode}`; `AppLobby{code,name,nickname,canShare,streaming}`;
  - erros `app_offline`, `unauthorized`, `too_many_requests`.
- `room.Options.Apps AppLink` com `interface { Online(uuid.UUID) bool; RequestStream(id uuid.UUID, lobbyCode string) bool; PairingCode(id uuid.UUID) (string, time.Time, error); Unpair(ctx, uuid.UUID) error; Changed(uuid.UUID) }` (`Changed` não bloqueia: só avisa que a presença do dispositivo mudou).
- `(*Manager).AppMedia(ctx, deviceID, out Conn, env) *protocol.Error`: só `ice_request`, `stream_start`, `stream_ready`, `stream_stop`; acha a sala em que o dispositivo está ativo (`errNotInLobby` se nenhuma); `stream_start` pelo app ignora `DevBrowserPublish`.
- `stream.pub Conn`: `ice_servers`, `stream_answer`, erros com ref `publish`/`ice`, `stream_ended` do próprio stream e `stream_idle_warning` vão também para `pub`.
- `(*Manager).PresenceOf(deviceID) *protocol.AppLobby`, `(*Manager).NotifyAppStatus(deviceID, online bool)` (manda `app_status` ao navegador se estiver numa sala). Ao entrar numa sala, o navegador recebe `app_status` logo após `room_state`.
- `Changed(id)` é chamado ao entrar, sair/ser removido, mudar permissão de transmitir (de um ou de todos), e iniciar/encerrar stream.

- [ ] Testes: `TestAppStartsStreamInBrowserRoom` (respostas no conn do app; `stream_started` para a sala), `TestAppMediaWithoutLobby`, `TestAppIgnoresDevPublishFlag`, `TestStreamRequestOfflineErrors`, `TestStreamRequestForwards`, `TestPresenceOf`, `TestChangedOnJoinLeaveAndShare`, `TestAppStatusOnJoin`, `TestCreatePairingCodeMessage`, `TestEndedAndIdleGoToApp`.
- [ ] Implementar, rodar a suíte, regenerar o tygo, commit `feat(server): transmissão vinda do app pareado`.

### Task 3: Hub dos apps e `/ws/app` (backend)

**Files:** Create `internal/apps/hub.go`, `internal/ws/app.go` (+ testes e2e), Modify `cmd/telinha/main.go`, `internal/httpapi/router.go`.

**Interfaces — Produces:** `apps.Hub` implementa `room.AppLink`; `NewHub(store, pairing, clock)`, `SetRooms(r Rooms)` com `Rooms interface{ PresenceOf; AppMedia; NotifyAppStatus }`; `ws.AppHandler(hub, opts)` em `GET /ws/app`.

Comportamento: primeira mensagem `app_hello` em até 10 s (senão fecha 4001); token inválido → `error unauthorized` e fecha 4003; um app por dispositivo (o novo derruba o antigo); envia `app_state` ao conectar e sempre que `Changed` dispara (coalescido); mídia do app vai por `AppMedia` numa fila como a do navegador; ao desconectar, encerra a transmissão do dispositivo (motivo `stopped`) e `NotifyAppStatus(false)`; `Unpair` apaga credenciais, manda `app_state` com `paired:false`... e fecha 4003.

- [ ] Testes e2e (servidor real com FakeMedia): `TestAppHelloAndState`, `TestAppBadToken`, `TestAppFollowsBrowserLobby`, `TestAppStreamsEndToEnd` (pair → hello → navegador pede → app recebe `stream_request` → `stream_start`/`stream_ready` → navegador vê `stream_started`), `TestAppDisconnectEndsStream`, `TestUnpairClosesApp`.
- [ ] Commit `feat(server): conexão do app desktop`.

### Task 4: Site — Transmitir pelo app e parear

**Files:** Modify `apps/web/src/stores/room.ts`, `LobbyView.vue`; Create `apps/web/src/components/PairDialog.vue` (+ testes).

- Estado `appOnline` no store (de `app_status`); botão **"Transmitir"** para quem pode transmitir: com app online envia `stream_request` e mostra "Abrindo o app…"; sem app abre o PairDialog: pede `create_pairing_code`, mostra o código grande, botão **"Abrir no app"** (`telinha://pair?code=...`), link "Baixar o app" (placeholder para a página de releases), fecha sozinho quando `app_status{online:true}` chega. Com app online: indicador "App conectado" e item "Desparear app" (envia `unpair_app`). "Transmitir (teste)" continua só com `VITE_DEV_PUBLISH`.
- [ ] Testes vitest: `mostra o código e o deep link`, `com app online pede stream_request`, `fecha o diálogo quando o app conecta`, `desparear envia unpair_app`.
- [ ] Commit `feat(web): transmitir pelo app e pareamento`.

### Task 5: App desktop (Tauri 2) — macOS, vídeo

**Files:** `apps/desktop/` (package.json, vite, `src/` Vue, `src-tauri/` com `Cargo.toml`, `tauri.conf.json`, `src/{main,lib,client,publisher,capture,state}.rs`, `vendor/{cxx,cxx-build}`).

**Interfaces — Produces:** comandos Tauri `get_state() -> AppState`, `pair(code) -> Result`, `unpair()`, `list_sources() -> Vec<Source{id,kind:"screen"|"window",title}>`, `start_stream(sourceId)`, `stop_stream()`; evento `state` com `AppState{paired, connected, lobby: Option<AppLobby>, streaming, viewers, error, idleWarning}`. Argumentos de linha de comando para testes: `--pair CODE`, `--autostart SOURCE` (inclui a fonte `synthetic` quando `TELINHA_TEST_SOURCES=1`).

- Cliente WS: reconecta com backoff (1 s → 30 s), segue `app_state`, ao receber `stream_request` mostra e foca a janela (e com `--autostart` começa sozinho).
- Publicador: como no spike (VP8 simulcast a/b, `max_framerate 30`), `stream_ready` ao conectar, `stream_stop` ao parar; `stream_ended` do servidor para a captura e volta a "pronto".
- Captura: `DesktopCapturer` (tela e janela), quadros redimensionados para caber em 1280×720 mantendo a proporção, ~30 fps.
- Bandeja: "Abrir Telinha", "Parar transmissão", "Sair". Fechar a janela esconde (fica na bandeja).
- Deep link `telinha://pair?code=` + single-instance (o link abre na instância que já roda).
- UI (pt-BR): tela de pareamento (campo do código), tela principal (lobby atual ou "Entre numa sala pelo navegador", lista de telas e janelas, Transmitir/Parar, "👁 N assistindo", avisos de ociosidade e de erro).
- [ ] Testes Rust: serde do protocolo (`app_state`, `stream_request`, erros), normalização do código, cálculo de escala (1920×1080→1280×720, 1440×900→1152×720, ímpar → par).
- [ ] `pnpm tauri build --bundles app,dmg` gera `Telinha.app` e `.dmg` (x86_64).
- [ ] Commit `feat(desktop): app do macOS transmitindo vídeo`.

### Task 6: Ponta a ponta com a Cloudflare

**Files:** `apps/web/e2e/app.spec.ts` (pulado sem `TELINHA_E2E_APP=1`).

- [ ] O navegador A cria a sala e abre o PairDialog; o teste lê o código, roda o binário do app com `--pair CODE --autostart synthetic` (`TELINHA_TEST_SOURCES=1`); A clica em "Transmitir"; o navegador B vê 🔴 e assiste; o vídeo tem quadros (`videoWidth == 1280`). Ao fechar o app, B vê a transmissão terminar.
- [ ] Commit `test: E2E do app desktop`.
