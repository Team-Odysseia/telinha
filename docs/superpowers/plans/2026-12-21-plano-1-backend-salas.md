# Plano 1: Backend de Salas — Plano de Implementação

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Entregar o backend Go do Telinha com identidade por dispositivo, lobbies com senha opcional, presença em tempo real via WebSocket, dono transferível, moderação e bans, testado de ponta a ponta contra Postgres 18. Este plano não inclui mídia nem Cloudflare.

**Architecture:**
- Um binário Go (`apps/server`) expõe uma API HTTP pequena (criar e consultar lobby) e um WebSocket (`/ws`) por cliente.
- O estado ao vivo das salas (membros, dono atual, conexões) fica em memória no pacote `room`, com um mutex por sala.
- O que precisa persistir (dispositivos, lobbies, permissões, bans) vai para o Postgres 18 via `pgx` + `sqlc`, com migrações `goose` embutidas.
- Timers usam um relógio injetável, para testar a tolerância de 60 s sem esperar.

**Tech Stack:**
- Go 1.27
- chi v5, coder/websocket
- pgx v5, sqlc, goose v3
- caarlos0/env v11, x/time/rate, x/crypto/argon2
- jonboulle/clockwork
- testcontainers-go (postgres:18)
- tygo (tipos TS)

**Spec:** `docs/superpowers/specs/2026-12-21-telinha-design.md`, seções 5.1, 5.2, 6, 6.1 e 8. Os demais planos (mídia/Cloudflare, site, app desktop, trava e admin, distribuição) vêm depois. A ordem está no fim deste documento.

## Global Constraints

- Módulo Go: `github.com/Team-Odysseia/telinha/apps/server`, com Go 1.27.
- Todas as PKs são `uuid PRIMARY KEY DEFAULT uuidv7()`, nativo do Postgres 18. Os testes usam a imagem `postgres:18`.
- **Identidade:**
  - Sem conta. O cliente gera o token de dispositivo: 32 bytes aleatórios em base64url, sem padding.
  - O servidor guarda só o `sha256` do token.
  - MAC address não é usado.
- **IP:**
  - O IP é sinal auxiliar. Um dispositivo novo vindo de um IP que aparece em ban **entra**, marcado como `suspectedEvader`, e a marca só é visível ao dono.
  - O bloqueio duro por IP só acontece em `global_bans` com `block_ip = true`.
- **Lobbies:**
  - Limite padrão de **15** membros (config `DEFAULT_MAX_MEMBERS`).
  - Uma sala vazia é excluída (soft delete) depois de **60 s** de tolerância (config `LOBBY_EMPTY_GRACE`).
  - Códigos de sala nunca são reutilizados.
  - Uma sala criada que ninguém entra também morre após os 60 s.
- **Dono:**
  - Quem cria a sala é dono.
  - Transferência manual pelo dono.
  - Saída do dono com gente na sala: o cargo vai para o membro com o `joinedAt` mais antigo.
  - Não existe cargo de "criador" nem de moderador.
- **Senha:**
  - Opcional, guardada com hash argon2id (string PHC).
  - Trocar a senha não expulsa quem já está dentro.
  - Tentativas erradas: no máximo **5 a cada 5 minutos** por par (IP, dispositivo).
- **Política de transmissão:** `everyone` (padrão) ou `permitted`. `canShare` = é o dono **ou** a política é `everyone` **ou** tem permissão concedida.
- Permissões e bans de lobby deixam de valer quando a sala morre.
- **Nickname:** trim, de 1 a 24 runas, sem caracteres de controle. Colisão dentro da sala vira `nick (2)`, `nick (3)` e assim por diante.
- **Nome da sala:** trim, de 1 a 40 runas.
- **Senha:** de 1 a 64 runas.
- Mensagens ao usuário em PT-BR.

## Review Focus

1. **Mesmo dispositivo entra duas vezes** (duas abas) na mesma sala: a sessão antiga é substituída (`removed{reason:"replaced"}`) e não aparece um membro duplicado. Teste na Task 6.
2. **A última pessoa dá F5** (sai e volta em menos de 60 s): a sala sobrevive e o código continua válido. Teste na Task 6.
3. **O dono cai** com mais gente na sala: quem entrou há mais tempo vira dono, e o dono novo é gravado no banco. Teste na Task 6.
4. **Força bruta na senha:** a 6ª tentativa errada em 5 minutos recebe `rate_limited`, mesmo que a senha esteja certa. Teste na Task 6.
5. **Nickname problemático** (só espaços, 30 caracteres, `\n`, duplicado): o servidor rejeita com `invalid_request` ou acrescenta o sufixo. Teste na Task 6.

---

## Estrutura de arquivos

