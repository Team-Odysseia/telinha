# Como testar o Telinha (na sua máquina)

O app desktop desta build fala com o backend em `http://localhost:8080`
(definido em `apps/desktop/.env`, `VITE_API_URL`). Depois do deploy, gere outra build
apontando para `https://api.telinha.<seu-dominio>`.

## 1. Subir o backend e o site

Em três terminais, na raiz do repositório:

    just db        # Postgres 18 (OrbStack)
    just server    # backend Go em :8080 (lê apps/server/.env)
    just web       # site em http://localhost:5173

## 2. Instalar o app

1. Abra `apps/desktop/src-tauri/target/release/bundle/dmg/Telinha_0.1.0_x64.dmg`
   e arraste o Telinha para Aplicativos (ou rode o `Telinha.app` direto da pasta `bundle/macos`).
2. Na primeira vez, o macOS pede **Gravação de Tela**: Ajustes do Sistema → Privacidade e
   Segurança → Gravação de Tela → ligue o Telinha e **abra o app de novo**.

## 3. Transmitir

1. No navegador, crie uma sala em http://localhost:5173.
2. Clique em **Transmitir**. Aparece um código (ex.: `K7QM-4TX2`) e o botão **Abrir no app**.
3. Clique em **Abrir no app** (ou digite o código no app). O site mostra "🖥 App conectado".
4. Clique em **Transmitir** de novo: o app vem para frente. Escolha a tela ou a janela e clique em
   **Transmitir** no app.
5. Abra o link da sala em outro navegador (ou janela anônima) e clique em quem está com 🔴.

O app fica na bandeja (barra de menus) ao fechar a janela; "Sair" fica no menu da bandeja.

## Limitações desta versão

- Só vídeo (até 720p30). Áudio vem na próxima versão.
- Só macOS. Windows e Linux vêm depois.
- Sem assinatura da Apple: em outro Mac, abra com clique direito → Abrir na primeira vez.
