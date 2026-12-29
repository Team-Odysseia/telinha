# 04 — App no Windows (vídeo) — código feito em 2026-12-28 (ver README)

**Spec:** `../../specs/2026-12-28-telinha-revisao-design.md` §3. Sem máquina nem VM Windows: o CI compila e um
amigo testa o instalador contra **produção** (depende do `03`).

## Abordagem

- **Build:** `check-windows.yml` (`workflow_dispatch`, `windows-latest`): `pnpm install`, `cargo test`,
  `tauri build --bundles nsis` com `TELINHA_API_URL` da variável de repositório; sobe o `.exe` como artefato.
  Verificar se o `[patch.crates-io]` do `cxx` (necessário no Xcode 15) atrapalha no MSVC; se sim, limitar ao macOS.
- **Vídeo:** o `DesktopCapturer` do libwebrtc que já usamos (`apps/desktop/src-tauri/src/capture.rs`) cobre o
  Windows (DXGI/WGC). Alternativa: `windows-capture` se a captura de janela falhar em jogos.
- **Encoder:** o que funciona hoje (software). Avaliar hardware (Media Foundation/NVENC) só se faltar CPU.
- **Deep link e instância única:** `telinha://` registrado pelo instalador NSIS; o segundo processo repassa o link
  ao primeiro (`tauri-plugin-single-instance` + deep-link).
- **Bandeja:** ícone `.ico` já existe.

## Tarefas

- [ ] Precisa do usuário: `gh auth refresh -h github.com -s workflow` e um amigo com Windows.
- [ ] `check-windows.yml` compilando e rodando `cargo test` no Windows.
- [ ] Ajustes de plataforma no Rust (caminhos, `cfg(target_os)`, lista de fontes, nomes de janela).
- [ ] `bundle.targets` com `nsis`; ícone e nome do instalador.
- [ ] Teste guiado com o amigo (roteiro em `docs/testar.md`): instalar, parear pelo link, transmitir tela e janela,
      F5 no navegador, fechar a janela capturada.
