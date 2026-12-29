# 05 — Distribuição do Windows: release automática, auto-update e página de download — código feito em 2026-12-28 (ver README)

**Spec:** `../../specs/2026-12-28-telinha-revisao-design.md` §3. O PR para a `main` que fecha este item é a
**primeira release** para os amigos.

## Abordagem

- **`release-windows.yml`:** em push na `main` que mexa em `apps/desktop/**` ou `packages/**`. Versão
  `0.1.<github.run_number>` aplicada no `tauri.conf.json`; `TELINHA_API_URL` da variável de repositório;
  `tauri-apps/tauri-action` (ou `tauri build` + `gh release create`) publicando no repo **público**
  `Team-Odysseia/telinha-releases`, com o `.exe` NSIS, a assinatura do updater e o `latest.json`.
- **Updater:** `tauri-plugin-updater` com o par de chaves próprio do Tauri (gratuito, não é assinatura de código).
  Chave privada e senha como secrets. Endpoint
  `https://github.com/Team-Odysseia/telinha-releases/releases/latest/download/latest.json`. Checar ao abrir e a cada
  6 h; instalar ao sair. No Mac fica inerte (sem entrada `darwin`).
- **Página `/baixar`** no site: botão para o instalador mais recente
  (`releases/latest/download/Telinha_x64-setup.exe` ou nome equivalente fixo) e o passo do SmartScreen
  ("Mais informações → Executar assim mesmo"). `VITE_APP_DOWNLOAD_URL` aponta para ela (o PairDialog já mostra o link).

## Tarefas

- [ ] Precisa do usuário: criar `Team-Odysseia/telinha-releases` (público, vazio) e um token fine-grained com
      `contents: write` nele, salvo como secret no repo principal.
- [ ] Gerar as chaves do updater (`tauri signer generate`) e salvar como secrets; chave pública no `tauri.conf.json`.
- [ ] Plugin updater no app + UI mínima ("Atualização pronta, instala ao fechar").
- [ ] Workflow de release; testar com um PR para a `main`.
- [ ] Página `/baixar`.
- [ ] Conferir o consumo de minutos do Actions depois das primeiras releases.
