# Plano 2: Transmissões (backend + assistir no site) Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Transmissões de verdade nas salas: o backend fala com o Cloudflare Realtime SFU (publicar, assinar, trocar de camada e encerrar), e o site assiste a uma ou várias transmissões no Chrome e no Firefox. Até o app desktop existir (Plano 4), quem transmite é um **publicador de teste no navegador**, ligado só em desenvolvimento.

**Architecture:**
- **Backend:**
  - Um cliente HTTP pequeno da API da Cloudflare em `internal/cloudflare`.
  - A sala ganha streams e assinaturas em memória (`internal/room/media.go`).
  - As chamadas à Cloudflare são feitas fora do mutex da sala. Antes de gravar o resultado, a sala confere de novo se o estado ainda vale.
  - Toda a sinalização passa pelo WebSocket da sala, com mensagens novas no `protocol`.
- **Site:**
  - Uma `RTCPeerConnection` por transmissão assistida.
  - Uma store Pinia `media` cuida de assistir, das camadas e da qualidade.
  - Um diálogo de "Transmitir (teste)" aparece só com `VITE_DEV_PUBLISH=true`.

**Tech Stack:** Go 1.27 (net/http, httptest), Vue 3.5 + Pinia 4 + Vitest 5, Playwright 1.66, Cloudflare Realtime SFU + TURN.

**Spec:** `docs/superpowers/specs/2026-12-21-telinha-design.md` (seções 5.2, 5.3, 5.4, 6, 6.2), achados em `spikes/cf-sfu/README.md`.

## Global Constraints

- O teto é **720p30**, com simulcast de 2 camadas:
  - rid `a` = 720p, até 2 Mbps;
  - rid `b` = 360p (`scaleResolutionDownBy: 2`), até 0,6 Mbps.
- No protocolo a camada se chama `high` ou `low`. O backend traduz `high`→`a` e `low`→`b`.
- **Assinaturas** usam `simulcast: {preferredRid, priorityOrdering: "none", ridNotAvailable: "asciibetical"}`. O protótipo provou que `"asciibetical"` em `priorityOrdering` prende o espectador em 360p.
- `sessions/new` é chamado **sem corpo**.
- Com cada chamada à API da Cloudflare:
  - usar timeout de 10 s;
  - checar o `errorCode` de cada track numa resposta 200.
- **A lista de ICE servers entregue aos clientes tem no máximo 4 URLs.** O Firefox avisa a partir de 5. Ordem de preferência:
  1. `stun:stun.cloudflare.com:3478`
  2. `turn:turn.cloudflare.com:3478?transport=udp`
  3. `turns:turn.cloudflare.com:443?transport=tcp`
  4. `turns:turn.cloudflare.com:5349?transport=tcp`
- Os segredos da Cloudflare ficam só no backend: `CLOUDFLARE_REALTIME_APP_ID`, `CLOUDFLARE_REALTIME_APP_TOKEN`, `CLOUDFLARE_TURN_KEY_ID` e `CLOUDFLARE_TURN_KEY_API_TOKEN`.
- **Publicar pelo WebSocket do navegador só com `DEV_BROWSER_PUBLISH=true` no servidor.** Sem isso, o servidor responde `publish_disabled`. No site, o botão só aparece com `VITE_DEV_PUBLISH=true`.
- Uma identidade tem **no máximo uma transmissão por sala**. Ninguém assiste à própria transmissão.
- A transmissão termina quando a pessoa:
  - para;
  - sai, é expulsa, é banida ou é substituída por outra aba;
  - perde a permissão de transmitir (revogação ou política `permitted`);
  - tem a transmissão encerrada pelo dono.

  Os espectadores recebem `watch_ended`, e o backend fecha as tracks na Cloudflare com `force: true`, para parar o egress na hora.
- **Camada no site:**
  - Uma transmissão assistida sozinha vai em `high`.
  - Com 2 ou mais assistidas, todas vão em `low`.
  - "Forçar 360p" manual também leva a `low`.
  - **Rebaixamento automático:** desce para `low` quando a perda de pacotes passa de 5% numa janela de 10 s, ou quando há 2 ou mais congelamentos nessa janela. Volta a tentar `high` depois de 60 s estáveis.
- Toda a interface fica em PT-BR.

## Review Focus

