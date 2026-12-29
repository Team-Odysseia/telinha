# SDD ledger — plan: /Users/nyffi/Projects/Web/telinha/docs/superpowers/plans/2026-12-21-plano-4-app-macos.md
Pre-flight: T1→T3 (Store/Pairing usados pelo Hub) ok; T2→T3 (AppLink/AppMedia/PresenceOf/NotifyAppStatus) ok; T2/T3→T4 (mensagens pairing_code/app_status/stream_request/unpair_app) ok; T3→T5 (app_hello/app_state/stream_request) ok.
Task 1: Ruling: tentativas de código limitadas a 5/min por IP (o plano dizia 'como a criação de salas') — 32^8 códigos tornam força bruta inviável — custo se errado: nenhum.
Task 1: complete (commits 75b54e9..5c2af7b, tests: go test -race ./... → ok  	github.com/Team-Odysseia/telinha/apps/server/internal/ws	12.064s)
Task 2: Ruling: AppDisconnected(id, conn) entrou na Task 2 (o plano o colocava implícito na Task 3) — a sala é quem sabe qual stream a conexão publica — custo se errado: nenhum.
Task 2: Ruling: stream_request também checa a trava de orçamento antes de chamar o app — evita abrir o app à toa — custo: nenhum.
Task 2: complete (commits 5c2af7b..54ff1ec, tests: go test -race ./internal/room/ ./internal/protocol/ → ok  	github.com/Team-Odysseia/telinha/apps/server/internal/protocol	(cached))
Task 3: Ruling: NewHub(store, pairing) sem clock (o plano listava clock) — o hub não mede tempo; o Pairing já recebe o clock — custo: nenhum.
Task 3: Ruling: despareamento fecha com 4003 via conn.Close(reason=unauthorized) — room.Conn só tem Close(reason) — custo: nenhum.
Task 3: complete (commits 54ff1ec..5e24e99, tests: go test -race ./... → ok  	github.com/Team-Odysseia/telinha/apps/server/internal/ws	(cached))
Task 4: Ruling: botão separado AppStreamButton (Transmitir/Parar/desparear) em vez de item de menu — mais visível para amigos — custo: nenhum. Link de download só aparece com VITE_APP_DOWNLOAD_URL (repo privado).
Task 4: complete (commits 5e24e99..80f14da, tests: pnpm test →    Duration  3.94s (environment 72%, import 17%, tests 9%, transform 2%))
Task 5: complete (commits 80f14da..1a0a0a9, tests: cargo test → 6 passed; pnpm build ok; integração manual app→Cloudflare stream_started em 2,2 s)
Task 5: Ruling: UI em um único App.vue (pareamento + principal), sem roteador — o app é mínimo — custo: nenhum.
Task 5: Ruling: unpair no app só apaga a credencial local (o servidor só desfaz pelo site) — o app não tem identidade para pedir; a credencial órfã não dá acesso a nada além de transmitir para aquele navegador — custo se errado: credencial antiga continua válida até desparear no site.
Task 6: Ruling (bug achado pelo E2E): parear com credencial antiga ainda conectada não trocava a conexão — client.rs agora encerra a sessão quando o token muda — E2E app.spec RED→GREEN.
Task 6: Ruling: just desktop-build gera em target/release (sem --target); o E2E usa esse caminho.
Task 6: observado 1 flake em salas.spec "cria sala…" (firefox) só sob carga do E2E de mídia; rodada seguinte 28/28.
Task 6: complete (commits 1a0a0a9..eb36575, tests: TELINHA_E2E_APP=1 TELINHA_E2E_MEDIA=1 playwright → 28 passed)
Final review: opus subagent (range 75b54e9..192fcef) — With fixes (0 Critical, 6 Important, 14 Minor).
Final: fixed I3 erro de banco despareia — TestAppTransientErrorDoesNotUnpair RED→GREEN, suite ok
Final: fixed I4 várias abas → sala errada — TestAppStartRoutesByLobbyCode, TestAppDisconnectedFindsStreamInAnyRoom, TestPresenceOfMostRecentRoom RED→GREEN
Final: fixed I6 troca de dono não avisava o app — TestChangedOnOwnerChange RED→GREEN
Final: fixed I1 mutex do publicador durante a negociação — controller.rs (generation, mutex curto, close em spawn_blocking); E2E app.spec ok
Final: fixed I2 queda silenciosa de rede — client.rs (60 s sem mensagem → reconecta), publisher.rs (Failed → on_video_failed); verificação manual com Wi-Fi fica no roteiro de testes
Final: fixed I5 erro útil sobrescrito — client.rs ignora stream_not_found sem ninguém esperando
Final: fixed M5 deep link sem confirmação — Rust (ask_pair/confirm_pair/pending_pair) + UI inline "Trocar o pareamento?" em App.vue
Final: fixed M7 fontes vazias após parear — App.vue recarrega fontes quando paired && connected
Final: fixed "Desparear" sem window.confirm (confirmação inline); --autostart e fonte synthetic só com TELINHA_TEST_SOURCES=1 (M11)
Final: verificação (2026-12-28) — cargo test 6 passed; go test -race ./... ok; vitest 91 passed; TELINHA_E2E_APP=1 TELINHA_E2E_MEDIA=1 playwright 28 passed (E2E_WEB_PORT=5174)
Final: minors 1–4, 6, 8–10, 12–14 continuam em proximos/01-fechar-plano-4.md (deferidos)