```
package.json                       # raiz do monorepo (scripts), pnpm
pnpm-workspace.yaml                # apps/*, packages/*
.github/workflows/server.yml       # CI: go test
apps/server/
  go.mod
  Dockerfile
  sqlc.yaml
  tygo.yaml
  cmd/telinha/main.go              # wiring
  internal/config/config.go        # env → Config
  internal/httpapi/router.go       # chi router, /healthz, monta /api e /ws
  internal/httpapi/lobbies.go      # POST /api/lobbies, GET /api/lobbies/{code}
  internal/httpapi/clientip.go     # ClientIP()
  internal/db/migrate.go           # goose embutido
  internal/db/migrations/00001_init.sql
  internal/db/queries/*.sql        # sqlc
  internal/db/sqlc/                # gerado (commitado)
  internal/testutil/pg.go          # Postgres 18 via testcontainers
  internal/identity/identity.go    # token parse/hash, Store.Upsert
  internal/lobby/lobby.go          # tipos, NewCode, validações
  internal/lobby/password.go       # argon2id
  internal/lobby/store.go          # PgStore (implementa room.Store + Create)
  internal/protocol/protocol.go    # envelopes e mensagens (fonte dos tipos TS)
  internal/room/room.go            # Room: membros, dono, moderação
  internal/room/manager.go         # Manager: salas por código, Join, timers
  internal/room/fake_test.go       # FakeStore e FakeConn para testes
  internal/ws/handler.go           # /ws: handshake, join, loop de leitura
  internal/ws/conn.go              # Conn com fila de saída
packages/protocol/src/index.ts     # gerado pelo tygo (commitado)
```

---

### Task 1: Esqueleto do monorepo e servidor com /healthz

**Files:**
- Create: `package.json`, `pnpm-workspace.yaml`, `apps/server/go.mod`, `apps/server/cmd/telinha/main.go`, `apps/server/internal/config/config.go`, `apps/server/internal/httpapi/router.go`, `apps/server/Dockerfile`
- Test: `apps/server/internal/httpapi/router_test.go`, `apps/server/internal/config/config_test.go`

**Interfaces:**
- Produces:
  - `config.Config{Port int (env PORT, default 8080); DatabaseURL string (env DATABASE_URL, obrigatório); AllowedOrigins []string (env ALLOWED_ORIGINS, separado por vírgula); ClientIPHeader string (env CLIENT_IP_HEADER, default ""); DefaultMaxMembers int (env DEFAULT_MAX_MEMBERS, default 15); LobbyEmptyGrace time.Duration (env LOBBY_EMPTY_GRACE, default 60s)}`
  - `config.Load() (Config, error)`
  - `httpapi.NewRouter(deps Deps) http.Handler`, onde `Deps` começa vazio e ganha campos nas Tasks 5 e 8.

- [ ] **Step 1: Escrever os testes que falham**
  - `TestHealthz`: `GET /healthz` → 200, corpo `ok`.
  - `TestLoadDefaults`: com só `DATABASE_URL` setado → `Port==8080`, `DefaultMaxMembers==15`, `LobbyEmptyGrace==60*time.Second`.
  - `TestLoadRequiresDatabaseURL`: sem `DATABASE_URL` → erro.
- [ ] **Step 2: Rodar e ver falhar.** `cd apps/server && go test ./...` deve falhar com símbolos indefinidos.
- [ ] **Step 3: Implementar**
  - `config.Load` com `caarlos0/env/v11`.
  - `NewRouter` com chi e os middlewares `RealIP` **desligado** (o IP é resolvido por `ClientIP`, Task 3), `Recoverer` e `slog`.
  - `main.go`: carregar `apps/server/.env` se existir (`github.com/joho/godotenv`, ignorando a ausência; em produção o Railway injeta as variáveis), carregar a config, montar o router e `http.ListenAndServe` com shutdown gracioso em SIGTERM. O `.env.example` já existe e não deve ser alterado sem necessidade.
  - Raiz: `pnpm-workspace.yaml` com `apps/*` e `packages/*`, e `package.json` com `"private": true` e `"packageManager": "pnpm@<versão estável atual>"`.
  - `Dockerfile` multi-stage: `golang:1.27` builda `./cmd/telinha` com `CGO_ENABLED=0`, e o runtime é `gcr.io/distroless/static`.
- [ ] **Step 4: Rodar e ver passar.** `go test ./...` → PASS. `docker build apps/server` deve concluir.
- [ ] **Step 5: Commit.** `git commit -m "feat(server): esqueleto do monorepo e /healthz"`

---

### Task 2: Banco: migração inicial, sqlc e Postgres 18 de teste

**Files:**
- Create: `apps/server/internal/db/migrations/00001_init.sql`, `apps/server/internal/db/migrate.go`, `apps/server/sqlc.yaml`, `apps/server/internal/db/queries/devices.sql`, `apps/server/internal/db/queries/lobbies.sql`, `apps/server/internal/db/queries/moderation.sql`, `apps/server/internal/testutil/pg.go`
- Test: `apps/server/internal/db/migrate_test.go`

