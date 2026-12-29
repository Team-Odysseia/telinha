# Próximos passos do Telinha

Retomar por aqui. Atualizado em 2026-12-28, depois da **revisão de escopo**
(`../../specs/2026-12-28-telinha-revisao-design.md`): só Windows e Mac, uma transmissão por sala, listas de
bloqueio/liberação, build automático só do Windows.

## Onde estamos

| Parte | Estado |
|---|---|
| Backend: salas, moderação, transmissões, orçamento, admin, pareamento do app | Pronto e revisado (Planos 1, 2, 6 e 4/backend) |
| Site: salas, assistir, painel admin, pareamento | Pronto e revisado (Planos 3a, 2, 6 e 4/site); ainda com grade de várias transmissões |
| App macOS: parear e transmitir **vídeo** | Funciona (E2E Chrome + Firefox com a Cloudflare de verdade), mas a **revisão do Plano 4 ainda não fechou** (ver `01`) |
| Deploy (Railway + Cloudflare Pages) | Arquivos e guia prontos (`docs/deploy.md`); falta executar (ver `03`) |
| Regras novas da sala, Windows, distribuição, áudio | Não começados (`02`, `04` a `07`) |

Como testar localmente: `docs/testar.md`.

## Ordem

1. [`01-fechar-plano-4.md`](01-fechar-plano-4.md): terminar as correções da revisão do app de macOS.
2. [`02-regras-da-sala.md`](02-regras-da-sala.md): uma transmissão por sala, listas de bloqueio/liberação, site sem grade.
3. [`03-deploy.md`](03-deploy.md): primeiro PR `dev` → `main`; site e API no ar em `odysseia.dev`.
4. [`04-windows-video.md`](04-windows-video.md): app no Windows (vídeo), compilado no CI e testado por um amigo contra produção.
5. [`05-distribuicao-windows.md`](05-distribuicao-windows.md): release automática, auto-update e `/baixar`. Primeira release para os amigos.
6. [`06-audio-macos.md`](06-audio-macos.md): áudio no macOS.
7. [`07-audio-windows.md`](07-audio-windows.md): áudio no Windows, entregue por auto-update.

Pendências menores e o que saiu do escopo: [`backlog.md`](backlog.md).

## Decisões que esperam o usuário

- **`DEV_BROWSER_PUBLISH` em produção?** Deixar o "Transmitir (teste)" pelo navegador ligado até o app do
  Windows sair. Padrão: desligado. (Pergunta feita, sem resposta.)
- **Permissão `workflow` no gh** (`gh auth refresh -h github.com -s workflow`) para ligar o CI. Necessária a
  partir do `03`.
- **Item 4:** um amigo com Windows para testar.
- **Item 5:** criar o repo público `Team-Odysseia/telinha-releases` e um token fine-grained com escrita nele.

## Como trabalhamos

- Trabalho na branch **`dev`**. Quando estiver testado, PR `dev` → `main`. O merge na `main` faz o deploy e, se o
  app mudou, a release do Windows.
- Cada item: plano detalhado (superpowers:writing-plans), execução nativa (superpowers:executing-plans), TDD,
  revisão final por um subagente opus, ledger arquivado em `docs/superpowers/plans/*-ledger.md`.
- Specs: `docs/superpowers/specs/2026-12-21-telinha-design.md` + a revisão de 2026-12-28.
- Mac do usuário: Intel, macOS 14.5, Xcode 15.4 (exige o patch do `cxx`; ver `spikes/rust-publish/README.md`).
  Use `just desktop-build` (põe `/usr/bin` antes do `HEAD` do XAMPP no PATH). O Mac só tem build local.
