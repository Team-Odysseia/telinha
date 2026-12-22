# Spike: publicar do Rust (libwebrtc) na Cloudflare

Descartável. Prova que o app desktop consegue transmitir pelo protocolo do Telinha.

## Resultado (2026-12-21, Mac Intel, macOS 14.5, Xcode 15.4)

- `libwebrtc` 0.5.2 (LiveKit) publica em **simulcast VP8**: rid `a` 1280×720 e rid `b` 640×360,
  `SimulcastEncoderAdapter (libvpx)`, sem limitação de qualidade, conectado à Cloudflare em ~1 s.
- A oferta pode ir **sem candidatos ICE**: `currentLocalDescription` só existe depois da resposta,
  e a Cloudflare (ICE-lite) aprende o candidato do cliente.
- **Captura de tela**: o `DesktopCapturer` do próprio libwebrtc (ScreenCaptureKit no macOS) devolve
  `Temporary` sem a permissão de Gravação de Tela. O app empacotado pede a permissão ao usuário.
- **Xcode 15 / libc++ 17**: o `webrtc-sys` não compila porque o `cxx` declara `Slice::iterator`
  como contíguo sem `element_type` (corrigido no libc++ 18, LWG3545). Contorno: `[patch.crates-io]`
  com cópias de `cxx` e `cxx-build` 1.0.206 que acrescentam `using element_type = T;` ao iterador
  em `include/cxx.h` e `src/bridge/include/cxx.h`. Com Xcode 16+ não é preciso.
- O crate `screencapturekit` 12 não compila no SDK 14.5 (APIs de Metal do macOS 15): não usar.

## Rodar

    just db && just server     # DEV_BROWSER_PUBLISH=true
    cargo run -- synthetic     # padrão sintético
    cargo run                  # tela (precisa de permissão)