**Interfaces:**
- Produces:
  - `db.Migrate(ctx context.Context, pool *pgxpool.Pool) error`, com goose e `embed.FS`.
  - `testutil.NewPool(t *testing.T) *pgxpool.Pool`: sobe um `postgres:18` (um container por pacote de teste, via `sync.Once`), cria um database novo por teste, roda `db.Migrate` e registra a limpeza.
  - O pacote gerado `internal/db/sqlc`, com as queries abaixo.
- **Schema de `00001_init.sql`:**
  - `devices(id uuid pk default uuidv7(), token_hash bytea not null unique, last_nickname text not null, last_ip inet, created_at timestamptz not null default now(), last_seen_at timestamptz not null default now())`
  - `lobbies(id uuid pk default uuidv7(), code text not null unique, name text not null, owner_device_id uuid references devices(id), password_hash text, share_policy text not null default 'everyone' check (share_policy in ('everyone','permitted')), max_members int not null, created_at timestamptz not null default now(), deleted_at timestamptz)`
  - `lobby_share_permissions(lobby_id uuid references lobbies(id), device_id uuid references devices(id), granted_by uuid references devices(id), created_at timestamptz default now(), primary key(lobby_id, device_id))`
  - `lobby_bans(id uuid pk default uuidv7(), lobby_id uuid not null references lobbies(id), device_id uuid not null references devices(id), ip inet, banned_by uuid not null references devices(id), created_at timestamptz not null default now())`
  - `global_bans(id uuid pk default uuidv7(), device_id uuid references devices(id), ip inet, block_ip boolean not null default false, reason text not null default '', created_at timestamptz not null default now(), check (device_id is not null or ip is not null))`
  - Índices em `lobby_bans(lobby_id, device_id)`, `lobby_bans(lobby_id, ip)`, `global_bans(device_id)` e `global_bans(ip)`.
- **Queries sqlc (nomes exatos, usados pela Task 4):**
  - `UpsertDevice`, `CreateLobby`, `GetLiveLobbyByCode` (com `deleted_at IS NULL`), `SetLobbyOwner`, `SoftDeleteLobby`, `SetLobbySharePolicy`, `SetLobbyPasswordHash`
  - `GrantShare` (`ON CONFLICT DO NOTHING`), `RevokeShare`, `ListSharePermissions`
  - `AddLobbyBan`, `IsLobbyBanned`, `IsGloballyBanned` (por device), `IsIPHardBlocked` (`global_bans` com `block_ip` e o ip igual), `IsIPFlagged` (ip presente em `global_bans` **ou** em `lobby_bans` daquele lobby)
- **Config do sqlc:** engine postgresql, `sql_package: pgx/v5`. Overrides: `uuid` → `github.com/google/uuid.UUID`; `inet` → `net/netip.Addr`, que o pgx v5 suporta. Se o sqlc recusar, use `netip.Prefix` e converta na Task 4.

- [ ] **Step 1: Escrever o teste que falha.** `TestMigrateCreatesUUIDv7`: com `pool := testutil.NewPool(t)`, inserir um device via `UpsertDevice` e checar `id.Version() == 7`.
- [ ] **Step 2: Rodar e ver falhar.** `go test ./internal/db/...` deve falhar.
- [ ] **Step 3: Implementar** a migração, o `migrate.go` e o `sqlc.yaml`, e rodar `go run github.com/sqlc-dev/sqlc/cmd/sqlc@latest generate` em `apps/server`. Commitar o código gerado.
- [ ] **Step 4: Rodar e ver passar.** `go test ./internal/db/...` → PASS. Precisa de Docker rodando.
- [ ] **Step 5: Commit.** `git commit -m "feat(server): schema inicial em Postgres 18 com UUIDv7"`

---

### Task 3: Identidade de dispositivo e IP do cliente

**Files:**
- Create: `apps/server/internal/identity/identity.go`, `apps/server/internal/httpapi/clientip.go`
- Test: `apps/server/internal/identity/identity_test.go`, `apps/server/internal/httpapi/clientip_test.go`

**Interfaces:**
- Consumes: `sqlc.Queries.UpsertDevice` (Task 2).
- Produces:
  - `identity.ParseToken(s string) ([]byte, error)`: base64url sem padding que decodifica para exatamente 32 bytes. Fora disso, devolve `identity.ErrInvalidToken`.
  - `identity.HashToken(raw []byte) []byte` (sha256).
  - `identity.Store{q *sqlc.Queries}` e `NewStore(pool *pgxpool.Pool) *Store`.
  - `(*Store).Upsert(ctx, tokenHash []byte, nickname string, ip netip.Addr) (uuid.UUID, error)`: atualiza `last_nickname`, `last_ip` e `last_seen_at`.
  - `httpapi.ClientIP(r *http.Request, header string) netip.Addr`:
    - `header == ""` → IP do `RemoteAddr`.
    - `header == "X-Forwarded-For"` → **última** entrada da lista.
    - Qualquer outro header (ex.: `CF-Connecting-IP`) → o valor dele.
    - Valor inválido → cai para o `RemoteAddr`.

