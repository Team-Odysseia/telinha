# Plano 6: Trava de orçamento, corte por ociosidade e painel admin

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:executing-plans. Steps use checkbox (`- [ ]`) syntax.

**Goal:** Proteger a cota grátis da Cloudflare antes de colocar o Telinha no ar. O backend mede o egress, trava em 900 GB, encerra transmissões sem espectadores após 5 minutos, e o admin tem um painel web.

**Architecture:**
- **Medição:** um tick a cada 10 s no `room.Manager` (relógio injetável) soma a estimativa de cada assinatura pronta: `tempo × taxa da camada`. O site reporta `bytesReceived` cumulativo por assinatura a cada 30 s. Por assinatura conta o **maior** dos dois. O `usage.Budget` acumula em memória e grava no Postgres a cada tick.
- **Corte por ociosidade:** um timer por transmissão pronta sem espectadores.
- **Admin:** API `/api/admin/*` com `Authorization: Bearer <ADMIN_SECRET>` e página `/admin` no site.

**Tech Stack:** Go (pgx/sqlc/goose, clockwork), Vue 3 + Pinia, Playwright.

**Spec:** `docs/superpowers/specs/2026-12-21-telinha-design.md` §5.2 (admin), §5.3 (corte), §5.5 (trava).

## Global Constraints

- **Taxas da estimativa:** `high` = 250 000 B/s, `low` = 75 000 B/s e áudio = 16 000 B/s.
- **Cota e trava:**
  - Cota grátis de 1000 GB (`BUDGET_FREE_GB`). GB aqui é 10⁹ bytes.
  - Trava em `BUDGET_LOCK_GB` (900) e aviso em `BUDGET_WARN_PERCENT` (75).
  - O painel admin pode mudar a trava e o aviso; o valor salvo no banco vale mais que o `.env`.
- **O mês começa no dia 1, 00:00 UTC.**
- **Travado:**
  - `stream_start` e `watch` respondem `budget_locked` com "A cota de transmissão do mês acabou. Volta no dia 1.";
  - as transmissões ativas terminam com o motivo `budget_locked`.
- **Destravar e travar à mão:**
  - O admin pode destravar. Isso marca `override` no mês, e a trava automática não volta a disparar naquele mês.
  - Travar manualmente também é possível.
- **Ociosidade:**
  - Uma transmissão pronta com 0 espectadores por 4 min recebe `stream_idle_warning` (só quem transmite) com o aviso "Ninguém está assistindo: sua transmissão para em 1 minuto.".
  - Aos 5 min ela termina com o motivo `idle`, e quem transmite vê "Sua transmissão parou porque ninguém estava assistindo".
  - Um espectador novo zera a contagem.
- **Admin:**
  - O segredo é comparado em tempo constante.
  - 10 falhas por IP em 10 min resultam em 429.
  - O site guarda o segredo só no `sessionStorage`.
  - **Teto de qualidade** (`qualityCap`: `720p` | `360p`): com `360p`, todo pedido `high` vira o rid `b`.

---

### Task 1: Banco: consumo e configurações

**Files:** create `internal/db/migrations/00002_usage.sql`, `internal/db/queries/usage.sql`, `internal/usage/store.go` and `store_test.go`; regenerate sqlc.

- Tables:
  - `usage_periods(period_start date PK, egress_bytes bigint NOT NULL DEFAULT 0, locked bool NOT NULL DEFAULT false, override bool NOT NULL DEFAULT false, locked_at timestamptz)`;
  - `settings(key text PK, value jsonb NOT NULL, updated_at timestamptz NOT NULL DEFAULT now())`.
- `usage.PgStore` provides:
  - `AddEgress(ctx, period time.Time, bytes int64) (total int64, err error)`, implemented as an upsert that returns the total;
  - `GetPeriod(ctx, period) (Period, error)`, which returns a zeroed Period when missing;
  - `SetLock(ctx, period, locked, override bool) error`;
  - `LoadSettings(ctx) (Settings, bool, error)` and `SaveSettings(ctx, Settings) error`, using key `"admin"`.