1. **A transmissão acaba enquanto o espectador ainda negocia** (entre `watch_offer` e `watch_answer`): o backend fecha a sessão do espectador e manda `watch_ended`, sem deixar track órfã na Cloudflare. O site não fica preso em "Conectando…".
2. **A Cloudflare responde erro ou demora mais de 10 s:** o cliente recebe `error` com `ref` igual ao `streamId` (ou `"publish"`), e nada fica registrado como transmitindo ou assistindo.
3. **O publicador fecha a aba sem mandar `stream_stop`:** quando a pessoa sai, a transmissão é encerrada para todos.
4. **O publicador manda `stream_start` e nunca manda `stream_ready`:** depois de 15 s a transmissão é descartada e as tracks são fechadas.
5. **Na grade com 2 transmissões, uma acaba:** a que sobra volta para `high`, a menos que o espectador tenha forçado 360p.

---

### Task 1: Cliente da API do Cloudflare Realtime

**Files:**
- Create: `apps/server/internal/cloudflare/client.go`, `client_test.go`, `live_test.go`
- Modify: `apps/server/internal/config/config.go` and `config_test.go`, `apps/server/.env.example`

**Interfaces:**
- Produces:
  ```go
  type Client struct{ /* baseURL, appID, appToken, turnKeyID, turnToken, http, clock */ }
  func New(cfg Config) *Client // Config{BaseURL (default "https://rtc.live.cloudflare.com/v1"), AppID, AppToken, TurnKeyID, TurnToken, HTTP *http.Client, Clock clockwork.Clock}
  type LocalTrack struct{ Mid, TrackName string }
  type RemoteTrack struct{ SessionID, TrackName, PreferredRid string } // PreferredRid "" = sem simulcast (áudio)
  type Subscription struct{ OfferSDP string; NeedsRenegotiation bool; Mids map[string]string } // trackName → mid
  type ICEServer struct{ URLs []string `json:"urls"`; Username string `json:"username,omitempty"`; Credential string `json:"credential,omitempty"` }
  func (c *Client) NewSession(ctx) (string, error)
  func (c *Client) Publish(ctx, sessionID, offerSDP string, tracks []LocalTrack) (answerSDP string, err error)
  func (c *Client) Subscribe(ctx, sessionID string, tracks []RemoteTrack) (Subscription, error)
  func (c *Client) Renegotiate(ctx, sessionID, answerSDP string) error
  func (c *Client) SetLayer(ctx, sessionID, mid, rid string) error
  func (c *Client) CloseTracks(ctx, sessionID string, mids []string) error // force: true
  func (c *Client) ICEServers(ctx) ([]ICEServer, error) // cache: TTL 6h, renova quando faltar < 1h; filtrada e no máximo 4 URLs
  var ErrNotConfigured = errors.New("cloudflare: não configurado")
  ```
- Config: `CloudflareAppID`, `CloudflareAppToken`, `CloudflareTurnKeyID`, `CloudflareTurnKeyToken` (`env:"CLOUDFLARE_*"`, opcionais) e `DevBrowserPublish bool` (`env:"DEV_BROWSER_PUBLISH" envDefault:"false"`).

