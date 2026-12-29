# 02 — Regras da sala: uma transmissão por vez e listas de bloqueio/liberação — FEITO em 2026-12-28

**Spec:** `../../specs/2026-12-28-telinha-revisao-design.md` §2.1 e §2.2.

## Objetivo

- Só **uma transmissão por sala**. Uma segunda é recusada com `room_busy` ("Fulano já está transmitindo.").
- Modo **lista de bloqueio** (`everyone`, padrão): todos transmitem, exceto os bloqueados pelo dono.
- Modo **lista de liberação** (`permitted`): só o dono transmite, e ele libera pessoa por pessoa (já existe).
- O dono continua podendo cortar qualquer transmissão (`end_stream`, já existe).
- Site sem grade: uma área de vídeo só.

## O que já existe

- `room.canShare` (`apps/server/internal/room/room.go:74`), `enforceShareLocked` (`room/media.go:332`), `end_stream`,
  `grant_share`/`revoke_share` e `set_share_policy` (`room/moderation.go`), tabela `lobby_share_permissions`.
- Site: `StreamStage.vue`, `StreamTile.vue`, `stores/media.ts` (várias transmissões e grade), `lib/layer.ts`,
  `MemberList.vue` (menu de contexto), `LobbySettingsDialog.vue`, `AppStreamButton.vue`.

## Tarefas (detalhar com superpowers:writing-plans)

- [x] Backend: migração `lobby_share_blocks` (`lobby_id`, `device_id`, `blocked_by`, `created_at`) + queries sqlc;
      mensagens `block_share`/`unblock_share`; `canShare = dono || (everyone && !bloqueado) || (permitted && liberado)`;
      `Member` ganha `shareBlocked` (ou equivalente) para o site mostrar o estado.
- [x] Backend: `stream_start` recusa com `room_busy` quando já há transmissão de outra pessoa (inclusive pendente);
      o estado da sala diz quem está transmitindo, e o `app_state` também (o app mostra "Fulano está transmitindo").
- [x] Backend: `POST /api/lobbies` aceita o modo inicial (`sharePolicy`, padrão `everyone`).
- [x] Protocolo: regenerar os tipos TS (`tygo`).
- [x] Site: área de vídeo única (sem grade); botão "Transmitir" desativado com o motivo; menu de contexto com
      bloquear/desbloquear ou liberar/tirar conforme o modo; escolha do modo ao criar a sala e nas configurações.
- [x] App: mostrar "Fulano está transmitindo" e desativar o iniciar.
- [x] Testes: Go (regras, `room_busy`, bloquear encerra a transmissão, troca de modo), Vitest, Playwright.

## Verificação (2026-12-28)

- `go test -race ./...` ok (novos: `TestOnlyOneStreamPerRoom`, `TestBlockShareInEveryoneMode`, `TestShareListsSurvivePolicySwitch`,
  `TestShareBlocksLoadedWithRoom`, `TestStreamRequestRoomBusy`, `TestPresenceOfBusyBy`, `TestStoreShareBlocks`,
  `TestStoreCreateWithPolicy`, `TestCreateLobbySharePolicy`; conferido que falham sem o recurso).
- Vitest 91 ok; `cargo test` ok.
- Playwright (Chrome + Firefox, com app e Cloudflare): 32 testes; a grade virou "só uma transmissão por sala"; novos
  "dono bloqueia e desbloqueia" e "sala criada no modo lista de liberação". Um flake de Firefox (transmissão do publicador
  caiu no meio do teste de 720p) não se repetiu em 2 rodadas seguidas.
- Decisões: `busyBy` do app só conta transmissões prontas (a reservada já bloqueia o `stream_start`); o botão
  "Transmitir" do site aparece mesmo sem permissão, com o motivo (resolve o minor 14 do `01`).
