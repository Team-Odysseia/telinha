# Próximos passos do Telinha

Retomar por aqui. Atualizado em 2026-12-28, depois da **revisão de escopo**
(`../../specs/2026-12-28-telinha-revisao-design.md`): só Windows e Mac, uma transmissão por sala, listas de
bloqueio/liberação, build automático só do Windows.

## Onde estamos (2026-12-28, fim do dia)

| Item | Estado |
|---|---|
| 01 Fechar o Plano 4 | **Feito** (E2E 28/28 na época; minors deferidos no próprio arquivo) |
| 02 Regras da sala | **Feito** (uma transmissão por sala, listas de bloqueio/liberação, site sem grade) |
| 03 Deploy | **Preparado**: CI do servidor e do site no ar (`.github/workflows`), guia com `odysseia.dev`, variável `TELINHA_API_URL` criada. **Falta você**: Railway + Cloudflare Pages (ver `03`) |
| 04 Windows (vídeo) | **Compila e passa nos testes no Windows** (`check-windows`, artefato `telinha-windows`). **Falta**: teste com um amigo contra produção (depende do `03`) |
| 05 Distribuição | **Pronto no código**: updater, `release-windows.yml`, `/baixar`, chaves do updater nos secrets (cópia em `~/.tauri/`). **Falta você**: repo público `telinha-releases` + secret `RELEASES_TOKEN` |
| 06 Áudio macOS | **Feito no código** (process taps; tom de teste chega no Chrome/Firefox). **Falta**: teste manual com a permissão "Áudio do Sistema" (`docs/testar.md` §4) |
| 07 Áudio Windows | **Feito no código** (WASAPI; compila e passa nos testes no Windows). **Falta**: teste com um amigo (`docs/testar.md` §5) |

Ledger desta rodada: `../2026-12-28-ledger.md`. Como testar: `docs/testar.md`.

## Ordem

1. [`01-fechar-plano-4.md`](01-fechar-plano-4.md): terminar as correções da revisão do app de macOS.
2. [`02-regras-da-sala.md`](02-regras-da-sala.md): uma transmissão por sala, listas de bloqueio/liberação, site sem grade.
3. [`03-deploy.md`](03-deploy.md): primeiro PR `dev` → `main`; site e API no ar em `odysseia.dev`.
4. [`04-windows-video.md`](04-windows-video.md): app no Windows (vídeo), compilado no CI e testado por um amigo contra produção.
5. [`05-distribuicao-windows.md`](05-distribuicao-windows.md): release automática, auto-update e `/baixar`. Primeira release para os amigos.
6. [`06-audio-macos.md`](06-audio-macos.md): áudio no macOS.
7. [`07-audio-windows.md`](07-audio-windows.md): áudio no Windows, entregue por auto-update.

Pendências menores e o que saiu do escopo: [`backlog.md`](backlog.md).

## O que espera o usuário

- **Deploy (`03`)**: Railway (Postgres 18 + backend da `main`) e Cloudflare Pages, seguindo `docs/deploy.md`.
  Depois, o primeiro PR `dev` → `main`.
- **Releases (`05`)**: criar `Team-Odysseia/telinha-releases` (público, vazio) e um token fine-grained com
  *Contents: read and write* só nele, salvo como secret `RELEASES_TOKEN` no repo principal.
- **`DEV_BROWSER_PUBLISH` em produção?** Padrão: desligado.
- **Testes manuais**: áudio no Mac (`docs/testar.md` §4) e Windows com um amigo (§5).

## Como trabalhamos

- Trabalho na branch **`dev`**. Quando estiver testado, PR `dev` → `main`. O merge na `main` faz o deploy e, se o
  app mudou, a release do Windows.
- Cada item: plano detalhado (superpowers:writing-plans), execução nativa (superpowers:executing-plans), TDD,
  revisão final por um subagente opus, ledger arquivado em `docs/superpowers/plans/*-ledger.md`.
- Specs: `docs/superpowers/specs/2026-12-21-telinha-design.md` + a revisão de 2026-12-28.
- Mac do usuário: Intel, macOS 14.5, Xcode 15.4 (exige o patch do `cxx`; ver `spikes/rust-publish/README.md`).
  Use `just desktop-build` (põe `/usr/bin` antes do `HEAD` do XAMPP no PATH). O Mac só tem build local.