- [ ] **Step 1: Write the failing tests.** Use `httptest.Server`, which records the method, path, headers and body.
  - `TestNewSessionSendsNoBody`: `POST /apps/APP/sessions/new`, `Authorization: Bearer TOK`, empty body. The `{"sessionId":"S1"}` response returns `"S1"`.
  - `TestPublishSendsOfferAndTracks`: the body equals `{"sessionDescription":{"type":"offer","sdp":"O"},"tracks":[{"location":"local","mid":"0","trackName":"video"},{"location":"local","mid":"1","trackName":"audio"}]}`. Returns the `sessionDescription.sdp` from the answer.
  - `TestSubscribeVideoUsesSimulcastNone`: for `RemoteTrack{SessionID:"P",TrackName:"video",PreferredRid:"a"}`, the body has `"simulcast":{"preferredRid":"a","priorityOrdering":"none","ridNotAvailable":"asciibetical"}`. Audio (PreferredRid "") has no `simulcast`. `Mids` maps `video→"2"` and `audio→"3"`. `NeedsRenegotiation` is true.
  - `TestPerTrackErrorIsError`: a 200 response with `tracks[0].errorCode:"x"` returns an error containing "x".
  - `TestNon2xxIsError`: 400 `{"errorCode":"decoding_error"}` returns an error containing "decoding_error".
  - `TestRenegotiateSendsAnswer`: `PUT .../renegotiate` with `{"sessionDescription":{"type":"answer","sdp":"A"}}`.
  - `TestSetLayer`: `PUT .../tracks/update` with `{"tracks":[{"mid":"2","simulcast":{"preferredRid":"b"}}]}`.
  - `TestCloseTracksForce`: `PUT .../tracks/close` with `{"tracks":[{"mid":"2"},{"mid":"3"}],"force":true}`.
  - `TestICEServersFilteredAndCached`:
    - The fake TURN server returns the 6 spike URLs plus `turns:turn.cloudflare.com:443?transport=tcp`.
    - The result has exactly `stun:…3478`, `turn:…3478?transport=udp` and `turns:…443?transport=tcp`, with username and credential.
    - A second call within 5h makes no HTTP request; after 5h01m (fake clock) it makes one.
  - `TestRequestTimeout`: a server that sleeps 200 ms, with a client timeout of 50 ms (internal `requestTimeout` field, default 10 s), returns an error.
  - `TestNotConfigured`: with an empty AppID, every method returns `ErrNotConfigured` without any HTTP call.
  - In `config_test`: `DEV_BROWSER_PUBLISH` defaults to false, and the CF fields default to empty.
- [ ] **Step 2: Run** `cd apps/server && go test ./internal/cloudflare/ ./internal/config/`. Expected: FAIL (package/fields missing).
- [ ] **Step 3: Implement.** Use one helper, `do(ctx, method, path string, body, out any) error`, that applies the timeout, decodes `errorCode`/`errorDescription` and checks per-track errors.
- [ ] **Step 4: Write `live_test.go`.** It is skipped unless `TELINHA_CF_LIVE=1`, and reads the credentials from the environment. `NewSession` returns a non-empty id, and `ICEServers` returns 1 to 4 URLs.
- [ ] **Step 5: Run.** First `go test ./...`, expected PASS. Then `set -a; . ./.env; set +a; TELINHA_CF_LIVE=1 go test ./internal/cloudflare/ -run Live -v`, expected PASS.
- [ ] **Step 6:** Add `DEV_BROWSER_PUBLISH=false` to `.env.example` (and `true` to the local `.env`). Commit `feat(server): cliente do Cloudflare Realtime`.

### Task 2: Protocolo de transmissões

**Files:**
- Modify: `apps/server/internal/protocol/protocol.go` (add `protocol_test.go` if it does not exist), and regenerate `packages/protocol/src/index.ts` (tygo).

**Interfaces — Produces** (TS generated by tygo):
- Client messages:
  - `ice_request`;
  - `stream_start {offer, videoMid, audioMid?}`;
  - `stream_ready {}`;
  - `stream_stop {}`;
  - `watch {streamId, layer}`;
  - `watch_answer {streamId, answer}`;
  - `set_layer {streamId, layer}`;
  - `unwatch {streamId}`;
  - `end_stream {memberId}` (owner).
- Server messages:
  - `ice_servers {iceServers: ICEServer[]}`;
  - `stream_answer {answer}`;
  - `stream_started StreamInfo` (broadcast, after `stream_ready`);
  - `stream_ended {streamId, reason}`;
  - `stream_viewers {streamId, viewers}`;
  - `watch_offer {streamId, offer}`;
  - `watch_ready {streamId}`;
  - `watch_ended {streamId, reason}`.
- `StreamInfo{id, memberId, hasAudio, viewers, startedAt}`. `RoomState` gains `streams: StreamInfo[]`.
- Constants:
  - `LayerHigh="high"`, `LayerLow="low"`;
  - reasons `ReasonStopped="stopped"`, `ReasonEndedByOwner="ended_by_owner"`, `ReasonPermissionRevoked="permission_revoked"`, `ReasonFailed="failed"` (the existing `left`, `kicked`, `banned` and `replaced` are reused);
  - errors `ErrPublishDisabled`, `ErrAlreadyStreaming`, `ErrShareForbidden`, `ErrStreamNotFound`, `ErrMediaUnavailable`.
- `Error` gains `Ref string json:"ref,omitempty"`, holding the `streamId` or `"publish"`, so the site can correlate failures.

