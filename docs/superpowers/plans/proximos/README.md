# Próximos passos do Telinha

Retomar por aqui. Atualizado em 2026-12-21.

## Onde estamos

| Parte | Estado |
|---|---|
| Backend: salas, moderação, transmissões, orçamento, admin, pareamento do app | Pronto e revisado (Planos 1, 2, 6 e 4/backend) |
| Site: salas, assistir, painel admin, pareamento | Pronto e revisado (Planos 3a, 2, 6 e 4/site) |
| App macOS: parear e transmitir **vídeo** | Funciona (E2E Chrome + Firefox com a Cloudflare de verdade), mas a **revisão do Plano 4 ainda não fechou** — ver `01` |
| Deploy (Railway + Cloudflare Pages) | Arquivos e guia prontos (`docs/deploy.md`); falta executar com as contas do usuário — ver `02` |
| Áudio, Linux, Windows, miniaturas, distribuição | Não começados — `03` a `07` |

Build local do app (vídeo, aponta para `http://localhost:8080`):
`apps/desktop/src-tauri/target/release/bundle/dmg/Telinha_0.1.0_x64.dmg` (anterior às correções
da revisão do Plano 4). Como testar: `docs/testar.md`.

## Ordem

1. [`01-fechar-plano-4.md`](01-fechar-plano-4.md) — terminar as correções da revisão do app e gerar build nova.
2. [`02-deploy.md`](02-deploy.md) — colocar no ar (precisa do usuário logado no Railway e na Cloudflare).
3. [`03-audio-macos.md`](03-audio-macos.md) — áudio no macOS.
4. [`04-linux.md`](04-linux.md) — app no Linux do usuário (X11 + PulseAudio).
5. [`05-windows.md`](05-windows.md) — app no Windows.
6. [`06-miniaturas.md`](06-miniaturas.md) — miniaturas das transmissões na sala.
7. [`07-distribuicao.md`](07-distribuicao.md) — CI, instaladores e auto-update.

Pendências menores acumuladas: [`backlog.md`](backlog.md).

## Decisões que esperam o usuário

- **`DEV_BROWSER_PUBLISH` em produção?** Deixar o "Transmitir (teste)" pelo navegador ligado até o
  app existir para Windows/Linux. Padrão: desligado. (Pergunta feita, sem resposta.)
- **Domínio:** nomes finais (`telinha.<dominio>` e `api.telinha.<dominio>`).
- **Permissão `workflow` no gh** (`gh auth refresh -h github.com -s workflow`) para ligar o CI
  (`ci/server.yml` → `.github/workflows/`).

## Como trabalhamos

- Commits direto na `main` até o primeiro deploy funcional; depois `dev` → `main`.
- Cada plano: executar nativo (superpowers:executing-plans), TDD, revisão final por um subagente
  opus, ledger arquivado em `docs/superpowers/plans/*-ledger.md`.
- Spec: `docs/superpowers/specs/2026-12-21-telinha-design.md`.
- Mac do usuário: Intel, macOS 14.5, Xcode 15.4 (exige o patch do `cxx` — ver `spikes/rust-publish/README.md`).
  Use `just desktop-build` (põe `/usr/bin` antes do `HEAD` do XAMPP no PATH).