- [ ] **Step 1: Escrever os testes que falham.**
  - `TestParseToken`: um token válido de 32 bytes passa. 31 bytes, padding `=` e caracteres fora de base64url → `ErrInvalidToken`.
  - `TestUpsertSameTokenSameID`: dois upserts com o mesmo hash devolvem o mesmo UUID, e o segundo nickname é gravado.
  - `TestClientIP`: tabela com os quatro casos acima. Exemplo: `X-Forwarded-For: 1.1.1.1, 2.2.2.2` → `2.2.2.2`.
- [ ] **Step 2: Rodar e ver falhar.** `go test ./internal/identity/... ./internal/httpapi/...`
- [ ] **Step 3: Implementar** conforme as assinaturas.
- [ ] **Step 4: Rodar e ver passar.**
- [ ] **Step 5: Commit.** `git commit -m "feat(server): identidade por dispositivo e IP do cliente"`

---

### Task 4: Domínio e store de lobby

**Files:**
- Create: `apps/server/internal/lobby/lobby.go`, `apps/server/internal/lobby/password.go`, `apps/server/internal/lobby/store.go`
- Test: `apps/server/internal/lobby/lobby_test.go`, `apps/server/internal/lobby/password_test.go`, `apps/server/internal/lobby/store_test.go`

**Interfaces:**
- Consumes: as queries sqlc da Task 2.
- Produces:
  - `lobby.Lobby{ID uuid.UUID; Code, Name string; OwnerDeviceID *uuid.UUID; PasswordHash *string; SharePolicy string; MaxMembers int; CreatedAt time.Time}`
  - Constantes `lobby.PolicyEveryone = "everyone"` e `lobby.PolicyPermitted = "permitted"`.
  - `lobby.ErrNotFound`.
  - `lobby.NewCode() string`: 8 caracteres de `ABCDEFGHJKLMNPQRSTUVWXYZ23456789`, via `crypto/rand`.
  - `lobby.NormalizeName(s string) (string, error)`, `lobby.NormalizeNickname(s string) (string, error)` e `lobby.ValidatePassword(s string) error`, com as regras das Global Constraints. O erro é `lobby.ErrInvalidInput`.
  - `lobby.HashPassword(pw string) (string, error)` e `lobby.VerifyPassword(phc, pw string) bool`: argon2id com m=64MiB, t=1, p=4, salt de 16 bytes e chave de 32, no formato PHC `$argon2id$v=19$m=65536,t=1,p=4$<salt>$<hash>`. A comparação usa tempo constante.
  - `lobby.PgStore` e `NewPgStore(pool) *PgStore`, com os métodos:
    - `Create(ctx, CreateParams{Name string; PasswordHash *string; OwnerDeviceID uuid.UUID; MaxMembers int}) (Lobby, error)`: gera o código, tenta de novo até 5 vezes em violação de unique e devolve o Lobby.
    - `GetLiveByCode(ctx, code string) (Lobby, error)`: devolve `ErrNotFound` se o lobby não existe ou foi excluído.
    - `SetOwner(ctx, lobbyID, deviceID uuid.UUID) error`, `SoftDelete(ctx, lobbyID uuid.UUID) error`
    - `SetSharePolicy(ctx, lobbyID uuid.UUID, policy string) error`, `SetPasswordHash(ctx, lobbyID uuid.UUID, hash *string) error`
    - `GrantShare(ctx, lobbyID, deviceID, grantedBy uuid.UUID) error`, `RevokeShare(ctx, lobbyID, deviceID uuid.UUID) error`, `ListSharePermissions(ctx, lobbyID uuid.UUID) ([]uuid.UUID, error)`
    - `AddLobbyBan(ctx, lobbyID, deviceID uuid.UUID, ip netip.Addr, bannedBy uuid.UUID) error`, `IsLobbyBanned(ctx, lobbyID, deviceID uuid.UUID) (bool, error)`
    - `IsGloballyBanned(ctx, deviceID uuid.UUID) (bool, error)`, `IsIPHardBlocked(ctx, ip netip.Addr) (bool, error)`, `IsIPFlagged(ctx, lobbyID uuid.UUID, ip netip.Addr) (bool, error)`

  Esses métodos formam `room.Store` (Task 6).

- [ ] **Step 1: Escrever os testes que falham.**
  - `TestNewCodeAlphabet`: 1.000 códigos, todos com 8 caracteres do alfabeto.
  - `TestNormalizeNickname`: `"  ana  "` → `"ana"`. `"   "`, 25 runas e `"a\nb"` → `ErrInvalidInput`. 24 emojis → ok.
  - `TestNormalizeName`: o limite é 40.
  - `TestPasswordRoundTrip`: `VerifyPassword(HashPassword("segredo"), "segredo")` é true, e com `"errado"` é false. O hash começa com `$argon2id$`.
  - `TestStoreCreateAndGet`: depois de Create, `GetLiveByCode` acha. Depois de `SoftDelete`, devolve `ErrNotFound`.
  - `TestStoreBansAndFlags`: depois de `AddLobbyBan(L, D1, 10.0.0.1)`:
    - `IsLobbyBanned(L, D1)` é true.
    - `IsIPFlagged(L, 10.0.0.1)` é true.
    - `IsIPFlagged(OutroLobby, 10.0.0.1)` é false.
    - Um `global_bans` com o ip `10.0.0.9` e `block_ip=true` faz `IsIPHardBlocked(10.0.0.9)` true e `IsIPFlagged(qualquer, 10.0.0.9)` true.
  - `TestStoreSharePermissions`: Grant duas vezes não dá erro, List devolve um item, e depois de Revoke a lista fica vazia.
