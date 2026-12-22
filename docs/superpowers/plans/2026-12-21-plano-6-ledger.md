# SDD ledger — plan: /Users/nyffi/Projects/Web/telinha/docs/superpowers/plans/2026-12-21-plano-6-orcamento-admin.md
Setup: Ruling: execução na main (instrução do usuário) — custo se errado: nenhum.
Pre-flight: T1→T2: usage.PgStore/Settings consumidos por Budget; T2→T5: Budget.Snapshot/SetLock e Manager.Snapshot usados pela API admin; T5→T6: formato do overview usado pelo site; ok.
Task 1: Ruling: teste extra de virada de mês em UTC (31/12 22h BRT já é janeiro) — custo se errado: nenhum.
Task 1: complete (commits 8aac08e..a08aedf, tests: go test ./internal/usage/ ./internal/db/ → ok  	github.com/Team-Odysseia/telinha/apps/server/internal/db	(cached))
Task 2: Ruling: campos IdleWarn/IdleStop entraram em Options já na Task 2 (o helper de teste os usa); comportamento só na Task 3 — custo se errado: nenhum.
Task 2: Ruling: usage.Live guarda as configurações em vigor (env como padrão; as salvas no banco valem mais) e alimenta a trava e o teto de qualidade — custo se errado: nenhum.
Task 2: Ruling: o tick soma o delta de todas as salas e chama Budget.Add uma vez por tick; falha ao gravar no banco mantém o total em memória — custo se errado: perda do consumo não gravado num reinício.
Task 2: testes extras TestBudgetLoadsPersistedState e TestMeterIgnoresWatchesNotReady.
Task 2: complete (commits a08aedf..f1012da, tests: go test -race ./... → ok  	github.com/Team-Odysseia/telinha/apps/server/internal/ws	(cached))
Task 3: Ruling: a contagem de ociosidade é reavaliada sempre que a contagem de espectadores é anunciada (broadcastViewersLocked) e ao ficar pronta; IdleWarn/IdleStop zerados usam 4/5 min — custo se errado: nenhum.
Task 3: complete (commits f1012da..dc5ba58, tests: go test -race ./internal/room/ → ok  	github.com/Team-Odysseia/telinha/apps/server/internal/room	4.005s)
Task 4: Ruling: o relatório usa o mesmo tick de 2 s do monitor de qualidade (a cada 15 ticks = 30 s), somando bytesReceived de vídeo e áudio — custo se errado: nenhum.
Task 4: complete (commits dc5ba58..268ef15, tests: pnpm --filter @telinha/web test →    Duration  3.05s (environment 76%, tests 11%, import 11%, transform 1%, worker 1%))
Task 5: Ruling: travar à mão pelo painel também encerra as transmissões ativas (Manager.LockAll) — mesmo efeito da trava automática — custo se errado: nenhum.
Task 5: Ruling: o limite de falhas do admin bloqueia o IP por completo (até o segredo certo dá 429) enquanto houver 10 falhas nos últimos 10 min — custo se errado: o admin espera até 10 min se errar muito.
Task 5: Ruling: "pessoas por sala" do painel vale para salas novas (Deps.MaxMembers); salas já abertas mantêm o limite com que foram criadas — custo se errado: nenhum.
Task 5: testes extras TestDeleteRoomNotInMemory, TestEjectIP, TestStoreGlobalBansListAndDelete.
Task 5: complete (commits 268ef15..267a514, tests: go test -race ./... → ok  	github.com/Team-Odysseia/telinha/apps/server/internal/ws	(cached))
Task 6: Ruling: confirmação de ban global é um painel inline com motivo e 'Bloquear IP'; apagar sala usa confirm() nativo — custo se errado: visual simples.
Task 6: complete (commits 267a514..a15ba62, tests: pnpm --filter @telinha/web test →    Duration  3.21s (environment 74%, import 11%, tests 10%, transform 4%, worker 1%))
Task 7: Ruling: E2E extra — segredo errado não entra; o ban global termina removendo o ban (para não deixar o IP local marcado nos próximos testes) — custo se errado: nenhum.
Task 7: complete (commits a15ba62..3ffb8ce, tests: pnpm e2e →   18 passed (49.7s))
Final review: opus subagent (range 8aac08e..3ffb8ce) — With fixes.
Final: fixed C-1 relatório de consumo sem teto trava/desliga o orçamento — TestUsageReportClampedToPlausible + TestBudgetAddSaturates RED→GREEN, suite ok
Final: fixed I-1 ordem de membros instável com joinedAt iguais — TestSortedMembersKeepsJoinOrderOnTies RED→GREEN
Final: fixed I-2 consumo perdido quando a gravação falha — TestBudgetRetriesFailedWrites RED→GREEN
Final: fixed I-3 medidor sem prazo e com intervalo nominal — TestMeterUsesElapsedTime + TestMeterAddHasDeadline RED→GREEN
Final: fixed I-4 teto de qualidade não movia quem já assistia e a medição subestimava — TestQualityCapChangeMovesExistingWatches RED→GREEN
Final: fixed I-5 override desligava a proteção sem querer — TestBudgetUnlockBelowLimitKeepsAutoLock, TestBudgetFreeTierIsHardCeiling, TestBudgetReevaluateClearsOverrideAndLocks, TestAdminSettingsReappliesCapAndBudget, TestAdminUnlockOverFreeTierConflicts, AdminView "destravar acima do plano gratuito" RED→GREEN
Final: fixed I-6 limitador de falhas do admin crescia sem limite — TestAdminFailureLimiterSweeps RED→GREEN
Final: Ruling: o plano gratuito (BUDGET_FREE_GB) é um teto rígido — acima dele nem o admin destrava; salvar configurações rearma a trava automática — o usuário pediu "nunca passar do limite gratuito" — custo se errado: para passar do grátis é preciso mudar BUDGET_FREE_GB.
Final: Ruling: relatórios de consumo acima do plausível são cortados no teto (não descartados) — mantém a medição honesta sem dar poder a um cliente mentiroso — custo se errado: um cliente com rede muito acima de 2× 720p seria subcontado (impossível com o teto de 720p).
Final: Ruling (declined): TURN não medido, ciclo fixo no dia 1, texto "banido desta sala" no ban global, IP gravado mesmo sem blockIp, secret em sessionStorage, instância única — ficam como estão: o plano decidiu assim e o efeito para quem usa é pequeno — custo se errado: margem de 100 GB cobre TURN e o resto.
Final: minor (deferred): M-1 consumo dos últimos segundos perdido ao encerrar assinatura/servidor
Final: minor (deferred): M-2 transmissão pode ficar pronta logo após a trava (idle encerra em 5 min)
Final: minor (deferred): M-3 DeleteRoom esquece a sala antes do SoftDelete
Final: minor (deferred): M-4 relatório do site não conta cabeçalhos RTP
Final: minor (deferred): M-5 motivo do ban medido em bytes, não caracteres
Final: minor (deferred): M-6 polling do painel pode vazar se desmontar durante o carregamento
Final: minor (deferred): M-7 reduzir a trava pelo painel só trava... (resolvido por Reevaluate ao salvar); trava no boot só no primeiro tick
Final: minor (deferred): M-8 BUDGET_LOCK_GB do env não é validado contra BUDGET_FREE_GB
Final: minor (deferred): M-9 avisar no log quando ADMIN_SECRET existe e CLIENT_IP_HEADER está vazio (resolver no deploy)
Final: minor (deferred): M-10 testes do AdminView não desmontam os wrappers