- `Settings{LockGB, WarnPercent int; QualityCap string; DefaultMaxMembers int}`.
- `PeriodStart(t time.Time) time.Time` returns day 1 UTC of `t`'s month.
- **Tests** (real Postgres via testutil):
  - `TestAddEgressAccumulates` (two calls → sum);
  - `TestPeriodsAreSeparate`;
  - `TestSetLockAndGetPeriod`;
  - `TestSettingsRoundTrip`;
  - `TestPeriodStart`: `2026-12-21T23:59Z` → `2026-12-01`; `2027-01-01T00:00Z` → `2027-01-01`.
- Commit `feat(server): tabelas de consumo e configurações`.

### Task 2: Orçamento e medição nas salas

**Files:**
- Create `internal/usage/budget.go` and `budget_test.go`.
- Modify `room/manager.go` (`Options.Budget`, `Options.MeterInterval`, default 10 s; tick goroutine started in `NewManager` when Budget is set and stopped in `Shutdown`), `room/media.go` (`watch` gains `estimated`, `reported`, `counted int64`; `usage_report` message; lock checks; `lockAll`), `protocol` (`TypeUsageReport` `{streamId, bytes}`, `ErrBudgetLocked`, `ReasonBudgetLocked`).

- `usage.Budget`:
  - `NewBudget(store, clock, limits func() Limits) *Budget`, where `Limits{LockBytes int64}`;
  - `Load(ctx)`: loads the current period;
  - `Add(ctx, bytes) (lockedNow bool)`: adds and persists; returns true when this call crossed the lock (without override);
  - `Locked() bool`;
  - `Snapshot() Usage{PeriodStart, EgressBytes, Locked, Override}`;
  - `SetLock(ctx, locked bool)`: manual; destravar sets override.
  - **Rollover:** when the period changes, it resets in memory and loads the new period.
- **Meter tick:** for each ready watch, `estimated += interval × rate`, then `counted' = max(estimated, reported)`, then `Add(counted' − counted)`. When `Add` returns true, call `Manager.lockAll()`, which ends every stream with `budget_locked`.
- **Tests:**
  - `TestBudgetLocksAtLimit`: limit 100, Add 60 → false, Add 50 → true, `Locked()`.
  - `TestBudgetOverrideNeverRelocks`.
  - `TestBudgetRollsOverMonth`: fake clock crosses into a new month, and `Locked` is false with 0 bytes.
  - `TestMeterEstimatesHighLayer` (room): a ready watch with high video and audio, after 2 ticks of 10 s → Budget received `2×10×(250000+16000)`.
  - `TestMeterUsesReportedWhenLarger`: `usage_report` with 9 000 000 after the first tick → total = 9 000 000 (not a sum).
  - `TestLockEndsStreamsAndRefuses`: crossing the limit → `stream_ended{reason:"budget_locked"}`; a new `stream_start` and a new `watch` get `budget_locked`.
  - `TestQualityCap360MapsHighToB`.
- Commit `feat(server): trava de orçamento e medição de consumo`.

### Task 3: Corte por ociosidade

**Files:** `room/media.go`, `room/media_test.go`, `protocol` (`TypeStreamIdleWarning` `{streamId, secondsLeft}`, `ReasonIdle`), `Options.IdleWarn` (4 min) and `Options.IdleStop` (5 min).

- **Tests:**
  - `TestIdleWarnsThenStops`: ready stream with no viewers. At 4 min the owner receives `stream_idle_warning{secondsLeft:60}` (nobody else does); at 5 min, `stream_ended{reason:"idle"}`.
  - `TestViewerResetsIdle`: at 3 min someone watches (ready); at 6 min it is still alive. The viewer leaves at 6 min → it ends at 11 min.
- Commit `feat(server): encerra transmissão sem espectadores`.

### Task 4: Site: relatório de consumo, aviso de ociosidade e motivos novos

**Files:** `apps/web/src/stores/media.ts` and `media.test.ts`.

- Every 30 s, per watch in `live`, send `usage_report{streamId, bytes}` with the sum of `bytesReceived` across the `inbound-rtp` entries (video + audio).
- `stream_idle_warning` → toast with the Global Constraints text. `stream_ended` of my own with `idle` or `budget_locked` → its text ("A cota de transmissão do mês acabou. Volta no dia 1." for `budget_locked`).
- For whoever is watching, `watch_ended`/`stream_ended` with `budget_locked` shows the quota text instead of "A transmissão terminou".
- **Tests:** `"manda usage_report a cada 30 s"` (fake timers + `pc.stats`), `"aviso de ociosidade"`, and `"cota acabou avisa quem assiste"`.
- Commit `feat(web): relatório de consumo e avisos de ociosidade e cota`.

