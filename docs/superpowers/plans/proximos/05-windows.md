# 05 — App no Windows

## Abordagem

- **Vídeo:** `DesktopCapturer` do libwebrtc (DXGI/WGC). Alternativa: `windows-capture` (Windows Graphics
  Capture) se a captura de janela falhar em jogos.
- **Encoder:** VP8 por software funciona; avaliar H.264 por Media Foundation/NVENC para jogos pesados.
- **Áudio:** crate `wasapi` — por app: `new_application_loopback_client(pid, include_tree=true)` (Win10 2004+;
  jogos e navegadores tocam em processos filhos). Sistema menos apps de voz: o exclude nativo aceita uma
  árvore só → capturar por sessão de áudio excluindo Discord/TeamSpeak/Fluxer e mixar.
- **Pacotes:** NSIS (`.exe`) e MSI; sem assinatura (SmartScreen vai avisar: documentar "Mais informações →
  Executar assim mesmo").
- **Build:** CI no `windows-latest` (sem máquina Windows local).

## Tarefas

- [ ] Job de CI que compila e roda `cargo test` no Windows (depende do `07`).
- [ ] Spike no CI: publicar sintético contra o backend de produção (sem UI).
- [ ] Plano detalhado; módulo de áudio WASAPI atrás da interface comum.
- [ ] Teste manual com um amigo no Windows.