- [ ] **Step 1: Test** `TestMakeStreamMessagesRoundTrip`. `Make(TypeWatchOffer, WatchOffer{StreamID:"s",Offer:"o"})` serializes to exactly `{"type":"watch_offer","payload":{"streamId":"s","offer":"o"}}`, and `Error{Code:"x",Message:"m",Ref:"s"}` to `{"code":"x","message":"m","ref":"s"}`.
- [ ] **Step 2:** Run, expected FAIL. Implement. Run `go test ./internal/protocol/`, expected PASS. Then run `tygo generate` and `pnpm --filter @telinha/web build`, expected success.
- [ ] **Step 3:** Commit `feat(protocol): mensagens de transmissão`.

### Task 3: Transmitir e encerrar na sala (backend)

**Files:**
- Create: `apps/server/internal/room/media.go`, `media_test.go`
- Modify:
  - `room/manager.go`: add to `Options` `Media Media`, `DevBrowserPublish bool` and `ReadyTimeout time.Duration` (default 15 s).
  - `room/room.go`: `removeLocked` ends the member's streams and watches; `enter` with `existing` ends the old member's stream with `replaced`; `RoomState.Streams`.
  - `room/moderation.go`: `revoke_share`, and `set_share_policy` → `permitted`, end the streams of anyone who can no longer share, with reason `permission_revoked`. Add `end_stream` to `ownerOnly`.
  - `room/fake_test.go`: add `FakeMedia`.

**Interfaces:**
- Consumes Task 1 through an interface in the `room` package:
  ```go
  type Media interface {
      NewSession(ctx context.Context) (string, error)
      Publish(ctx context.Context, sessionID, offerSDP string, tracks []cloudflare.LocalTrack) (string, error)
      Subscribe(ctx context.Context, sessionID string, tracks []cloudflare.RemoteTrack) (cloudflare.Subscription, error)
      Renegotiate(ctx context.Context, sessionID, answerSDP string) error
      SetLayer(ctx context.Context, sessionID, mid, rid string) error
      CloseTracks(ctx context.Context, sessionID string, mids []string) error
      ICEServers(ctx context.Context) ([]cloudflare.ICEServer, error)
  }
  ```
- Internal state:
  - `stream{id string; owner uuid.UUID; session string; videoMid, audioMid string; hasAudio, ready bool; startedAt time.Time; readyTimer clockwork.Timer; watchers map[uuid.UUID]*watch}`;
  - `watch{session string; mids []string; videoMid string; layer string; ready bool}`.
  - `Room.streams map[string]*stream` and `Room.byOwner map[uuid.UUID]string`.
- **Rule for every operation that calls the Cloudflare:**
  1. validate and reserve under the lock;
  2. call the Cloudflare outside the lock;
  3. re-lock and, if the stream/watch has gone, undo it in the Cloudflare (`CloseTracks`) and return `stream_not_found`.

  A Cloudflare failure leads to `ErrMediaUnavailable` with `Ref`, and the reservation is released.
- Ending a stream is one function, `endStreamLocked(st *stream, reason string)`. It:
  - removes the stream;
  - sends `stream_ended` to everyone and `watch_ended` to each watcher;
  - **in a goroutine**, calls `CloseTracks` on the publisher session and on each watcher session.

- [ ] **Step 1: Write the failing tests** in `media_test.go`, using `FakeMedia`, which records calls, can be told to fail or to block, and returns deterministic SDPs and mids.
  - `TestStreamStartPublishesAndAnnouncesOnReady`:
    - With `DevBrowserPublish:true`, `stream_start` creates a session and calls `Publish` with tracks `video`/`audio` and their mids.
    - The publisher receives `stream_answer`; nobody else receives `stream_started` yet.
    - After `stream_ready`, everyone receives `stream_started` with `hasAudio:true, viewers:0`.
  - `TestStreamStartDisabledWithoutDevFlag`: returns `publish_disabled` with `ref:"publish"`, and makes no media call.
  - `TestStreamStartRequiresSharePermission`: with policy `permitted` and no grant → `share_forbidden`; the owner can.
  - `TestSecondStreamStartIsRejected`: `already_streaming`.
  - `TestReadyTimeoutDiscardsStream`: no `stream_ready` within 15 s (fake clock) → `CloseTracks` on the publisher session, and nothing is announced.
  - `TestStreamStopEndsForEveryone`: `stream_ended{reason:"stopped"}` to all.
  - `TestLeaveEndsStream`, `TestKickEndsStream` (reason `kicked`), `TestReplacedTabEndsStream` (reason `replaced`).
  - `TestRevokeShareEndsStream` and `TestPolicyPermittedEndsUngrantedStreams`: reason `permission_revoked`; the owner's stream survives.
  - `TestOwnerEndStream`: `end_stream{memberId}` → `ended_by_owner`; a non-owner gets `forbidden`.
  - `TestPublishFailureReleasesReservation`: `Publish` fails → `media_unavailable` with `ref:"publish"`, and a new `stream_start` is accepted.
  - `TestRoomStateIncludesReadyStreams`: someone who joins after `stream_ready` sees the stream in `room_state.streams`; a stream that is not ready yet does not appear.
  - `TestIceRequest`: replies `ice_servers` with the list from `FakeMedia`. A media failure → `media_unavailable`.