- [ ] **Step 2: Rodar e ver falhar.** `go test ./internal/lobby/...`
- [ ] **Step 3: Implementar** conforme as assinaturas.
- [ ] **Step 4: Rodar e ver passar.**
- [ ] **Step 5: Commit.** `git commit -m "feat(server): domínio e persistência de lobbies"`

---

### Task 5: API HTTP de lobbies

**Files:**
- Create: `apps/server/internal/httpapi/lobbies.go`
- Modify: `apps/server/internal/httpapi/router.go`, `apps/server/cmd/telinha/main.go`
- Test: `apps/server/internal/httpapi/lobbies_test.go`

**Interfaces:**
- Consumes: `identity.Store`, `lobby.PgStore`, `ClientIP`.
- Produces:
  - Campos de `httpapi.Deps`: `Identity *identity.Store; Lobbies LobbyCreator; Rooms RoomNotifier; Config config.Config`
  - `type LobbyCreator interface { Create(...); GetLiveByCode(...); IsGloballyBanned(...); IsIPHardBlocked(...) }`, com as mesmas assinaturas da Task 4.
  - `type RoomNotifier interface { LobbyCreated(l lobby.Lobby) }`, implementado pelo `room.Manager` na Task 6, para iniciar o timer de 60 s.
  - `POST /api/lobbies`:
    - Corpo JSON `{"name","password"?,"nickname","deviceToken"}`.
    - Responde `201 {"code"}`.
    - Erros: `400 {"error":"invalid_request"}`, `403 {"error":"banned"}` (ban global do device ou IP bloqueado) e `429 {"error":"rate_limited"}`. O limite é de **5 criações por minuto por IP**, com `x/time/rate` por IP num mapa com expiração.
  - `GET /api/lobbies/{code}`:
    - `200 {"code","name","hasPassword"}`.
    - `404 {"error":"lobby_not_found"}`, também para lobbies excluídos.
  - CORS: permite as origens de `AllowedOrigins`.

- [ ] **Step 1: Escrever os testes que falham.** Com `httptest` e o banco real:
  - `TestCreateLobby201`: depois de criar, o GET devolve `hasPassword=false`.
  - `TestCreateLobbyWithPassword`: `hasPassword=true`.
  - `TestCreateLobbyInvalidName400`: o nome só tem espaços.
  - `TestCreateLobbyBannedDevice403`.
  - `TestCreateLobbyRateLimit`: a 6ª criação no mesmo minuto, do mesmo IP, recebe 429.
  - `TestGetUnknown404`.
  - `TestCreateNotifiesRooms`: um `RoomNotifier` falso recebe o lobby criado.
- [ ] **Step 2: Rodar e ver falhar.**
- [ ] **Step 3: Implementar.** O dono gravado é o device do criador.
- [ ] **Step 4: Rodar e ver passar.**
- [ ] **Step 5: Commit.** `git commit -m "feat(server): API de criação e consulta de lobbies"`

---

### Task 6: Salas ao vivo: entrar, presença, dono e ciclo de vida

**Files:**
- Create: `apps/server/internal/protocol/protocol.go`, `apps/server/internal/room/room.go`, `apps/server/internal/room/manager.go`, `apps/server/internal/room/fake_test.go`
- Test: `apps/server/internal/room/manager_test.go`

**Interfaces:**
- Consumes: os métodos do `lobby.PgStore` (Task 4), via interface; e `lobby.VerifyPassword` e `lobby.NormalizeNickname`.
- Produces:

**`protocol` (fonte dos tipos TS):**
- `Envelope{Type string \`json:"type"\`; Payload json.RawMessage \`json:"payload,omitempty"\`}`
- **Tipos de mensagem do cliente:** `join`, `kick`, `ban`, `transfer_owner`, `set_share_policy`, `grant_share`, `revoke_share`, `set_password`
- **Tipos de mensagem do servidor:** `room_state`, `member_joined`, `member_left`, `member_updated`, `owner_changed`, `lobby_updated`, `removed`, `error`
- **Payloads:**
  - `JoinRequest{LobbyCode, Nickname, DeviceToken string; Password *string}`
  - `TargetRequest{MemberID string}`
  - `SetSharePolicyRequest{Policy string}`
  - `SetPasswordRequest{Password *string}`, onde `nil` remove a senha
  - `LobbyInfo{Code, Name string; HasPassword bool; SharePolicy string; MaxMembers int}`
  - `Member{ID, Nickname string; IsOwner, CanShare bool; JoinedAt time.Time; SuspectedEvader bool \`json:"suspectedEvader,omitempty"\`}`. `ID` é o UUID do device.
  - `RoomState{Lobby LobbyInfo; You string; Members []Member}`
  - `MemberLeft{MemberID, Reason string}`, com Reason `left`, `kicked`, `banned` ou `replaced`
  - `OwnerChanged{MemberID string}`
  - `Removed{Reason string}`, com Reason `kicked`, `banned` ou `replaced`
  - `Error{Code, Message string}`
