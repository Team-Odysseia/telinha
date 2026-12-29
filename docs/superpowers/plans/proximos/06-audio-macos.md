# 06 — Áudio no macOS — código feito em 2026-12-28 (ver README)

**Spec:** original §5.3 (mantida pela revisão de 2026-12-28). Hoje o app transmite só vídeo. A interface Rust
de áudio criada aqui é a mesma que o Windows (`07`) implementa.

## Objetivo

- Tela inteira → áudio do **computador inteiro**, **excluindo** Discord (incl. PTB/Canary), TeamSpeak e Fluxer
  (lista editável nas configurações do app).
- Janela → áudio **daquele app**.
- Controle na hora: nenhum áudio / sistema / lista de apps; mostrar quais apps tocam som.
- Opus estéreo ~128 kbps. Aviso: o áudio do navegador entra no "computador inteiro" (pode remover da lista).

## Abordagem

- O crate `screencapturekit` 12 **não compila** no SDK 14.5 (APIs de Metal do macOS 15). Usar
  **`objc2-screen-capture-kit`** (bindings gerados, só os frameworks usados) ou um shim Swift pequeno
  via `swift-bridge`/`cc`: `SCShareableContent` → `SCContentFilter` (display excluindo os apps de voz por
  `bundleIdentifier`, ou `desktopIndependentWindow`/apps da janela) → `SCStream` com
  `capturesAudio = true`, `excludesCurrentProcessAudio = true`, `sampleRate 48000`, `channelCount 2`.
- Alternativa para só áudio por processo: Core Audio **process taps** (macOS 14.2+): `CATapDescription`
  com `excludedProcesses`. Avaliar no spike — é mais simples para "sistema menos apps de voz".
- Entregar PCM ao `NativeAudioSource` do libwebrtc (`capture_frame(AudioFrame)` em blocos de 10 ms, 48 kHz).
- Transceiver de áudio `SendOnly` → `audioMid` no `stream_start` (o backend já aceita e mede `rateAudio`).
- Considerar mover também o **vídeo** para SCK (melhor desempenho, filtro de janela nativo) se o spike for bem.

## Tarefas

- [ ] Spike descartável (`spikes/mac-audio/`): process tap ou SCK no SDK 14.5 + Xcode 15.4; capturar 10 s do
      sistema sem o Discord e salvar WAV. Decidir a abordagem.
- [ ] Plano detalhado (superpowers:writing-plans) a partir do spike.
- [ ] Rust: módulo `audio.rs` (fontes, captura, exclusões), comando `list_audio_sources`, `start_stream` com
      `audio: { mode: "none"|"system"|"apps", apps: [...] }`.
- [ ] UI: seletor de áudio (padrão conforme a fonte de vídeo), lista de apps tocando som, configurações com a
      lista de exclusão (persistida no store), aviso sobre o navegador.
- [ ] Permissão: o macOS pede "Gravação de Tela" (SCK) ou "Gravação de Áudio do Sistema" (tap, 14.4+) —
      textos no `Info.plist`.
- [ ] E2E: fonte sintética de áudio (tom 440 Hz) + verificação no navegador de que a track de áudio chega
      (`getStats` `audio inbound-rtp` com bytes > 0).