- [ ] **Step 2: Run** `go test ./internal/room/`. Expected: FAIL.
- [ ] **Step 3: Implement** `media.go`, plus the hooks in `room.go`/`moderation.go`. `Session.Handle` routes media types to `media.go`; types outside the known set keep returning "Mensagem desconhecida."
- [ ] **Step 4: Run** `go test -race ./...`. Expected: PASS. Commit `feat(server): transmitir nas salas`.

### Task 4: Assistir, camadas e contagem de espectadores (backend)

**Files:**
- Modify: `apps/server/internal/room/media.go`, `media_test.go`, `apps/server/cmd/telinha/main.go` (wire `cloudflare.New(...)` to `Options.Media` and `DevBrowserPublish`), `apps/server/internal/ws/e2e_test.go` (only `Options` adjustments if needed)

**Interfaces:**
- Consumes Task 3 (`stream`, `watch`, `endStreamLocked`).
- `watch`:
  1. Validates:
     - the stream exists and is ready (`stream_not_found`);
     - it is not your own (`invalid_request`);
     - you are not already watching it (`invalid_request`).
  2. Reserves the watch.
  3. Calls `NewSession` + `Subscribe`. Video uses `PreferredRid` `a`/`b` according to the layer; audio goes only when `hasAudio`.
  4. Sends `watch_offer`.
- `watch_answer`: `Renegotiate`, then `watch_ready`, then broadcasts `stream_viewers`. Only a watch that is `ready` counts as a viewer.
- `set_layer`: `SetLayer(session, videoMid, rid)`.
- `unwatch`: `CloseTracks` + `stream_viewers`.
- When the watcher leaves the room, all of its watches are closed.

- [ ] **Step 1: Failing tests:**
  - `TestWatchFlow`:
    - `watch{layer:"high"}` → `Subscribe` with video `PreferredRid:"a"` and audio without a rid → `watch_offer`.
    - `watch_answer` → `Renegotiate` with the answer → `watch_ready`.
    - Everyone receives `stream_viewers{viewers:1}`.
  - `TestWatchLowUsesRidB`.
  - `TestWatchOwnStreamRejected`, `TestWatchUnknownStream` (`stream_not_found` with `ref`), `TestWatchTwiceRejected`.
  - `TestSetLayerCallsUpdate`: `set_layer{low}` → `SetLayer(watcherSession, videoMid, "b")`.
  - `TestUnwatchClosesAndCounts`: `CloseTracks` on the watcher session with both mids, and `stream_viewers{viewers:0}`.
  - `TestStreamEndsDuringNegotiation`: `stream_stop` arrives between `watch_offer` and `watch_answer`. The watcher receives `watch_ended{reason:"stopped"}`, its session is closed, and the `watch_answer` that follows returns `stream_not_found` without calling `Renegotiate`. (Review Focus 1)
  - `TestStreamEndsWhileSubscribeBlocks`: `FakeMedia.Subscribe` blocks. While it blocks, the stream ends; when it is released, `CloseTracks` is called on the new session, and the watcher receives `stream_not_found` instead of `watch_offer`.
  - `TestWatcherLeaveClosesWatches`: the viewer count goes down.
  - `TestRenegotiateFailure`: `media_unavailable` with `ref`, the watch is removed and the session closed.