- **Códigos de erro:** `lobby_not_found`, `banned`, `password_required`, `wrong_password`, `lobby_full`, `forbidden`, `rate_limited`, `invalid_request`

**`room`:**
- `type Store interface`: os métodos de `lobby.PgStore` listados na Task 4, exceto `Create`.
- `type Conn interface { Send(protocol.Envelope); Close(reason string) }`. `Send` não bloqueia (o buffer fica na Task 8).
- `type Options struct { EmptyGrace time.Duration; PasswordAttempts int /*5*/; PasswordWindow time.Duration /*5m*/ }`
- `NewManager(store Store, clock clockwork.Clock, opts Options) *Manager`
- `(*Manager).LobbyCreated(l lobby.Lobby)`: inicia o timer de tolerância da sala vazia.
- `(*Manager).Join(ctx, JoinParams{LobbyCode, Nickname string; DeviceID uuid.UUID; IP netip.Addr; Password *string; Conn Conn}) (*Session, *protocol.Error)`
- `(*Session).MemberID() string`
- `(*Session).Handle(ctx, env protocol.Envelope) *protocol.Error`, que nesta task responde só `invalid_request` (a moderação entra na Task 7).
- `(*Session).Leave()`

**Ordem de validação no `Join`:**
1. Lobby vivo; senão `lobby_not_found`.
2. Device globalmente banido, ou IP hard-blocked → `banned`.
3. Ban de lobby do device → `banned`.
4. Rate limit de senha do par (IP, device) estourado → `rate_limited`.
5. Senha exigida e ausente → `password_required`. Senha errada → `wrong_password`, e conta uma tentativa.
6. Lotação: se o device já está na sala, não conta como vaga nova. Lotada → `lobby_full`.
7. Nickname normalizado; inválido → `invalid_request`.
8. Entra:
   - Se o device já estava, a sessão antiga recebe `removed{replaced}`, `Close` e é trocada, mantendo o `JoinedAt` original.
   - `suspectedEvader = IsIPFlagged(...)`.
   - Cancela o timer de sala vazia.
   - Envia `room_state` ao novo membro e `member_joined` aos outros.

**Saída e ciclo de vida:**
- **Saída (`Leave`):** remove o membro e envia `member_left{left}`. Se quem saiu era o dono e ainda há gente, o dono passa ao `JoinedAt` mais antigo: `SetOwner` no banco, e `owner_changed` mais `member_updated` para todos. Se a sala ficou vazia, inicia o timer.
- **Timer disparado com a sala ainda vazia:** chama `SoftDelete` e remove a sala do Manager. Um Join depois disso recebe `lobby_not_found`.
- **Visibilidade de `SuspectedEvader`:** só aparece nos payloads enviados ao dono. Para os outros, o campo vai false.

- [ ] **Step 1: Escrever os testes que falham.** Usar `FakeStore` (em memória) e `FakeConn`, que grava os envelopes, além de `clockwork.NewFakeClock()`.
  - `TestJoinSendsRoomStateAndBroadcasts`
  - `TestJoinUnknownLobby`: `lobby_not_found`.
  - `TestJoinGloballyBanned`, `TestJoinHardBlockedIP` e `TestJoinLobbyBanned`: todos `banned`.
  - `TestJoinFlaggedIPEntersAsSuspect`: entra; o dono vê `suspectedEvader=true` e outro membro vê false.
  - `TestPasswordRequiredAndWrong`
  - `TestPasswordRateLimit`: 5 senhas erradas e depois a 6ª tentativa, com a senha certa, recebe `rate_limited`. Avançar o relógio 5 min e a entrada passa.
  - `TestLobbyFull`: com `MaxMembers=2`, a 3ª pessoa recebe `lobby_full`, mas o mesmo device da 2ª reentra sem problema.
  - `TestNicknameRules`: `"   "` → `invalid_request`. Dois "ana" viram `ana` e `ana (2)`.
  - `TestSameDeviceReplacesSession`: a conexão antiga recebe `removed{replaced}` e a lista continua com 1 membro.
  - `TestOwnerLeavesTransfersToOldest`: com A (dono), B e C entrando nessa ordem, A sai → B vira dono, `owner_changed{B}` chega a todos e `FakeStore.Owner == B`.
  - `TestEmptyLobbyDeletedAfterGrace`: o último sai, o relógio avança 59 s e a sala ainda existe; avança mais 2 s, `SoftDelete` é chamado e o Join seguinte recebe `lobby_not_found`.
  - `TestRejoinWithinGraceKeepsLobby`: sai, avança 30 s, entra de novo, avança 60 s, e a sala continua viva.
  - `TestCreatedButNeverJoinedIsDeleted`: depois de `LobbyCreated(l)`, avançar 61 s chama `SoftDelete`.
