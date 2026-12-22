# 07 — Distribuição: CI, instaladores e auto-update

## Objetivo

Amigos baixam o app de uma página, instalam sem assinatura paga e recebem atualizações sozinhos.

## Abordagem

- **CI:** `tauri-apps/tauri-action` em GitHub Actions, matriz macOS (x64 e arm64), Windows, Linux
  (AppImage + deb). Depende da permissão `workflow` do gh.
- **Releases:** repositório é privado → os amigos não conseguem baixar do GitHub. Opções: tornar público só
  um repositório de releases (`Team-Odysseia/telinha-releases`), ou servir os arquivos do Cloudflare R2/Pages
  (`download.telinha.<dominio>`). Decidir com o usuário.
- **Auto-update:** `tauri-plugin-updater` com par de chaves próprio do Tauri (não é assinatura da Apple/MS;
  gratuito). Endpoint `latest.json` no mesmo lugar dos downloads. Chave privada como secret do CI.
- **macOS sem notarização:** assinatura ad-hoc já ligada (`signingIdentity: "-"`, necessária no Apple Silicon);
  instruir "clique direito → Abrir" na primeira vez; o `xattr` de quarentena some depois disso.
- **Página de download** no site (`/baixar`) e `VITE_APP_DOWNLOAD_URL` apontando para ela (o PairDialog já mostra o link).

## Tarefas

- [ ] Decidir onde ficam os downloads.
- [ ] Workflow de release por tag `v*`; gerar chaves do updater; `latest.json`.
- [ ] Plugin updater no app (checar ao abrir e a cada 6 h; instalar ao sair).
- [ ] Página `/baixar` com detecção de SO.