### Task 5: API admin

**Files:** create `internal/httpapi/admin.go` and `admin_test.go`; modify `router.go` (`Deps.Admin *AdminDeps`, CORS methods `PUT, DELETE` and header `Authorization`), `room/manager.go` (`Snapshot() []RoomSnapshot`, `DeleteRoom(ctx, code) error`, `EjectDevice(id uuid.UUID)`, `EjectIP(ip netip.Addr)`, `protocol.ReasonDeleted = "deleted"`), `lobby/store.go` + queries (`ListGlobalBans`, `DeleteGlobalBan`), `config` (`AdminSecret string env:"ADMIN_SECRET"`).

- **Routes** (all require Bearer; with an empty secret they all return 404):
  - `GET /api/admin/overview` → `{usage:{periodStart, egressGB, freeGB, lockGB, warnPercent, locked, override, projectedGB}, settings, rooms:[{code,name,members:[{id,nickname,ip,isOwner,streaming}],streams}]}`. `projectedGB` = egress ÷ fraction of the month elapsed.
  - `PUT /api/admin/settings`: validates `lockGB` 1..1000, `warnPercent` 1..99, `qualityCap` ∈ {720p, 360p}, `defaultMaxMembers` 2..50.
  - `POST /api/admin/budget/lock` and `POST /api/admin/budget/unlock`.
  - `DELETE /api/admin/rooms/{code}`: everyone receives `removed{reason:"deleted"}`, then soft delete.
  - `POST /api/admin/bans {deviceId?, ip?, blockIp, reason}`: inserts and removes the device (and, with `blockIp`, everyone with that IP) from every room with `banned`.
  - `GET /api/admin/bans`, `DELETE /api/admin/bans/{id}`.
- **Tests:**
  - `TestAdminRequiresSecret` (401 without/with a wrong secret; 404 with an empty `ADMIN_SECRET`);
  - `TestAdminRateLimitsFailures` (the 11th failure → 429);
  - `TestAdminOverview`;
  - `TestAdminSettingsValidation`;
  - `TestAdminDeleteRoomEjects`;
  - `TestAdminGlobalBanEjects`;
  - `TestAdminUnlockOverride`.
- Commit `feat(server): API do painel admin`.

### Task 6: Painel admin no site

**Files:** create `apps/web/src/lib/admin.ts`, `views/AdminView.vue` and `views/AdminView.test.ts`; modify `router.ts` (route `/admin`) and `stores/room.ts` (reason `deleted` → "Essa sala foi apagada pelo administrador").

- **Screen:**
  - Secret form ("Segredo do admin", "Entrar").
  - **"Consumo do mês"** card: `X / 1000 GB`, a bar with marks at the warning and the lock, the projection, and the state "Travado"/"Liberado" with the "Travar agora"/"Destravar" button.
  - **"Configurações"** form: trava (GB), aviso (%), teto de qualidade, pessoas por sala.
  - **"Salas ao vivo"** list: members with their IP, plus "Banir global…" (with a "Bloquear IP" checkbox) and "Apagar sala".
  - **"Bans globais"** list with "Remover".
  - The overview refreshes every 15 s.
- **Tests:**
  - a wrong secret shows "Segredo incorreto";
  - after login it shows the usage `123,4 / 1000 GB`;
  - above the warning it shows "Acima do aviso";
  - "Apagar sala" calls `DELETE`.
- Commit `feat(web): painel admin`.

### Task 7: E2E do admin

**File:** `apps/web/e2e/admin.spec.ts`. Playwright sets `ADMIN_SECRET=segredo-e2e` on the server.

- **Scenarios:**
  - log in as admin;
  - see the created room;
  - "Apagar sala" → the member sees "Essa sala foi apagada pelo administrador";
  - global ban of a member → they see "Você foi banido desta sala" and cannot join any room again.
- Commit `test(web): E2E do painel admin`.
