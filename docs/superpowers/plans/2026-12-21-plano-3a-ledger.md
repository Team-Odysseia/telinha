# SDD ledger — plan: docs/superpowers/plans/2026-12-21-plano-3a-site-salas.md
Spec: docs/superpowers/specs/2026-12-21-telinha-design.md
Setup: Ruling: execução direto na main, sem branch — pedido explícito do usuário até haver deploy — custo se errado: nenhum.
Pre-flight:
- T2→T3: wsUrl/getDeviceToken; ok.
- T3→T4: RoomSocket(opts) + onEnvelope/onStatus/onEnd; store injeta socketFactory; ok.
- T2/T4→T5: createLobby/validateNickname; useRoomStore ações; ok.
- T5→T6: textos PT-BR usados nos asserts E2E ("Senha incorreta" vem do servidor; "Você foi expulso da sala", "Essa sala não existe mais", "Você abriu esta sala em outra aba" vêm do store); ok.
Task 1: Ruling: TypeScript fixado em ~6.0.3 — TS 7 (nativo) quebra o vue-tsc 3.4 — custo se errado: atualizar quando o vue-tsc suportar TS 7. Ruling: negada a permissão 'skills' do vue-router no pnpm (não precisamos) — custo: nenhum.
Task 1: complete (commits c687045..157bfa1, tests: pnpm --filter @telinha/web test →    Duration  817ms (environment 75%, import 13%, tests 6%, transform 5%, worker 1%))
Task 2: complete (commits 157bfa1..bd5e14a, tests: pnpm --filter @telinha/web test →    Duration  852ms (environment 89%, import 6%, tests 3%, transform 2%, worker 1%))
Task 3: Ruling: FakeWebSocket em src/lib/fakeWebSocket.ts (reutilizado pelos testes do store) — custo: nenhum. Senha continua sendo enviada em reconexões ANTES do primeiro room_state (ainda não entrou) — custo: nenhum.
Task 3: complete (commits bd5e14a..ccd3e26, tests: pnpm --filter @telinha/web test →    Duration  1.01s (environment 90%, import 5%, tests 2%, transform 1%, worker 1%))
Task 4: Ruling: store ganhou 'preview' e 'needsPassword' (formulário de nickname também pede senha quando a sala tem) e invalid_request volta para need_nickname — custo: nenhum. Testes usam RoomSocket real + FakeWebSocket como socketFactory em vez de um socket falso — mais próximo do real.
Task 4: complete (commits ccd3e26..855448c, tests: pnpm --filter @telinha/web test →    Duration  957ms (environment 89%, import 6%, tests 3%, transform 2%, worker 1%))
Task 5: Ruling: menu de contexto próprio (Teleport + role=menu) em vez do ContextMenu do Reka, e toasts com composable próprio em vez do Toast do Reka — o ContextMenu do Reka depende de pointer events que o jsdom não simula, e os dois ficam menores — custo se errado: acessibilidade de teclado do menu mais simples (só Esc fecha). Reka usado para Dialog (confirmação de ban e configurações).
Task 5: complete (commits 855448c..e1a1991, tests: pnpm --filter @telinha/web test →    Duration  1.75s (environment 80%, import 15%, tests 3%, transform 2%, worker 1%))
Task 6: Ruling: E2E achou 2 bugs — (1) criador de sala com senha era barrado na própria sala: senha passa em memória (store.rememberPassword) da Home para a sala, usada uma vez; (2) formulário remontava durante 'joining' e perdia a senha digitada: fica montado (busy) até o resultado — custo se errado: nenhum. Playwright usa o banco de dev do compose e LOBBY_EMPTY_GRACE=2s.
Task 6: complete (commits e1a1991..f849c80, tests: bash -c 'pnpm --filter @telinha/web test && pnpm --filter @telinha/web e2e' →   10 passed (36.0s))
Final review: subagent (opus) — With fixes. Unit 37/37, build ok, E2E 10/10 rodados pelo revisor.
Final: Ruling: minor #1 (reconexão perde a mensagem de erro → "Senha incorreta." para quem não digitou senha) reclassificado como Important — afeta todo membro de sala com senha a cada deploy — entra no fix pass junto com o #3.
Final: minor (deferred): toast "Agora você é o dono" aparece para o criador ao entrar e no "Tentar de novo".
Final: minor (deferred): envelopes error após entrar são descartados; diálogo de configurações avisa sucesso antes da confirmação do servidor e não fecha ao perder o cargo.
Final: minor (deferred): menu de contexto sem clamp na tela, não fecha se o alvo sai/perde cargo, linhas sem foco de teclado, iOS sem long-press.
Final: minor (deferred): wsUrl relativo quando VITE_API_URL vazio.
Final: minor (deferred): getLobby sem timeout.
Final: minor (deferred): acessibilidade — live region dos toasts, aria-invalid/aria-describedby, foco após fechar o menu.
Final: minor (deferred): RoomSocket.send descarta ações durante "Reconectando…" sem avisar.
Final: Ruling: declined — grace perdido no restart do servidor (backend), localStorage indisponível, FakeWebSocket em src/lib, menu/toast próprios, senha não reenviada após a tolerância, mídia, commits na main, E2E no banco de dev — já decididos em rulings/spec ou fora do plano — custo se errado: retrabalho futuro.
Final: fixed #1 reentrada do open() — "sair enquanto a sala carrega…", "dois open() sobrepostos…", "eventos de uma conexão antiga…" RED→GREEN, suite 43/43
Final: fixed #2 tentativas infinitas antes de entrar — "desiste depois de várias falhas…", "falha de conexão antes de entrar…" RED→GREEN, suite 43/43
Final: fixed #3 F5 em sala com senha — "F5 em sala com senha tenta entrar sem senha…" RED→GREEN + E2E "F5 em sala com senha…" 12/12
Final: fixed minor#1 (reclassificado) erro de reconexão sem mensagem — "erro de entrada numa reconexão…" RED→GREEN, suite 43/43
Final: Ruling: E2E intermitente pelo limite de 5 salas/min/IP — limite virou config LOBBY_CREATE_LIMIT (padrão 5, testado), E2E usa 1000 — custo se errado: nenhum em produção.
