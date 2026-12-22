# SDD ledger — plan: /Users/nyffi/Projects/Web/telinha/docs/superpowers/plans/2026-12-21-plano-2-transmissoes.md
Setup: Ruling: execução direto na main — instrução do usuário (commitar na main até o primeiro deploy) — custo se errado: nenhum, histórico linear.
Pre-flight: T1→T3/T4: room.Media espelha métodos de cloudflare.Client (assinaturas idênticas); ok.
Pre-flight: T2→T3/T4/T5: tipos de protocol (StreamInfo, WatchOffer, Error.Ref) consumidos por room e pelo site via tygo; ok.
Pre-flight: T3→T4: stream/watch/endStreamLocked definidos em T3, usados em T4; ok.
Pre-flight: T5→T6: useMediaStore (watch, setForcedLow, watching, streams) usado pelos componentes; ok.
Pre-flight: T6→T7: textos "Padrão de teste", "Forçar 360p", "Encerrar transmissão", "A transmissão terminou", "O dono encerrou sua transmissão" usados no E2E; T6 deve criar esses textos.
Task 1: Ruling: TTL das credenciais TURN pedido = 6h (21600 s) e renovação quando faltar < 1h (no limite exato de 1h não renova) — coerente com o teste de 5h/5h01 — custo se errado: nenhum. Adicionado TestICEServersFallsBackTo5349 (preferência 443, 5349 só como alternativa).
Task 1: complete (commits 3c105ee..bc87445, tests: go test ./... → ok  	github.com/Team-Odysseia/telinha/apps/server/internal/ws	(cached))
Task 2: Ruling: watch e set_layer compartilham o payload WatchRequest{streamId,layer}; unwatch/watch_ready usam StreamRef{streamId}; end_stream usa TargetRequest{memberId}; ICEServer duplicado em protocol (tygo precisa do tipo no pacote) — custo se errado: nenhum.
Task 2: complete (commits bc87445..69f4d0b, tests: go test ./... → ok  	github.com/Team-Odysseia/telinha/apps/server/internal/ws	(cached))
Task 3: Ruling: transferir o cargo de dono também aplica enforceShareLocked (o dono antigo pode perder a permissão em modo permitted) — consequência direta da regra "perdeu a permissão → transmissão acaba" — custo se errado: nenhum.
Task 3: Ruling: transmissão ainda não pronta que termina avisa só o publicador (stream_ended), não a sala — nunca foi anunciada — custo se errado: nenhum. Timeout de stream_ready usa reason "failed".
Task 3: Ruling: RED dos testes foi falha de compilação (campos Options/tipos inexistentes), não falha de asserção — o recurso não existia — custo se errado: testes que passariam por acaso; mitigado porque cada teste confere mensagens/chamadas específicas.
Task 3: complete (commits 69f4d0b..0bdcb19, tests: go test -race ./... → ok  	github.com/Team-Odysseia/telinha/apps/server/internal/ws	(cached))
Task 4: Ruling: testes extras além do brief — camada inválida, transmissão não pronta não pode ser assistida, set_layer na mesma camada não chama a Cloudflare, aba substituída fecha assinaturas, falha no Subscribe libera a reserva — custo se errado: nenhum.
Task 4: Ruling: unwatch antes da negociação terminar marca a assinatura como encerrada; a chamada em andamento fecha a sessão quando volta — custo se errado: nenhum.
Task 4: complete (commits 0bdcb19..494954b, tests: go test -race ./... → ok  	github.com/Team-Odysseia/telinha/apps/server/internal/ws	(cached))
Task 5: Ruling: a fábrica de PeerConnection é trocável no módulo rtc.ts (setPeerConnectionFactory) em vez de opção por ação — mesmo padrão do FakeWebSocket, mantém a store sem parâmetros de teste — custo se errado: nenhum.
Task 5: Ruling: os servidores ICE são pedidos uma vez ao receber room_state; watch_offer e publicar esperam por eles — custo se errado: atraso de um ida-e-volta na primeira vez.
Task 5: Ruling: QualityMonitor recebe contadores cumulativos do getStats e calcula a janela de 10 s com uma amostra-base na borda — custo se errado: nenhum.
Task 5: Ruling: aviso "A transmissão terminou" aparece uma vez (no stream_ended ou no watch_ended, o que chegar primeiro com a assinatura ainda ativa) — custo se errado: nenhum.
Task 5: complete (commits 494954b..115af0f, tests: pnpm --filter @telinha/web test →    Duration  2.71s (environment 80%, import 11%, tests 7%, transform 1%, worker 1%))
Task 6: Ruling: StagePlaceholder removido — o StreamStage assume o estado vazio ("Ninguém transmitindo ainda") e o "Clique numa transmissão para assistir", com botões das transmissões disponíveis — custo se errado: nenhum.
Task 6: Ruling: o padrão de teste inclui um tom de 440 Hz bem baixo (WebAudio) para exercitar o caminho do áudio — custo se errado: um apito baixo em testes manuais.
Task 6: Ruling: o botão "Transmitir (teste)" só aparece para quem pode transmitir (me.canShare) — custo se errado: nenhum.
Task 6: complete (commits 115af0f..b75df6f, tests: pnpm --filter @telinha/web test →    Duration  2.50s (environment 78%, import 12%, tests 8%, transform 1%, worker 1%))
Task 7: Ruling: helpers de E2E (person/createRoom/joinRoom) extraídos para e2e/helpers.ts e reaproveitados por salas.spec.ts; timeout por teste subiu para 60 s por causa da negociação real — custo se errado: nenhum.
Task 7: rodado 2x com TELINHA_E2E_MEDIA=1 (20/20 nas duas) e 1x sem (12 passaram, 8 pulados).
Task 7: complete (commits b75df6f..4636eff, tests: bash -c 'pnpm test && TELINHA_E2E_MEDIA=1 pnpm e2e' →   20 passed (1.9m))
Final review: subagent (opus) — With fixes. go test -race 108/108, web 71/71, build ok (E2E de mídia não rodado, por instrução).
Final: Ruling: minor #2 (PeerConnection de quem assiste falha e o tile fica preto para sempre) reclassificado como Important — é o mesmo "travado em Conectando/preto" da Review Focus 2 — entra no fix pass.
Final: Ruling: minor #3 (cancelar durante "Conectando…" ressuscita a publicação) reclassificado como Important — o botão "Conectando…" é exatamente o que a pessoa clica para cancelar, e com a correção do #2 a espera pelos ICE pode ser mais longa — entra no fix pass.
Final: minor (deferred): watch_offer sem nonce — fechar e reabrir rápido aplica a oferta antiga à nova tentativa (falha com aviso; vaza um PC).
Final: minor (deferred): aviso duplicado para o publicador quando error(ref publish) chega depois de stream_ended.
Final: minor (deferred): intervalo de getStats sem try/catch (rejeição não tratada se o PC fecha no meio).
Final: minor (deferred): credenciais TURN compartilhadas por 6 h, sem revogação para expulsos/banidos e sem renovação no cliente.
Final: minor (deferred): Subscribe parcialmente falho descarta mids e deixa a track bem-sucedida aberta; CloseTracks não é repetido em falha.
Final: minor (deferred): stream_ready não carrega o id da tentativa (o site atual não dispara o problema).
Final: minor (deferred): sem fallback de autoplay (video.play().catch → "clique para tocar").
Final: minor (deferred): limite de leitura de 16 KiB no WebSocket pode ser pequeno para ofertas SDP com muitos candidatos (VPN/Docker).
Final: Ruling: declined — corte por 5 min sem espectadores, trava de orçamento, miniaturas, pareamento do app: planos futuros; camada por número de tiles (regra do plano) em vez de tamanho do tile; limite de assinaturas por membro (limitador de 20 msg/s + processamento serial bastam por ora); Shutdown sem fechar tracks (coberto pelo #1); rulings da Task 3 aceitos — custo se errado: retrabalho em planos futuros.
Final: fixed #1 reconexão dessincroniza a mídia — "reconexão: refaz as assinaturas e avisa que a transmissão própria caiu" RED→GREEN, suite web 77/77
Final: fixed #2 falha de ICE trava em Conectando — TestIceRequest (ref "ice") + "falha ao obter os servidores ICE libera quem espera…" RED→GREEN, suites go ok / web 77/77
Final: fixed #3 falha de set_layer deixa assinatura órfã no servidor — "erro de uma assinatura ativa avisa o servidor (unwatch)" RED→GREEN, suite web 77/77
Final: fixed #4 rebaixamento nunca volta para 720p — "conexão ruim baixa para 360p e volta para 720p depois de 60 s estáveis" RED→GREEN, suite web 77/77
Final: fixed #5 chamada lenta à Cloudflare derruba a conexão — TestE2ESlowMediaDoesNotDropConnection RED→GREEN, go test -race ./... ok
Final: fixed minor#2 (reclassificado) PC de quem assiste falha → tile preto — "conexão de vídeo que falha para de assistir e avisa" RED→GREEN
Final: fixed minor#3 (reclassificado) cancelar durante a conexão ressuscita a publicação — "cancelar enquanto conecta não ressuscita a transmissão" RED→GREEN
Final: Ruling: fila de mídia por conexão com 16 posições; cheia → rate_limited — custo se errado: um cliente muito rápido recebe "mensagens demais".
Final: E2E com Cloudflare real depois das correções: 20/20.
