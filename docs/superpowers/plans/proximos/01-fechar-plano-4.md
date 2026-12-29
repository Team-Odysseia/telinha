# 01 — Fechar o Plano 4 (revisão do app) — FEITO em 2026-12-28

Tarefas abaixo concluídas (ver o ledger). Sobram só os minors deferidos no fim deste arquivo.

**Plano original:** `../2026-12-21-plano-4-app-macos.md` · **Ledger:** `../2026-12-21-plano-4-ledger.md`

A revisão final (subagente opus) pediu correções. Estado de cada uma:

| # | Achado | Estado |
|---|---|---|
| I1 | `start_stream` segurava o mutex do publicador durante a negociação → leitor do WS travava 25 s (F5 no navegador durante "Conectando…") | **Feito no núcleo** (`controller.rs`: contador `generation`, mutex curto; `Publisher::close` em `spawn_blocking`). Falta verificar |
| I2 | Queda silenciosa de rede não era percebida (sem prazo de leitura; estado do PeerConnection ignorado depois de conectar) | **Feito** (`client.rs`: 60 s sem mensagem → reconecta; `publisher.rs`: `Failed` → `on_video_failed`). Falta verificar |
| I3 | Erro passageiro do banco despareava o app | **Feito e testado** (`ws/app.go`, `TestAppTransientErrorDoesNotUnpair`) |
| I4 | Mesmo navegador em duas salas → transmissão podia ir para a sala errada | **Feito e testado** no backend (`lobbyCode` no `stream_start`, `publishedBy`, `PresenceOf` = sala mais recente). App já envia o código do `stream_request` |
| I5 | Erro útil sobrescrito por "Essa transmissão não existe mais" | **Feito** (`client.rs` ignora `stream_not_found` sem ninguém esperando) |
| I6 | Troca de dono não atualizava `canShare` no app | **Feito e testado** (`setOwnerLocked` → `changedLocked`) |
| M5 (reclassificado) | Link `telinha://` de qualquer site trocava o pareamento sem perguntar | **Rust feito** (`ask_pair`, evento `pair-confirm`, comando `confirm_pair`). **Falta a UI** |
| M7 (reclassificado) | Lista de telas vazia logo depois do primeiro pareamento ("Nada encontrado… Gravação de Tela") | **Falta** |

## Tarefas

- [x] **UI do app (`apps/desktop/src/App.vue`)**
  - Ouvir `pair-confirm` (payload = código) e mostrar um aviso inline: "Trocar o pareamento para outro navegador?" com **Trocar** / **Manter** → `invoke("confirm_pair", { accept })`.
  - Trocar o `confirm()` do "Desparear" por confirmação inline (o `window.confirm` não é confiável no WKWebView do Tauri).
  - `watch(() => state.paired && state.connected)` → `loadSources()`.
- [x] `cargo test`, `pnpm --filter @telinha/desktop build`, `just desktop-build`.
- [x] `TELINHA_E2E_APP=1 TELINHA_E2E_MEDIA=1 pnpm --filter @telinha/web exec playwright test` (28 testes; ~25 MB de cota).
- [x] Teste manual que o E2E não cobre: F5 no navegador durante "Conectando…" (o app volta a "pronto" em < 2 s); desligar o Wi-Fi com o app transmitindo (em ~60 s o app mostra "Conectando…" e o site encerra a transmissão).
- [x] Ledger: registrar cada correção como `Final: fixed …`; arquivar em `../2026-12-21-plano-4-ledger.md`; apagar `.superpowers/sdd/2026-12-21-plano-4-app-macos/`.
- [x] Commit `fix(desktop): correções da revisão do Plano 4` e push.

## Minors da revisão (deferidos, decidir se entram)

1. Fila de mídia do `/ws/app` não espera o worker antes do `Detach` (stream órfão até o readyTimeout).
2. `NotifyAppStatus(false)` atrasado pode chegar depois do `true` de uma conexão nova.
3. `Unpair` pode correr com um handshake e deixar conectado com credencial revogada até reconectar.
4. Credenciais antigas nunca expiram; dois apps no mesmo dispositivo se derrubam em laço (revogar as anteriores ao parear).
5. ~~Deep link sem confirmação~~ (reclassificado, acima).
6. Erro do limite de códigos não tem `ref` → diálogo fica em "…"; falha do `unpair_app` é silenciosa.
7. ~~Fontes vazias após parear~~ (reclassificado, acima).
8. Chamadas bloqueantes em threads do tokio: `recv_timeout` do `capture::start` (já movido para `spawn_blocking`), `pc.close()`.
9. Captura converte ARGB→I420 na resolução Retina inteira antes de reduzir (CPU); reaproveitar buffers.
10. Janela capturada fechada → vídeo congelado sem aviso.
11. `--autostart` e a fonte `synthetic` existem no binário de release (deixar só com `TELINHA_TEST_SOURCES=1`).
12. Limite de tentativas de código por IP completo (IPv6 /64 contorna).
13. Erro de banco ao criar a credencial queima o código.
14. Sem permissão de transmitir, o site esconde o status do app e o "desparear".
