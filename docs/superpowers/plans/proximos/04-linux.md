# 04 — App no Linux (X11 + PulseAudio)

**Máquina do usuário:** `XDG_SESSION_TYPE=x11`, PulseAudio (sem servidor PipeWire). Wayland fica para depois.

## Abordagem

- **Vídeo:** `DesktopCapturer` do libwebrtc no X11 (XComposite/XDamage) — mesmo código do macOS. Testar
  primeiro; se falhar, `xcap` ou XShm direto.
- **Áudio:** `libpulse-binding` — por app: gravar o `monitor-stream` do `sink-input` do app; sistema: gravar
  **cada** `sink-input` exceto os apps de voz (Discord, TeamSpeak, Fluxer por `application.process.binary`)
  e mixar (o monitor do sink incluiria o Discord). Funciona também em PipeWire via pipewire-pulse.
- **Build:** precisa compilar no Linux (libwebrtc prebuilt `linux-x64`). Sem o patch do `cxx` se o GCC/Clang
  tiver libc++/libstdc++ recente.
- **Pacotes:** AppImage e `.deb` (`tauri build --bundles appimage,deb`). WebKitGTK 4.1 como dependência.
- **Deep link:** `.desktop` com `MimeType=x-scheme-handler/telinha` (o plugin registra no AppImage/deb).
- **Bandeja:** `libayatana-appindicator`.

## Tarefas

- [ ] Ambiente de build: VM/contêiner Ubuntu 24.04 (OrbStack Linux machine serve para compilar; testar
      captura de verdade na máquina do usuário).
- [ ] Spike: DesktopCapturer no X11 + publicar sintético (mesmo `spikes/rust-publish`).
- [ ] Plano detalhado; módulo de áudio PulseAudio atrás da mesma interface do `03`.
- [ ] Teste manual guiado na máquina do usuário (roteiro em `docs/testar.md`).
