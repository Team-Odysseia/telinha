# SDD ledger — plan: docs/superpowers/plans/2026-12-21-plano-1-backend-salas.md
Spec: docs/superpowers/specs/2026-12-21-telinha-design.md
Setup: Ruling: branch feat/plano-1-backend-salas no próprio checkout em vez de worktree — repo novo, sem outro trabalho em andamento — custo se errado: nenhum (branch isolada do main).
Pre-flight:
- T2→T4: queries sqlc (nomes) → PgStore usa; ok, nomes batem.
- T3→T5/T8: identity.ParseToken/HashToken/Store.Upsert, ClientIP; ok.
- T4→T5: LobbyCreator {Create, GetLiveByCode, IsGloballyBanned, IsIPHardBlocked}; ok.
- T4→T6: room.Store = métodos PgStore exceto Create; ok.
- T5→T6: RoomNotifier.LobbyCreated(lobby.Lobby) ↔ Manager.LobbyCreated; ok.
- T6→T7: Session.Handle; Member precisa guardar IP para ban; ok (JoinParams.IP).
- T6/T7→T8: Manager.Join/Session.Handle/Leave, room.Conn{Send,Close}; ok.
Task 1: complete (commits 7f51325..a174a31, tests: bash -c 'cd apps/server && go test ./...' → ok  	github.com/Team-Odysseia/telinha/apps/server/internal/httpapi	(cached))
Task 2: Ruling: adicionada query AddGlobalBan (não listada no plano) — necessária para os testes da Task 4 e para o painel admin depois — custo se errado: uma query a mais.
Task 2: complete (commits a174a31..beeab87, tests: bash -c 'cd apps/server && go test ./...' → ?   	github.com/Team-Odysseia/telinha/apps/server/internal/testutil	[no test files])
Task 3: complete (commits beeab87..ae5d522, tests: bash -c 'cd apps/server && go test ./...' → ?   	github.com/Team-Odysseia/telinha/apps/server/internal/testutil	[no test files])
Task 4: Ruling: teste extra TestValidatePassword e TestStoreOwnerPolicyPassword — cobrem métodos que o plano produz mas não testava — custo se errado: nenhum.
Task 4: complete (commits ae5d522..64a1f6b, tests: bash -c 'cd apps/server && go test ./...' → ?   	github.com/Team-Odysseia/telinha/apps/server/internal/testutil	[no test files])
Task 5: Ruling: CORS via github.com/go-chi/cors; rate limit = burst 5 + 1 a cada 12s por IP (≈5/min) — atende '5 criações por minuto' — custo se errado: ajuste de número.
Task 5: complete (commits 64a1f6b..7204d82, tests: bash -c 'cd apps/server && go test ./...' → ?   	github.com/Team-Odysseia/telinha/apps/server/internal/testutil	[no test files])
Task 6: Ruling: TestPasswordRateLimit ganhou um dono dentro da sala — sem ninguém dentro a sala morre após 60 s (comportamento do spec), então o teste original esperava algo impossível — custo se errado: nenhum.
Task 6: Ruling: reentrada do mesmo device envia member_updated (não member_joined) aos outros — evita membro duplicado na UI — custo se errado: cliente precisa tratar member_updated como upsert.
Task 6: Ruling: sala carregada do banco sem ninguém dentro também inicia a tolerância de 60 s — senão uma sala onde todas as entradas falham nunca morreria — custo se errado: nenhum.
Task 6: Ruling: dono ausente (criou mas não entrou) continua dono; transferência automática só quando o dono sai — spec não cobre; caso raro — custo se errado: sala sem moderador até o dono entrar.
Task 6: Ruling: novo dono recebe member_updated dos suspeitos para passar a ver suspectedEvader — mantém a regra "só o dono vê" — custo se errado: nenhum.
Task 6: complete (commits 7204d82..816d1f5, tests: bash -c 'cd apps/server && go test -race ./...' → ?   	github.com/Team-Odysseia/telinha/apps/server/internal/testutil	[no test files])
Task 7: Ruling: moderação em internal/room/moderation.go (plano dizia room.go/manager.go) — arquivo focado por responsabilidade — custo se errado: nenhum. Hash da nova senha é calculado fora do lock da sala (argon2 é caro).
Task 7: complete (commits 816d1f5..c51a50d, tests: bash -c 'cd apps/server && go test -race ./...' → ?   	github.com/Team-Odysseia/telinha/apps/server/internal/testutil	[no test files])
Task 8: Ruling: testes e2e entram com o token do criador para ser dono — consequência da regra "quem cria é dono" (dono ausente não é substituído) — custo se errado: nenhum no código.
Task 8: Ruling: adicionado Manager.Shutdown() (para timers) usado no main e no cleanup dos testes — evitava SoftDelete após o pool fechar — custo se errado: nenhum.
Task 8: Ruling: join timeout via time.AfterFunc + close 4000 (ler com ctx cancelado fecharia a conexão sem o código 4000) — custo se errado: nenhum.
Task 8: Ruling: falhas de validação do join (token/nickname inválidos) também fecham com 4001 — plano só dizia "fecha" — custo se errado: cliente trata 4001 como falha de entrada.
Task 8: complete (commits c51a50d..c22d100, tests: bash -c 'cd apps/server && go test -race ./...' → ok  	github.com/Team-Odysseia/telinha/apps/server/internal/ws	(cached))
Final review: subagent (opus) — With fixes. Important #1-#4 entram no fix pass.
Final: minor (deferred): store I/O sob r.mu sem timeout (moderation.go, room.go setOwnerLocked).
Final: minor (deferred): setOwnerLocked ignora falha de SetOwner (transfer_owner devolve sucesso).
Final: minor (deferred): SoftDelete falho em expire ressuscita a sala no próximo Join.
Final: minor (deferred): nicknames com Cf/Zl/Zp (U+200B, U+202E, U+2028) passam; sufixo " (n)" pode passar de 24 runas.
Final: minor (deferred): desconexão normal segura a goroutine do handler por 5 s (cn.wait).
Final: minor (deferred): dono anterior mantém flags suspectedEvader antigas após transferência.
Final: minor (deferred): sala pode ficar sem dono presente além do caso do ruling (dono sai por último e outros entram em <60 s; dono gravado não volta após restart).
Final: minor (deferred): TS de SetPasswordRequest (password?: string) facilita remover a senha por engano.
Final: minor (deferred): CLIENT_IP_HEADER — vazio no Railway agrupa todos no IP do proxy; CF-Connecting-IP falsificável via domínio *.up.railway.app (tratar no Plano 7).
Final: Ruling: declined — mídia/pareamento/admin/trava, reconexão do cliente em 4002 replaced, IPv6 /64, CGNAT, kick com reentrada, códigos case-sensitive, burst do limiter de criação, close frame no shutdown, verde do CI — fora do Plano 1 ou já decididos no spec/rulings — custo se errado: retrabalho nos planos seguintes.
Final: fixed #1 troca de senha trava reconexão — TestPasswordChangeSparesReconnectWithinGrace RED→GREEN, suite 7/7 pacotes
Final: fixed #2 força bruta/argon2 — TestPasswordRateLimitPerIPAcrossDevices, TestPasswordFailuresPruned, TestNonOwnerSetPasswordDoesNotHash, TestArgonConcurrencyIsBounded RED→GREEN (mutações conferidas), suite 7/7
Final: fixed #3 salas órfãs após restart — TestRecoverSchedulesLiveLobbiesForDeletion, TestStoreListLive RED→GREEN, suite 7/7
Final: fixed #4 sem keepalive — TestE2ESilentClientIsDroppedByPing RED→GREEN (mutação conferida), suite 7/7
Final: Ruling: limite de senha só é consultado em sala com senha (resolve também o minor #8) e não se aplica a quem está reconectando — consequência natural do fix #1 — custo se errado: nenhum.
Final: Ruling: não adicionei limite de conexões WS por IP (sugestão do revisor no #2) — o limite de senha por IP já fecha a força bruta; crescimento de linhas em devices fica como risco — custo se errado: tabela devices cresce sob abuso.
Final: Ruling: VerifyPassword recusa parâmetros argon2 acima dos nossos (m/t/p) sem calcular — evita hash malicioso no banco gastar recurso — custo se errado: nenhum.
Task 9: Ruling: workflow movido para ci/server.yml (histórico local reescrito antes do 1º push) — token do gh sem escopo workflow; usuário pediu commits direto na main — custo se errado: CI não roda até mover de volta para .github/workflows.
