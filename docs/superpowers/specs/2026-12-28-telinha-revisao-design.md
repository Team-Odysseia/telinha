# Telinha — Revisão de escopo

Data: 2026-12-28
Status: aprovado pelo usuário
Altera: `2026-12-21-telinha-design.md`. O que não for citado aqui continua valendo.

## 1. Por que revisar

Com backend, site e app de macOS (vídeo) prontos, o usuário reduziu o escopo para colocar o Telinha nas mãos
dos amigos mais cedo:

- **Plataformas:** só **Windows** (onde está a maioria dos usuários) e **macOS** (só para o usuário testar).
  Linux sai por enquanto.
- **Uma transmissão por sala.** O dono continua podendo cortar qualquer transmissão.
- **Dois modos de transmissão por sala:** lista de bloqueio e lista de liberação.
- **Áudio completo**, como na spec original §5.3.
- **Build automático no GitHub só para o Windows**, com auto-update.

Itens marcados **[decisão do Claude]** foram propostos por mim e não contestados.

## 2. Produto

### 2.1 Uma transmissão por sala
Substitui "várias pessoas transmitindo" (§2) e a grade (§5.4).
- Com alguém transmitindo (inclusive em "Conectando…"), o `stream_start` de outra pessoa é recusado com
  `room_busy`: "Fulano já está transmitindo." O botão "Transmitir" do site fica desativado com esse texto, e o
  app mostra o mesmo estado. **[decisão do Claude]**
- O dono não toma a vez automaticamente: encerra a transmissão atual (`end_stream`) e depois inicia a sua. Sem
  fila: quem clicar primeiro depois que acabar. **[decisão do Claude]**
- Assistir continua sendo por clique (não assina sozinho), para não gastar cota nem enganar o corte por
  ociosidade. **[decisão do Claude]**
- Site: sai a grade. Uma área de vídeo única com 720p/360p (troca automática e opção de forçar 360p), volume,
  mute e tela cheia. Camada `high` por padrão, caindo para `low` pela regra atual de perda e congelamento.

### 2.2 Modos de transmissão
Substitui a política "Quem pode transmitir" da §5.2. Os nomes no banco continuam os mesmos.
- `everyone` = **lista de bloqueio** (padrão): todos transmitem, exceto quem o dono bloquear.
- `permitted` = **lista de liberação**: só o dono transmite, e ele libera pessoa por pessoa.
- As duas listas existem em paralelo, por ID de dispositivo, enquanto a sala viver. Trocar de modo não apaga
  nenhuma delas. O modo é escolhido ao criar a sala (padrão: bloqueio) e pode ser trocado nas configurações.
  **[decisão do Claude]**
- `canShare = dono || (everyone && !bloqueado) || (permitted && liberado)`. Bloquear quem está transmitindo
  encerra a transmissão.
- Clique direito no membro: "Bloquear de transmitir" / "Desbloquear" no modo bloqueio; "Liberar para
  transmitir" / "Tirar permissão" no modo liberação.

### 2.3 Fora por enquanto
- **Miniaturas** (§5.4): com uma transmissão só, deixam de fazer sentido.
- **Linux** (§3, §7).

### 2.4 Áudio
Como a §5.3, no Mac e no Windows. **Plano B do Windows (decisão do usuário):** se o "sistema menos apps de voz"
(capturar por sessão e mixar) falhar no spike, a tela inteira usa o exclude nativo do WASAPI **só para o
Discord**.

## 3. Plataformas e distribuição

- **macOS:** só builds locais (`just desktop-build`, x64, no Mac Intel do usuário). Sem release, sem CI de Mac.
- **Windows:** x64, instalador **NSIS** (sem MSI). **[decisão do Claude]** Sem assinatura de código. A
  página de download explica o SmartScreen ("Mais informações → Executar assim mesmo").
- **Testes no Windows (decisão do usuário: sem VM):** o CI compila e um amigo testa o instalador contra o
  backend **de produção**. Por isso o deploy vem antes do app de Windows.
- **Domínio:** `odysseia.dev`. Site em `telinha.odysseia.dev`, API em `api.telinha.odysseia.dev`.
- **CI (GitHub Actions; repositório público, sem custo nos runners padrão):**
  - `release-windows.yml`: roda em push na `main` que mexa em `apps/desktop/**`
    **[decisão do Claude]**. Compila no `windows-latest` com a versão `0.1.<github.run_number>` aplicada no
    `tauri.conf.json` **[decisão do Claude]** e o endereço da API vindo da variável de repositório
    `TELINHA_API_URL`. Assina os artefatos do updater com a chave do Tauri (secret) e publica a release, com o
    `latest.json`, nas releases do próprio repositório, com o `GITHUB_TOKEN`. **Atualizado em 2026-12-28:** o
    repositório `Team-Odysseia/telinha` passou a ser público (decisão do usuário), o que libera os downloads e deixa
    os minutos de Actions sem custo nos runners padrão; o repo separado `telinha-releases` deixou de existir no plano.
  - `check-windows.yml`: **manual** (`workflow_dispatch`) em qualquer branch. Gera o instalador como artefato,
    para testar a partir da `dev` sem gastar minutos a cada push. **[decisão do Claude]**
  - CI do servidor (`ci/server.yml`) e do site (vitest + build), em push e PR.
- **Auto-update:** `tauri-plugin-updater` com o endpoint
  `https://github.com/Team-Odysseia/telinha/releases/latest/download/latest.json`. Checa ao abrir e a
  cada 6 h, e instala ao sair. No Mac o plugin fica inerte, porque o `latest.json` não tem entrada `darwin`.
- **Página `/baixar`** no site, com o link do instalador mais recente e o passo do SmartScreen.
  `VITE_APP_DOWNLOAD_URL` aponta para ela.

## 4. Fluxo git

- O trabalho vai para a `dev` e é testado ali.
- Quando estiver tudo certo, abre-se um PR `dev` → `main`. O merge na `main` gera o deploy (Railway e Cloudflare
  Pages) e, se o app mudou, a release do Windows.
- A `main` fica protegida depois do primeiro merge.

## 5. Ordem de construção

Substitui a §11. "Vídeo no ar cedo":

1. Fechar o Plano 4 (correções da revisão do app de macOS).
2. Regras da sala: uma transmissão por sala, listas de bloqueio e liberação, site sem grade.
3. Deploy: primeiro PR para a `main`. O usuário transmite do Mac contra produção.
4. App no Windows (vídeo): CI manual e teste com um amigo.
5. Distribuição do Windows: release automática, updater e `/baixar`. É a primeira release para os amigos.
6. Áudio no macOS.
7. Áudio no Windows, entregue por auto-update.
