# 07 — Áudio no Windows — código feito em 2026-12-28 (ver README)

**Spec:** original §5.3; revisão `../../specs/2026-12-28-telinha-revisao-design.md` §2.4. Chega aos amigos por
auto-update.

## Objetivo

- Janela → áudio **daquele app**, incluindo processos filhos (jogos e navegadores tocam em filhos).
- Tela inteira → áudio do **computador inteiro**, excluindo Discord (incl. PTB/Canary), TeamSpeak e Fluxer.
- Mesmos controles e mesma interface Rust do áudio do Mac (`06`).

## Abordagem

- Crate `wasapi`: `new_application_loopback_client(pid, include_tree = true)` (Windows 10 2004+).
- Sistema menos apps de voz: o exclude nativo aceita uma árvore só. Caminho principal: capturar **por sessão de
  áudio** (um loopback por processo que toca som, exceto os apps de voz) e mixar a 48 kHz estéreo.
- **Plano B (decisão do usuário):** se o caminho principal falhar no spike, a tela inteira usa o loopback do
  sistema com exclude nativo **só do Discord**.
- PCM em blocos de 10 ms para o `NativeAudioSource` do libwebrtc, como no Mac.

## Tarefas

- [ ] Spike no CI (sem máquina Windows): binário de teste que lista sessões de áudio e grava 10 s de WAV; um amigo
      roda e devolve os arquivos. **Critério:** a mixagem por sessão sai sem cortes nem defasagem audível e
      acompanha apps que começam a tocar depois. Se não, plano B.
- [ ] Plano detalhado (superpowers:writing-plans).
- [ ] Módulo `audio/windows.rs` atrás da interface comum; lista de apps tocando som.
- [ ] Teste guiado com o amigo: jogo em janela, YouTube no navegador, Discord em call (não pode vazar).
