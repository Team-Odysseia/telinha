# Como testar o Telinha (na sua máquina)

O app desktop desta build fala com o backend em `http://localhost:8080`
(definido em `apps/desktop/.env`, `VITE_API_URL`). Depois do deploy, gere outra build
apontando para `https://api.telinha.odysseia.dev`.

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

Só uma pessoa transmite por sala. Clique direito em alguém (sendo dono) para bloquear/liberar a
transmissão ou encerrar a dela.

## 4. Áudio (macOS 14.2+)

O áudio usa os *process taps* do Core Audio, que só dá para testar com gente de verdade:

1. Na primeira transmissão com áudio, o macOS pede **Gravação de áudio do sistema** para o Telinha
   (Ajustes → Privacidade e Segurança → Gravação de Tela e Áudio do Sistema). Libere e transmita de novo.
2. **Tela inteira, "Automático"**: toque um vídeo no YouTube e entre numa call do Discord. Quem assiste
   ouve o YouTube e **não** ouve a call.
3. **Janela, "Automático"**: transmita a janela do Spotify/Music tocando e, ao mesmo tempo, um vídeo
   no navegador. Quem assiste ouve só o app da janela.
4. **Abrir o Discord no meio da transmissão**: em até ~3 s ele passa a ficar de fora.
5. Se aparecer "Transmitindo sem áudio: …", copie a mensagem.

## 5. Windows (com um amigo, contra produção)

1. GitHub → Actions → **check-windows** → a execução mais recente da `dev` → artefato
   `telinha-windows` (um `.exe`). Mande para o amigo.
2. Ele instala ("Mais informações → Executar assim mesmo" no SmartScreen), entra numa sala em
   `https://telinha.odysseia.dev` e segue o passo 3 acima.
3. Roteiro: transmitir a tela com YouTube tocando e o Discord em call (a call não pode vazar);
   transmitir a janela de um jogo; F5 no navegador durante "Conectando…"; fechar a janela capturada.
4. Se algo der errado, peça o arquivo `%LOCALAPPDATA%\app.telinha.desktop\logs\telinha.log`
   (no Mac: `~/Library/Logs/app.telinha.desktop/telinha.log`).

## Limitações desta versão

- Mac só com build local (é só para testes).
- Sem assinatura da Apple: em outro Mac, abra com clique direito → Abrir na primeira vez.
