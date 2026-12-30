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
   `telinha-windows` (o `Telinha.exe` portátil). Mande para o amigo.
2. Ele põe o `Telinha.exe` numa pasta dele (Documentos, por exemplo; não em Downloads), abre
   ("Mais informações → Executar assim mesmo" no SmartScreen), entra numa sala em
   `https://telinha.odysseia.dev` e segue o passo 3 acima. "Abrir no app" no site precisa abrir o
   app (o `telinha://` é registrado quando o exe abre pela primeira vez).
3. Roteiro: transmitir a tela com YouTube tocando e o Discord em call (a call não pode vazar);
   transmitir a janela de um jogo; F5 no navegador durante "Conectando…"; fechar a janela capturada.
4. Se algo der errado, peça o arquivo `%LOCALAPPDATA%\app.telinha.desktop\logs\telinha.log`
   (no Mac: `~/Library/Logs/app.telinha.desktop/telinha.log`).

## 6. Rodada de 2026-12-29 (prévia, 360p sob demanda, versões, exe portátil)

1. **Prévia**: com alguém transmitindo pelo app, quem está na sala vê a foto borrada (a primeira sai
   logo, depois atualiza a cada 60 s) e clica para assistir; quem transmite vê a foto nítida no site e, no app, a prévia em tempo real (~15 fps; ao minimizar a janela ela pausa).
2. **360p sob demanda**: no app, durante a transmissão, o gráfico de bitrate só mostra a linha do 360p
   e o selo "360p ligado" quando um espectador marca "Forçar 360p" (ou a conexão dele piora). Desmarcando,
   o 360p desliga uns 15 s depois. Ficar de olho: o 360p tem que chegar ao espectador (o vídeo fica menor).
3. **Trocar sem parar**: ao vivo, "Trocar tela ou áudio" → escolher outra tela/janela e outro modo de áudio →
   Aplicar. Quem assiste continua conectado e passa a ver a fonte nova; os gráficos não zeram. Testar também
   começar "Sem áudio" e ligar o áudio no meio (a faixa de áudio agora existe sempre, em silêncio quando sem áudio).
4. **Gráficos**: bitrate e frames perdidos se movem; "Limitado pela CPU/rede" aparece quando for o caso.
5. **Versões**: rodapé do site ("Site abc1234 · App 0.1.N") e do app ("App 0.1.N"); "Verificar
   atualizações" no app diz que está na mais recente.
6. **Atualização do exe** (depois do merge na `main`): com o `Telinha.exe` da release aberto, rode o
   `release-windows` de novo (Actions → Run workflow na `main`); no app, "Verificar atualizações" baixa,
   troca o exe e reabre na versão nova. Quem tem a 0.1.1 instalada recebe a atualização sozinho.
7. **Site novo**: com uma aba aberta, faça um deploy do site; em até 5 min (ou ao voltar para a aba)
   aparece o aviso "Há uma versão nova do Telinha" com o botão Atualizar.

## 7. Rodada de 2026-12-29 à noite (qualidade, janela fechada, sons, refresh, embed)

1. **Movimento**: transmita uma tela com um trailer de ação em tela cheia, com alguém assistindo no Chrome.
   A linha de detalhes do app mostra o codec (`VP8 (libvpx)`), o tamanho, o encode e a captura por quadro.
   Esperado: ~30 fps estáveis, "Limitado…" raro, captura em poucos ms. No começo a resolução pode subir aos
   poucos (640 → 1280 em 10–25 s) enquanto a banda é medida: no Movimento o FPS vem primeiro. No log
   (`~/Library/Logs/app.telinha.desktop/telinha.log`) sai uma linha `vídeo: …` a cada 10 s.
2. **Bitrate variável**: pause o vídeo; o gráfico de bitrate cai para poucas centenas de kbps e volta a subir
   (até ~3,5 Mbps) na ação.
3. **Texto**: troque para "Texto" no meio da transmissão (sem parar): quem assiste continua vendo e o texto
   (código, slides) fica mais nítido; o FPS pode cair em cena agitada, é o esperado.
4. **Janela fechada**: transmita uma janela (Bloco de Notas, TextEdit, um jogo) e feche-a. Em 1 a 3 s o app
   encerra com "A janela que você transmitia foi fechada", o áudio para e a sala vê a transmissão acabar.
   Trocar de janela no meio da transmissão não pode encerrar nada. **Minimizar a janela, dar alt-tab num jogo
   em tela cheia ou trocar de Space no Mac também não**: o vídeo congela e volta quando a janela volta.
5. **Sons**: duas abas na mesma sala. Entrar e sair, começar e parar de transmitir e abrir a transmissão tocam
   um aviso curto cada (🔔 no cabeçalho silencia). No app, começar e encerrar tocam (🔔 no rodapé).
6. **Refresh**: com o app transmitindo, dê F5 na aba de quem transmite. A transmissão continua, os outros não
   veem "saiu/entrou" e a aba volta já com "Parar transmissão". Fechar a aba de vez: em ~15 s a pessoa sai e a
   transmissão acaba. "Sair da sala" pelo site continua imediato.
7. **Embed**: cole um link de convite no Discord: aparece o card com a imagem do Telinha.

## Limitações desta versão

- Mac só com build local (é só para testes).
- Sem assinatura da Apple: em outro Mac, abra com clique direito → Abrir na primeira vez.