- [ ] **Step 2: Rodar e ver falhar.** `go test ./internal/room/...`
- [ ] **Step 3: Implementar.** Usar um `sync.Mutex` por `Room` e um mutex no mapa do `Manager`, e nunca chamar o `Store` segurando o mutex do Manager. Timers via `clock.AfterFunc`.
- [ ] **Step 4: Rodar e ver passar**, também com `go test -race ./internal/room/...`.
- [ ] **Step 5: Commit.** `git commit -m "feat(server): salas ao vivo com presença, dono e ciclo de vida"`

---

### Task 7: Moderação dentro da sala

**Files:**
- Modify: `apps/server/internal/room/room.go`, `apps/server/internal/room/manager.go`
- Test: `apps/server/internal/room/moderation_test.go`

**Interfaces:**
- Consumes: `Session.Handle` (Task 6) e o `Store`.
- Produces: o `Handle` passa a tratar as mensagens abaixo. Exceto onde indicado, **só o dono** pode enviá-las; qualquer outra pessoa recebe `forbidden`. Agir sobre si mesmo em `kick`, `ban` ou `transfer_owner` → `invalid_request`. Um `MemberID` inexistente → `invalid_request`.
  - **`kick{memberId}`:** o alvo recebe `removed{kicked}` e `Close`. Os outros recebem `member_left{kicked}`. O alvo pode voltar.
  - **`ban{memberId}`:** `AddLobbyBan(lobby, alvo, ipDoAlvo, dono)`. Depois disso o alvo recebe `removed{banned}`, os outros recebem `member_left{banned}`, e um novo Join desse device recebe `banned`.
  - **`transfer_owner{memberId}`:** `SetOwner` no banco, e `owner_changed` mais `member_updated` dos dois membros envolvidos.
  - **`set_share_policy{policy}`:** só aceita `everyone` ou `permitted`. Chama `SetSharePolicy`, envia `lobby_updated` e um `member_updated` de cada membro cujo `CanShare` mudou.
  - **`grant_share{memberId}` e `revoke_share{memberId}`:** `GrantShare` ou `RevokeShare`, e `member_updated` do alvo. As permissões são carregadas via `ListSharePermissions` quando a sala é aberta em memória.
  - **`set_password{password|null}`:** valida com `ValidatePassword`, calcula o hash, chama `SetPasswordHash` e envia `lobby_updated` (`hasPassword`). **Ninguém é expulso.**

- [ ] **Step 1: Escrever os testes que falham.**
  - `TestNonOwnerCannotModerate`: as 7 mensagens vindas de um não-dono recebem `forbidden`.
  - `TestKickThenRejoin`
  - `TestBanBlocksRejoinAndFlagsIP`: depois do ban, outro device vindo do IP do banido entra com `suspectedEvader=true` para o dono.
  - `TestTransferOwner`: depois da transferência, o dono antigo recebe `forbidden` ao tentar `kick`.
  - `TestSharePolicyPermitted`: com a política `permitted`, B fica `CanShare=false` e o dono continua true. Depois de `grant_share(B)`, B fica true. Depois de `revoke_share(B)`, false.
  - `TestSetPasswordKeepsMembers`: depois de definir uma senha, os membros continuam na sala, um novo Join sem senha recebe `password_required`, e `lobby_updated.hasPassword` é true. Com `set_password(null)`, entrar sem senha volta a funcionar.
  - `TestSelfTargetInvalid`
- [ ] **Step 2: Rodar e ver falhar.**
- [ ] **Step 3: Implementar.**
- [ ] **Step 4: Rodar e ver passar**, também com `-race`.
- [ ] **Step 5: Commit.** `git commit -m "feat(server): moderação de sala"`

---

### Task 8: Transporte WebSocket, tipos TS e teste ponta a ponta

**Files:**
- Create: `apps/server/internal/ws/handler.go`, `apps/server/internal/ws/conn.go`, `apps/server/tygo.yaml`, `packages/protocol/package.json`, `packages/protocol/src/index.ts` (gerado)
- Modify: `apps/server/internal/httpapi/router.go`, `apps/server/cmd/telinha/main.go`
- Test: `apps/server/internal/ws/e2e_test.go`