- [ ] **Step 2:** Run, expected FAIL. Implement. Run `go test -race ./...`, expected PASS.
- [ ] **Step 3: Wire** `main.go`: `room.Options{…, Media: cloudflare.New(cloudflare.Config{AppID: cfg.CloudflareAppID, …}), DevBrowserPublish: cfg.DevBrowserPublish, ReadyTimeout: 15 * time.Second}`. Log a warning at boot if the Cloudflare is not configured. Run `go build ./... && go vet ./...`, expected OK.
- [ ] **Step 4:** Commit `feat(server): assistir, camadas e contagem de espectadores`.

### Task 5: Mídia no site (lógica)

**Files:**
- Create:
  - `apps/web/src/lib/layer.ts` and `layer.test.ts`;
  - `apps/web/src/lib/rtc.ts`;
  - `apps/web/src/lib/fakeRtc.ts` (FakeRTCPeerConnection for tests);
  - `apps/web/src/stores/media.ts` and `media.test.ts`.
- Modify: `apps/web/src/stores/room.ts` (forward media envelopes to `useMediaStore().apply`; expose `send(env)`; on leave/end call `media.reset()`), `apps/web/src/env.d.ts` (`VITE_DEV_PUBLISH`)

**Interfaces:**
- `layer.ts`:
  - `chooseLayer(o: {watching: number; forcedLow: boolean; degraded: boolean}): "high" | "low"`.
  - `class QualityMonitor { constructor(now: () => number); sample(s: {packetsLost: number; packetsReceived: number; freezeCount: number}): void; readonly degraded: boolean }`, with a 10 s window: loss above 5% or ≥2 freezes leads to `degraded = true`. It goes back to `false` only after 60 s with no degradation.
- `rtc.ts`:
  - `type PCFactory = (config: RTCConfiguration) => RTCPeerConnection`;
  - `waitIce(pc, timeoutMs = 3000)`;
  - `startPublisher(opts: {stream: MediaStream; iceServers; send; pcFactory?}): Publisher`, with `addTransceiver(video, {direction:"sendonly", sendEncodings:[{rid:"a",maxBitrate:2_000_000,maxFramerate:30},{rid:"b",scaleResolutionDownBy:2,maxBitrate:600_000,maxFramerate:30}]})` and `contentHint = "motion"`.
- `stores/media.ts`:
  - State: `streams: Record<string, StreamInfo>`, `watching: Record<string, {phase: "connecting"|"live"; layer; forcedLow: boolean; stream?: MediaStream}>`, `publishing: "idle"|"starting"|"live"`, `iceServers`.
  - Actions: `apply(env)`, `watch(id)`, `unwatch(id)`, `setForcedLow(id, v)`, `startPublishing(stream)`, `stopPublishing()`, `endStream(memberId)`, `reset()`.
  - Layer rule: on every change in the number of watched streams, or in `forcedLow`/`degraded`, recompute `chooseLayer` for each one, and send `set_layer` only when the layer changes.

- [ ] **Step 1: Failing tests:**
  - `layer.test.ts`:
    - `chooseLayer({watching:1,forcedLow:false,degraded:false})==="high"`; `watching:2` → `"low"`; `forcedLow` → `"low"`; `degraded` → `"low"`.
    - QualityMonitor:
      - 6% loss within 10 s → degraded;
      - 4% → not degraded;
      - 2 freezes → degraded;
      - after degrading, 59 s clean is still degraded, 61 s is not.
  - `media.test.ts` (real RoomSocket over FakeWebSocket, FakeRTCPeerConnection):
    - `watch` sends `{type:"watch",payload:{streamId:"s1",layer:"high"}}`.
    - `watch_offer` → the fake PC receives `setRemoteDescription(offer)` and the answer → `watch_answer` is sent → after `watch_ready` the phase is `"live"`.
    - Watching a second stream sends `set_layer low` for the first one, and the second one starts in `low`.
    - `watch_ended` for one of two streams → the remaining one gets `set_layer high` (Review Focus 5); with `forcedLow` it stays.
    - `stream_ended` removes it from `streams` and closes its PC.
    - An `error` with `ref:"s1"` removes the watch and shows a toast.
    - `reset()` closes every PC.