**Interfaces:**
- Consumes: `room.Manager.Join`, `Session.Handle` e `Session.Leave`; `identity.ParseToken`, `HashToken` e `Store.Upsert`; `httpapi.ClientIP`.
- Produces:
  - `ws.Handler(mgr *room.Manager, ids *identity.Store, cfg config.Config, opts ws.Options) http.Handler`, montado em `GET /ws`, onde `ws.Options{JoinTimeout time.Duration /*10s em produção*/}`.
  - **Aceitar a conexão:** `websocket.Accept` com `OriginPatterns` vindo de `AllowedOrigins`.
  - **Primeira mensagem:** precisa ser `join` em até **10 s**; senão, fecha com o status 4000 e o motivo `join_timeout`.
  - **Join:** valida o token (inválido → `error{invalid_request}` e fecha), faz o Upsert do device com o nickname e o IP, e chama `mgr.Join`.
  - **Join com erro:** envia `error{code}` e fecha com o status 4001. Com sucesso, o loop de leitura repassa cada envelope ao `Session.Handle` e responde `error{...}` quando ele devolve erro.
  - **Rate limit:** 20 mensagens por segundo, com burst de 40. Ao estourar, responde `error{rate_limited}` e descarta a mensagem.
  - **`ws.conn` implementa `room.Conn`:** fila de saída com buffer de 64 e uma goroutine escritora. Com a fila cheia, a conexão fecha (cliente lento). `Close(reason)` fecha com o status 4002 e o motivo.
  - Uma desconexão de qualquer tipo chama `Session.Leave()` exatamente uma vez.
  - **Tipos TS:** `tygo generate` converte `internal/protocol` em `packages/protocol/src/index.ts`. O `packages/protocol/package.json` tem `name: "@telinha/protocol"`.

- [ ] **Step 1: Escrever os testes que falham.** Com `httptest.NewServer`, o router completo, o Postgres real e o cliente `coder/websocket`. O `LobbyEmptyGrace` é curto no teste (200 ms), com relógio real.
  - `TestE2EJoinAndPresence`: criar o lobby via POST. A entra e recebe `room_state`. B entra; A recebe `member_joined`. B fecha o socket; A recebe `member_left{left}`.
  - `TestE2EJoinTimeout`: sem mensagem por 10 s → fechamento com o status 4000. No teste, `Options.JoinTimeout` = 100 ms.
  - `TestE2EBadToken`
  - `TestE2EWrongPasswordClosesWith4001`
  - `TestE2EKickClosesTarget`: o alvo recebe `removed{kicked}` e o fechamento com 4002.
  - `TestE2ELobbyGoneAfterGrace`: todos saem, espera 300 ms, e o `GET /api/lobbies/{code}` devolve 404.
- [ ] **Step 2: Rodar e ver falhar.**
- [ ] **Step 3: Implementar** o handler e o conn, ligar o Manager no `main.go` (`clockwork.NewRealClock()` e as `Options` da config, com `LobbyCreated` vindo da API HTTP) e configurar o `tygo.yaml`. Rodar `go run github.com/gzuidhof/tygo@latest generate` e commitar o TS gerado.
- [ ] **Step 4: Rodar e ver passar.** `go test -race ./...` → PASS. `git diff --exit-code packages/protocol` depois de gerar de novo não mostra diferença.
- [ ] **Step 5: Commit.** `git commit -m "feat(server): WebSocket de salas e tipos TS do protocolo"`

---

### Task 9: CI

**Files:**
- Create: `.github/workflows/server.yml`

**Interfaces:**
- Produces: um job `server`, disparado por push e PR que mexam em `apps/server/**`, rodando em `ubuntu-latest` com `actions/setup-go` (versão do `go.mod`). Os passos são:
  - `go vet ./...`
  - `go test -race ./...`, já que os testcontainers funcionam no runner
  - `sqlc diff`
  - geração do tygo seguida de `git diff --exit-code`

- [ ] **Step 1: Criar o workflow.**
- [ ] **Step 2: Fazer push da branch e verificar** com `gh run watch`: o job `server` deve ficar verde.
- [ ] **Step 3: Commit** (se houver ajuste). `git commit -m "ci: testes do servidor"`

---

## Planos seguintes (fora deste plano)

0. **Protótipo descartável de mídia (antes do Plano 2):** um app Rust mínimo com `libwebrtc` publica a tela em 720p30, com simulcast, no Cloudflare Realtime, via um backend mínimo, e uma página assiste no Chrome e no Firefox. Precisa de um app Realtime criado na conta Cloudflare (App ID e token).
1. **Plano 2: Mídia no backend.** Cliente da API do Cloudflare Realtime, `start_stream`/`subscribe`/`set_layer`, proxy de SDP e `canShare` aplicado à transmissão.
2. **Plano 3: Site (Vue).** Criar e entrar em salas, assistir, grade, moderação e a página de instalação.
3. **Plano 4: App Tauri.** Pareamento, captura e áudio no Windows.
4. **Plano 5:** Captura no Linux (X11 + PulseAudio) e no macOS, e depois Wayland.
5. **Plano 6:** Trava de orçamento, corte por ociosidade, miniaturas e painel admin.
6. **Plano 7:** Distribuição: tauri-action, updater e deploy no Railway e no Cloudflare Pages.