- [ ] **Step 2: Run** `pnpm --filter @telinha/web test`. Expected: FAIL.
- [ ] **Step 3:** Implement.
- [ ] **Step 4: Run** the tests and `pnpm --filter @telinha/web build`. Expected: PASS and build OK.
- [ ] **Step 5:** Commit `feat(web): lógica de assistir e publicar`.

### Task 6: Telas de assistir e o publicador de teste

**Files:**
- Create:
  - `apps/web/src/components/StreamStage.vue`: grid of watched streams, plus "Ninguém transmitindo ainda" / "Clique numa transmissão para assistir".
  - `apps/web/src/components/StreamTile.vue`:
    - `<video autoplay playsinline>`;
    - name;
    - layer badge `720p`/`360p`;
    - volume slider and mute;
    - "Forçar 360p" checkbox;
    - fullscreen;
    - close (×);
    - "Conectando…" while `connecting`.
  - `apps/web/src/components/DevPublishDialog.vue`:
    - source: "Tela (getDisplayMedia)" or "Padrão de teste": a 1280×720 canvas with movement, at 30 fps, with an embedded time stamp;
    - Iniciar/Parar.
  - `apps/web/src/components/StreamTile.test.ts`.
- Modify:
  - `MemberList.vue`: 🔴 on those who are streaming, plus `👁 N`, and clicking the streamer starts watching. The owner's context menu gets "Encerrar transmissão".
  - `LobbyView.vue`: swap `StagePlaceholder` for `StreamStage`, and add the "Transmitir (teste)" button when `import.meta.env.VITE_DEV_PUBLISH === "true"`.
  - `MemberList.test.ts`.
  - `apps/web/.env.example`: `VITE_DEV_PUBLISH=false`.

- [ ] **Step 1: Failing tests:**
  - `StreamTile.test.ts`:
    - It shows "Conectando…" in `connecting`.
    - It shows "720p" for `high` and "360p" for `low`.
    - Checking "Forçar 360p" calls `media.setForcedLow(id,true)`.
    - The volume slider changes `video.volume`.
  - `MemberList.test.ts`:
    - A member with a stream shows 🔴 and `👁 2`.
    - Clicking the member calls `media.watch(streamId)`.
    - The owner sees "Encerrar transmissão" in the menu of a member who is streaming.
- [ ] **Step 2:** Run, expected FAIL. Implement. Run the tests and the build, expected PASS.
- [ ] **Step 3:** Commit `feat(web): assistir transmissões e publicador de teste`.

### Task 7: E2E de transmissão com a Cloudflare real

**Files:**
- Create: `apps/web/e2e/transmissao.spec.ts`
- Modify: `apps/web/playwright.config.ts` (env `DEV_BROWSER_PUBLISH: "true"` on the server; `VITE_DEV_PUBLISH: "true"` on vite; Chromium `launchOptions.args: ["--autoplay-policy=no-user-gesture-required"]`; Firefox `firefoxUserPrefs: {"media.autoplay.default": 0}`)

- [ ] **Step 1:** The tests are skipped (`test.skip(!process.env.TELINHA_E2E_MEDIA, …)`) when there are no credentials. The server loads `apps/server/.env` on its own.
  - `assiste em 720p e troca para 360p`:
    - A (Chromium) creates the room and streams the "Padrão de teste".
    - B joins and clicks A in the list.
    - Within 15 s, B's `<video>` has `videoWidth === 1280`, and A sees `👁 1`.
    - B checks "Forçar 360p" → within 10 s, `videoWidth === 640`.
  - `grade com duas transmissões fica em 360p`: A and B stream; C watches both, and both tiles reach `videoWidth === 640`. C closes one tile → the other reaches `1280` within 10 s.
  - `fim da transmissão avisa quem assiste`: A stops → B sees "A transmissão terminou" and the tile disappears; A's `👁` returns to 0 (no longer shown).
  - `dono encerra transmissão de outro`: B streams, owner A uses "Encerrar transmissão" → B sees "O dono encerrou sua transmissão".
- [ ] **Step 2: Run** `cd apps/web && TELINHA_E2E_MEDIA=1 pnpm e2e`. Expected: all pass in chromium and firefox. The browser in the "viewer" role runs per project; the publisher is always Chromium (a separate `chromium.launch()`, as in the spike), because the "Padrão de teste" uses `captureStream`, which works in both but was only validated in Chromium.
- [ ] **Step 3:** Commit `test(web): E2E de transmissão com Cloudflare real`.
