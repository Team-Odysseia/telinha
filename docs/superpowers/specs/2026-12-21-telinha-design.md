# Telinha — Documento de Design

Data: 2026-12-21
Status: rascunho para aprovação

## 1. Intenção e porquê

O Go Live (compartilhamento de tela) do Discord está bloqueado no Brasil, sem data de retorno. O Telinha é um **substituto temporário** para um grupo de amigos (e amigos desses amigos) até o Go Live voltar.

As alternativas existentes (Fluxer, TeamSpeak 6) compartilham tela de forma peer-to-peer: quem transmite envia um stream separado para cada espectador, e a qualidade e a estabilidade desabam. O Telinha precisa ser **estável e com qualidade**: quem transmite envia **um** stream para um servidor de mídia (SFU), que repassa a cada espectador.

O pessoal continua na call de voz do Discord. O Telinha serve só para transmitir e assistir telas.

**Sucesso** é o grupo usar o Telinha toda noite no lugar do Go Live sem reclamar de travamento, com custo mensal perto de zero.

## 2. Objetivos, não-objetivos e anti-objetivos

### Objetivos
- Transmitir uma janela de aplicativo ou a tela inteira, com áudio, em até **720p30**, de forma estável.
- Várias pessoas transmitindo ao mesmo tempo num lobby. Cada espectador escolhe quem assistir: uma transmissão ou várias em grade.
- **Assistir sempre pelo navegador** (Chrome e Firefox com suporte total). O site é a interface principal do lobby: entrar, assistir e moderar.
- O **app desktop** (Windows, macOS, Linux) é só o **controlador da transmissão**: escolher a fonte, capturar e enviar. Ele é **pareado** com a pessoa no navegador (seção 5.2.1).
- Moderação simples: dono do lobby, expulsar e banir, controle de quem pode transmitir, e admin global.
- Custo mensal dentro da cota grátis da Cloudflare (1.000 GB/mês), com trava automática.

### Não-objetivos
- Chat de voz ou de texto (o pessoal usa o Discord).
- Contas com email e senha. A identidade é nickname mais ID de dispositivo.
- Resolução acima de 720p30.
- Transmitir pelo navegador. A captura é sempre feita pelo app.
- Assistir dentro do app desktop.
- Assinatura de código (Apple Developer, certificado Windows), por enquanto.
- Lista pública de lobbies. Só se entra por link.
- Gravação, replay, app mobile.
- Escalar para muitos usuários ou abrir ao público.

### Anti-objetivos (deixaria de servir mesmo funcionando)
- Stream que trava ou pixeliza com frequência: o mesmo problema dos concorrentes P2P.
- Conta da Cloudflare ou do Railway estourando sem aviso.
- O áudio da call do Discord vazando na transmissão, de modo que os amigos ouvem eco de si mesmos.
- Instalação ou entrada no lobby complicadas a ponto de o amigo do amigo desistir.
- Engenharia de produto de longo prazo num projeto que deve viver meses.

## 3. Restrições

- **Hospedagem:** backend Go e Postgres no **Railway**. O Railway **não aceita UDP de entrada**, então não dá para hospedar um servidor de mídia lá.
- **Domínio na Cloudflare.**
- **Banco:** Postgres 18, com chaves primárias UUIDv7 geradas pelo próprio banco (`DEFAULT uuidv7()`, nativo no PG18).
- **Cliente desktop:** Tauri 2 + Vue 3.
- **Plataformas de transmissão:** Windows, macOS e Linux. O Linux do usuário principal roda **X11 + PulseAudio** (sem servidor PipeWire), e esse é o primeiro alvo de teste no Linux. Wayland, via portal e PipeWire, é suportado como caminho secundário.
- **Sem assinatura de código** (decisão do usuário), com estas consequências:
  - No macOS: o app abre com clique direito → Abrir, ou com `xattr -cr`, e **o sistema pede de novo a permissão de gravação de tela a cada atualização**.
  - No Windows: aviso do SmartScreen na instalação.
  - O auto-update do Tauri continua funcionando, porque usa uma chave de assinatura própria, gratuita, separada da assinatura de código.
  - O site deve ter uma página de instalação explicando esses passos por SO.
- **Navegadores para assistir:** Chrome e Firefox, no mínimo.
- **Áudio por aplicativo exige versões mínimas:** Windows 10 2004+ (WASAPI process loopback), macOS 13+ (ScreenCaptureKit com áudio), e no Linux PulseAudio ou PipeWire (via pipewire-pulse).
- **Captura de tela no Linux/Wayland** passa obrigatoriamente pelo xdg-desktop-portal, que entrega o vídeo via PipeWire (o daemon do PipeWire precisa estar rodando para vídeo, mesmo com áudio no PulseAudio). No X11 a captura é direta.
- **O webview do Tauri não serve para capturar.** `getDisplayMedia` tem bugs no WKWebView e nenhum webview captura áudio de um app específico. Captura, codificação e envio da mídia ficam no lado **Rust**.

## 4. Abordagens consideradas

| | A) Cloudflare Realtime SFU + Go no Railway ✅ **escolhida** | B) LiveKit em VPS própria + Go no Railway |
|---|---|---|
| Mídia | SFU gerenciado da Cloudflare, anycast, com PoP no Brasil | LiveKit self-hosted numa VPS com UDP (ex.: São Paulo) |
| Custo | 1.000 GB/mês grátis, depois US$0,05/GB. Ingress grátis | US$6–12/mês de VPS, banda geralmente inclusa |
| Esforço | Sem SDK pronto: negociação WebRTC e troca de camadas do simulcast ficam por nossa conta | SDKs maduros (Rust, JS, Go). Simulcast adaptativo de fábrica |
| Operação | Nada para manter | Mais um servidor para manter e atualizar |
| Estado da sala | Só no backend Go (fonte única de verdade) | Dividido entre LiveKit e backend |

**Descartados:**
- SFU próprio (Pion ou LiveKit) no Railway via TCP: perde a estabilidade, por causa do head-of-line blocking.
- LiveKit Cloud: cobrança por minuto, bem mais caro.

**Por que A:** encaixa no Railway e na Cloudflare que o usuário já tem, o custo tende a zero no uso previsto e o backend é a única fonte de verdade.

**Plano de contingência:** se o protótipo (seção 11) mostrar problema sério na Cloudflare, migrar para B. O código de captura e codificação no Rust é o mesmo (libwebrtc), muda só a sinalização.

## 5. Decisões de produto

Itens marcados **[decisão do Claude]** foram propostos por mim e não contestados. O usuário pode revisar.

### 5.1 Identidade
- Sem conta. Ao entrar, a pessoa escolhe um **nickname**.
- **ID de dispositivo:** token aleatório gerado no primeiro uso. No app fica no `tauri-plugin-store`, no site no `localStorage`. O servidor guarda só o hash. Bans usam esse ID. **[decisão do Claude]**
- **IP como sinal auxiliar** de ban, não como chave principal: CGNAT é muito comum no Brasil e banir só por IP atinge inocentes.
- **MAC address foi descartado.** Não chega ao servidor pela internet, é trivial de falsificar quando o app reporta, e os SOs randomizam. **[decisão do Claude, explicada ao usuário]**
- O nickname não precisa ser único globalmente, só dentro do lobby. Se houver colisão, o servidor acrescenta um sufixo. **[decisão do Claude]**

### 5.2 Lobbies
- **Link por lobby** (ex.: `https://telinha.<dominio>/l/<codigo>`). Não existe listagem pública.
- **O lobby vive enquanto tem gente.** Quando a sala fica vazia, ela é **excluída** e o link passa a ser inválido (decisão do usuário).
  - Há uma tolerância de **60 s** antes de excluir, para que um F5 ou uma queda rápida da última pessoa não matem a sala. **[decisão do Claude]**
  - Códigos de sala nunca são reutilizados. Um link antigo mostra "Essa sala não existe mais".
- **Senha opcional:**
  - Ao criar o lobby, dá para definir uma senha.
  - O dono pode **definir, trocar ou remover** a senha a qualquer momento (decisão do usuário).
  - Trocar a senha não expulsa quem já está dentro. Vale só para novas entradas e reconexões depois da tolerância. **[decisão do Claude]**
  - A senha é guardada com hash argon2id. Tentativas erradas têm rate limit por IP e por dispositivo. **[decisão do Claude]**
  - O link de convite **não** carrega a senha: quem recebe o link digita a senha. **[decisão do Claude]**
- Qualquer pessoa pode criar um lobby. **[decisão do Claude]** Se virar problema, o admin restringe.
- **Limite de 15 pessoas por lobby**, configurável pelo admin. **[decisão do Claude]**
- **Dono:**
  - Um único cargo, transferível.
  - **Transferência manual:** clique direito no usuário → "Tornar dono".
  - **Transferência automática:** se o dono sai e há gente na sala, o cargo vai para quem está presente há mais tempo.
  - Quem cria a sala começa como dono.
  - Não existe o cargo de "criador". Se o dono antigo quiser o controle de volta, cria outra sala (decisão do usuário).
- **O dono pode:**
  - expulsar;
  - banir do lobby (por ID de dispositivo, mais o IP como sinal);
  - encerrar a transmissão de alguém;
  - transferir o cargo;
  - mudar a política de transmissão;
  - dar ou tirar a permissão de transmitir;
  - definir, trocar ou remover a senha da sala.
- **Política "Quem pode transmitir":**
  - *Todos* (padrão **[decisão do Claude]**) ou *Só quem tem permissão*.
  - A permissão fica salva por ID de dispositivo enquanto o lobby existir, e vale se a pessoa sair e voltar. Bans e permissões morrem junto com a sala.
  - O dono sempre pode transmitir.
- **Sem cargo de moderador** nesta versão.

#### 5.2.1 Pareamento app ↔ navegador
A pessoa vive no navegador, e o app só transmite. O app precisa saber **quem** está transmitindo e **em qual lobby**.
- **Parear (uma vez):**
  - No site, a pessoa clica em "Transmitir". Se não houver app pareado, o site mostra um **código de pareamento** (curto, ex.: `K7QM-4TX2`, uso único, expira em 10 min) e um botão **"Abrir no app"** (deep link `telinha://pair?code=...`) para evitar copiar e colar.
  - Colar o código no app, ou clicar no link, vincula o app ao **ID de dispositivo daquele navegador**. O app recebe uma credencial própria ligada a essa identidade e guarda no `tauri-plugin-store`. Os bans dessa identidade valem para o app também.
  - Ideia do usuário: código único que identifica usuário e lobby. **[decisão do Claude]** O pareamento fica persistente e o lobby é seguido dinamicamente (abaixo), para não precisar de um código novo a cada sala.
- **Transmitir (sempre depois de parear):**
  1. O app fica conectado ao backend, minimizado na bandeja.
  2. Ao clicar "Transmitir" no site, o backend manda ao app pareado o comando "transmitir no lobby X".
  3. O app vem para frente com o seletor de fonte (tela ou janela, e fontes de áudio).
  4. A transmissão entra no lobby em que o navegador está. **[decisão do Claude]**
- **Navegador fora de qualquer lobby:** o app mostra "Entre numa sala pelo navegador".
- **Navegador sai do lobby** (aba fechada ou desconexão): o app encerra a transmissão naquele lobby. **[decisão do Claude]**
- O site mostra se o app pareado está online, com opções de despareamento e de repareamento.
- **Uma identidade transmite um stream por vez.** Vários streamers no lobby são várias pessoas, cada uma com seu navegador e seu app.
- **Interface do app:** mínima.
  - Estado da conexão e o lobby atual.
  - Seletor de fonte e de áudio.
  - Botões de iniciar e parar, e o indicador de quantos assistem.
  - Tela de pareamento. **[decisão do Claude]** Pode ser acrescentado depois.
- **Admin global (o usuário):** painel web protegido por segredo de admin (variável de ambiente). **[decisão do Claude]** O painel permite:
  - banir globalmente;
  - ver e apagar lobbies;
  - ver o consumo do mês;
  - ajustar o teto de qualidade, o limite por lobby e o limite da trava.

### 5.3 Transmissão
- **O que transmitir:** a tela inteira (um monitor) ou uma janela de aplicativo.
- **Áudio padrão:**
  - Ao compartilhar um app: o áudio **daquele app**. No Windows inclui a árvore de processos, porque jogos e navegadores tocam áudio em processos filhos.
  - Ao compartilhar a tela inteira: o áudio do **computador inteiro**, **excluindo os apps de voz: Discord (incluindo PTB e Canary), TeamSpeak e Fluxer**, para evitar eco da call (decisão do usuário).
    - A lista de exclusão é identificada por nome de processo ou bundle id em cada SO.
    - A lista é editável nas configurações do app, para cobrir outros apps de voz. **[decisão do Claude]**
  - Como assistir é feito pelo navegador, o áudio do navegador **entra** no "computador inteiro", inclusive outras transmissões que quem transmite esteja assistindo. Não dá para separar uma aba por processo.
  - O app mostra um aviso disso, e a pessoa pode tirar o navegador da lista de fontes. **[decisão do Claude]**
- **Controle de fontes de áudio:** quem transmite pode trocar e combinar as fontes na hora: nenhum áudio, áudio do sistema ou uma lista de apps. O app mostra quais apps estão tocando som.
- **Qualidade:**
  - **Teto de 720p30** (decisão do usuário), e o admin pode baixar esse teto.
  - O vídeo sai em **simulcast de 2 camadas: 720p30 (~2 Mbps) e 360p30 (~0,6 Mbps)**. **[decisão do Claude]**
  - O encoder adapta a taxa ao upload disponível.
  - Codec H.264 com encoder de hardware quando houver (NVENC, VAAPI, VideoToolbox, ou Media Foundation no Windows), com fallback para software. Em 720p30, encoder de software também é aceitável.
  - Áudio em Opus estéreo, ~128 kbps. **[decisão do Claude]**
- **Corte automático:** se a transmissão fica **5 minutos sem nenhum espectador**, o servidor encerra a transmissão e avisa quem transmite (decisão do usuário). Quem só vê a miniatura não conta como espectador. **[decisão do Claude]** Aos 4 minutos, quem transmite recebe um aviso. **[decisão do Claude]**

### 5.4 Assistir (sempre no navegador)
- A lista da sala mostra cada pessoa, um indicador de quem está transmitindo e quantos assistem cada transmissão.
- **Miniaturas de preview:**
  - O app de quem transmite envia **um JPEG pequeno a cada ~10 s** ao backend, via HTTP, e o backend repassa aos membros da sala.
  - A miniatura **não passa pela Cloudflare**, para não gastar a cota de egress. **[decisão do Claude]**
- O espectador clica numa transmissão para assistir. Pode assistir várias em grade.
- **Escolha de camada:**
  - Em tela cheia ou numa tile grande: 720p.
  - Em grade com tiles pequenas: 360p.
  - **A camada é decidida pelo cliente, não pelo SFU.** O protótipo mostrou que o modo automático da Cloudflare (`priorityOrdering: "asciibetical"`) começa em 360p e não sobe. O site assina com `priorityOrdering: "none"` e troca de camada via `tracks/update`: desce para 360p quando a perda de pacotes ou os congelamentos sobem, e volta a tentar 720p depois de um tempo estável. (achado do protótipo, `spikes/cf-sfu/README.md`)
  - O espectador pode forçar 360p manualmente.
- Volume individual por transmissão, mute e tela cheia.
- Esboço da tela do lobby (layout final fica com o builder):

```
┌─────────────────────────────────────────────────────────────┐
│ Sala do Fulano                    [Transmitir] [⚙ Sala]     │
├───────────────┬─────────────────────────────────────────────┤
│ NA SALA (6)   │                                             │
│ 👑 fulano     │        [ transmissão de beltrano ]          │
│ 🔴 beltrano 3👁│             720p30 · 🔊 ━━━━○──             │
│ 🔴 ciclano 1👁 │                                             │
│    joão       ├──────────────────┬──────────────────────────┤
│    maria      │ [mini ciclano]   │ [mini ...]               │
│    zé (web)   │  clique p/ ver   │                          │
└───────────────┴──────────────────┴──────────────────────────┘
```

### 5.5 Trava de orçamento
- **Objetivo:** não ultrapassar a cota grátis mensal de 1.000 GB de egress da Cloudflare (SFU e TURN somados).
- **Não foi encontrado endpoint de analytics por app para o SFU** (só para TURN). Por isso o Telinha **mede o próprio consumo**: **[decisão do Claude]**
  - Cada cliente espectador reporta ao backend, a cada ~30 s, os `bytesReceived` de cada track (via `getStats()`).
  - O backend também calcula uma **estimativa própria**: tempo de inscrição × taxa da camada. Para cada inscrição, vale o **maior** dos dois valores, para que um cliente que não reporta não escape da conta.
  - O consumo TURN pode ser conferido via GraphQL Analytics (`callsTurnUsageAdaptiveGroups`), se for relevante.
- **Limites (configuráveis no painel admin):**
  - Aviso no painel ao atingir 75%.
  - **Trava em 900 GB** (90%). A margem existe porque a medição é estimada. **[decisão do Claude]**
- **Ao travar:**
  - Novas inscrições para assistir e novas transmissões são recusadas.
  - As inscrições ativas são encerradas, com mensagem clara ("cota do mês atingida, volta dia 1").
  - O admin pode destravar manualmente.
- **O mês reinicia no dia 1 (UTC)**, ou no dia configurado para casar com o ciclo de cobrança da Cloudflare.

## 6. Arquitetura

```
 [App Tauri]──WebSocket+HTTPS──┐
  (Rust: captura, encode,      │
   WebRTC p/ publicar)         ▼
                         [Backend Go – Railway] ──HTTPS──▶ [Cloudflare Realtime API]
 [Site (Vue) – CF Pages]──WS───┘        │
                                        ▼
                                [Postgres 18 – Railway]

 Mídia (UDP/WebRTC):  App Tauri ⇄ Cloudflare SFU ⇄ Espectadores (app ou navegador)
```

- **Backend Go (uma instância no Railway):**
  - API HTTP, WebSocket de sinalização e presença, e o único dono do segredo da Cloudflare.
  - Todas as chamadas à API da Cloudflare (sessions/new, tracks/new, tracks/update, tracks/close) passam por ele. Os clientes mandam ao backend as ofertas e respostas SDP, e o backend repassa.
  - **O estado ao vivo fica em memória:** quem está em qual sala, quais tracks existem, quem está inscrito em quê. Não há Redis; uma instância só basta. **[decisão do Claude]**
- **Postgres:** só o que precisa persistir: dispositivos, lobbies, dono atual, permissões, bans e consumo mensal.
- **Cloudflare:**
  - DNS do domínio.
  - **Pages** hospeda o site espectador (grátis). **[decisão do Claude]**
  - **Realtime SFU** para a mídia.
  - **Realtime TURN** para redes restritivas.
  - Subdomínios sugeridos: `telinha.<dominio>` (site) e `api.telinha.<dominio>` (backend no Railway, por domínio customizado).
- **Site (Vue):** a interface completa do lobby: entrar, assistir com WebRTC em JS (Chrome e Firefox), moderar, parear o app e o painel admin.
- **App (Tauri):**
  - Interface Vue mínima de controlador.
  - Toda a mídia em Rust, com uma `PeerConnection` libwebrtc própria. A interface controla a transmissão via comandos e eventos do Tauri.
  - Conexão WebSocket própria com o backend, autenticada pela credencial de pareamento.
  - **O app nunca reproduz mídia.**

### 6.1 Modelo de dados (Postgres 18)
Todas as PKs são `uuid DEFAULT uuidv7()`. Esboço, com refinamento a cargo do builder:
- `devices`: `id`, `token_hash` (único), `last_nickname`, `last_ip inet`, `created_at`, `last_seen_at`
- `app_pairings`: `id`, `device_id` (a identidade do navegador), `app_token_hash`, `app_os`, `created_at`, `last_seen_at`, `revoked_at`
- `pairing_codes`: `code`, `device_id`, `expires_at`, `used_at`
- `lobbies`: `id`, `code` (curto, único, nunca reutilizado), `name`, `owner_device_id`, `password_hash` (nulo quando sem senha), `share_policy` (`everyone` | `permitted`), `max_members`, `created_at`, `deleted_at`. A exclusão é soft: `deleted_at` marca a sala como morta, e o código continua reservado.
- Permissões e bans de lobby são apagados (ou ignorados) quando a sala morre.
- `lobby_share_permissions`: `lobby_id`, `device_id`, `granted_by`, `created_at`
- `lobby_bans`: `id`, `lobby_id`, `device_id`, `ip inet`, `banned_by`, `created_at`
- `global_bans`: `id`, `device_id`, `ip inet`, `reason`, `created_at`
- `usage_periods`: `id`, `period_start date`, `egress_bytes bigint`, `locked boolean`, `locked_at`
- `settings`: chave/valor para as configurações do admin (teto de qualidade, limite da trava, limite por lobby)

### 6.2 Fluxos principais (alto nível)
1. **Entrar:**
   1. O cliente abre o link e manda nickname e token de dispositivo.
   2. O backend checa os bans (global e do lobby) e o limite de membros.
   3. O cliente entra no WebSocket da sala e recebe o estado: membros, dono, transmissões e miniaturas.
2. **Transmitir:**
   1. O navegador pede "Transmitir" e o backend aciona o app pareado (seção 5.2.1). O backend checa a permissão e a trava.
   2. O app Rust cria a `PeerConnection` com simulcast e manda a oferta ao backend.
   3. O backend cria a sessão e as tracks na Cloudflare e devolve a resposta.
   4. O backend anuncia a transmissão na sala.
3. **Assistir:**
   1. O cliente pede a inscrição.
   2. O backend checa a trava e chama tracks/new na sessão do espectador, com a camada preferida.
   3. O espectador renegocia e o backend começa a medir o consumo.
4. **Trocar de camada:** o cliente avisa o tamanho da tile ou a escolha manual, e o backend chama tracks/update.
5. **Corte por 5 minutos sem espectadores:** um timer por transmissão no backend dispara o aviso e o encerramento.
6. **Saída do dono:** se ainda há membros na sala, o backend transfere o cargo para quem entrou há mais tempo, persiste e anuncia.

## 7. Stack e dependências

### Backend (Go, versão estável atual)
| Função | Dependência | Por quê |
|---|---|---|
| HTTP e roteamento | `net/http` + `github.com/go-chi/chi/v5` | Compatível com stdlib, middlewares maduros |
| WebSocket | `github.com/coder/websocket` | Mantido, API idiomática com context |
| Postgres | `github.com/jackc/pgx/v5` (pgxpool) | Driver mais performático e completo |
| Queries | `sqlc` | SQL puro com código Go tipado gerado |
| Migrações | `github.com/pressly/goose/v3` (migrações embutidas no binário) | Simples, roda no boot |
| Config | `github.com/caarlos0/env/v11` | Config por variáveis de ambiente (padrão Railway) |
| Logs | `log/slog` (stdlib) | Estruturado, sem dependência |
| Rate limit | `golang.org/x/time/rate` | Limitar criação de lobby, entrada, tentativas de senha e mensagens |
| Hash de senha | `golang.org/x/crypto/argon2` (argon2id) | Senha de lobby e segredo do admin |
| UUID | gerado no Postgres (`uuidv7()`), tipo `pgtype.UUID` / `github.com/google/uuid` | UUIDv7 nativo no PG18 |
| Cloudflare Realtime | cliente HTTP próprio e pequeno | A API é simples e não há SDK Go oficial para sessions/tracks |
| Tipos compartilhados | `github.com/gzuidhof/tygo` | Gera os tipos TS do protocolo WS a partir das structs Go |
| Testes | `testing` + `github.com/testcontainers/testcontainers-go` (Postgres) | Integração com banco real |

### Frontend (Vue: o site e a interface mínima do app, no mesmo monorepo, compartilhando tipos e componentes)
| Função | Dependência |
|---|---|
| Monorepo | `pnpm` workspaces |
| Build | Vite + TypeScript |
| Framework | Vue 3 (Composition API, `<script setup>`) |
| Estado | Pinia |
| Rotas | Vue Router |
| Utilitários | VueUse |
| Estilo e componentes | Tailwind CSS v4 + Reka UI (via shadcn-vue) |
| Testes | Vitest; Playwright para o site em Chrome e Firefox |

Idioma único: PT-BR, sem i18n. **[decisão do Claude]**

### Desktop (Tauri 2, Rust)
| Função | Dependência | Observação |
|---|---|---|
| Shell | `tauri` 2 | |
| Plugins | `tauri-plugin-store` (token do dispositivo), `tauri-plugin-updater` (auto-update para os amigos), `tauri-plugin-single-instance`, `tauri-plugin-deep-link` (`telinha://pair?code=...`), `tauri-plugin-opener`, bandeja do sistema (`tray-icon`, nativo do Tauri 2) | Updater, deep-link e bandeja: **[decisão do Claude]** |
| WebRTC e encode | `libwebrtc` (crate do repositório `livekit/rust-sdks`, usado **sem** o servidor LiveKit) | Google libwebrtc com simulcast e encoders de hardware (NVENC, VAAPI, VideoToolbox) |
| Captura de vídeo | 1ª opção: `DesktopCapturer` do próprio `libwebrtc` (tela e janela nos 3 SOs, inclusive o portal PipeWire no Wayland). Alternativas por SO: `screencapturekit` (macOS), `windows-capture` (Windows Graphics Capture), `ashpd` + `pipewire` (Linux/Wayland) | Começar pelo libwebrtc e cair para as alternativas onde falhar |
| Áudio macOS | `screencapturekit` | Áudio do app via filtro de conteúdo (macOS 13+). Exclui apps no modo tela inteira |
| Áudio Windows | `wasapi` | `new_application_loopback_client(pid, include_tree)`, Win10 2004+. No modo sistema, capturar por sessão de áudio excluindo os apps de voz (Discord, TeamSpeak, Fluxer) e mixar (o exclude nativo aceita só uma árvore) |
| Áudio Linux | `libpulse-binding` | Captura por sink-input (`monitor-stream`). No modo sistema, gravar cada sink-input exceto os apps de voz e mixar (o monitor do sink incluiria o Discord). Funciona em PulseAudio **e** em PipeWire via pipewire-pulse |
| Alternativa de áudio unificado | `capture-system-or-process-audio` | Avaliar a maturidade. Pode substituir os três acima |
| Runtime e serialização | `tokio`, `serde`, `tracing` | |

### Infra e distribuição
- **Railway:** serviço Go (Dockerfile multi-stage) e Postgres 18. Confirmar se o template do Railway já oferece o 18. Se não, usar uma imagem `postgres:18`.
- **Cloudflare:** DNS, Pages (site), Realtime SFU e TURN (um app Realtime, com segredos no Railway).
- **CI:** GitHub Actions com `tauri-apps/tauri-action` gerando instaladores para Windows (`.msi`/NSIS), macOS (`.dmg`, arm64 e x64) e Linux (AppImage e `.deb`), além de deploy do backend e do site.

## 8. Protocolo (esboço)

Uma conexão WebSocket por cliente, com mensagens JSON tipadas `{type, payload}`, e tipos TS gerados pelo `tygo`. Categorias:
- **Pareamento:**
  - `create_pairing_code` (navegador), `pair` (app, com o código), `app_status` (online ou offline)
  - `stream_request`: o backend manda ao app "transmitir no lobby X"
  - `lobby_changed` e `lobby_left`: o app segue o navegador
- **Presença:** `join`, `member_joined`, `member_left`, `owner_changed`, `room_state`
- **Transmissão:** `start_stream`, `stream_started`, `stream_ended` (com motivo: `user`, `owner`, `idle`, `budget`), `idle_warning`
- **Assistir:** `subscribe`, `unsubscribe`, `set_layer`, `stats_report`
- **SDP:** `sdp_offer`, `sdp_answer`, `renegotiate`, com o backend fazendo o proxy para a Cloudflare
- **Moderação:** `kick`, `ban`, `transfer_owner`, `set_share_policy`, `grant_share`, `revoke_share`, `stop_stream`, `set_password` (definir, trocar ou remover)
- **Ciclo da sala:** `lobby_closed` (sala excluída após ficar vazia)
- **Sistema:** `budget_status`, `error`

As miniaturas sobem por `POST /lobbies/{code}/streams/{id}/thumbnail` e a sala é notificada pelo WS.

## 9. Riscos conhecidos

1. **Simulcast nativo mais Cloudflare em 720p30.** É o núcleo do produto e ainda não foi validado. Mitigação: protótipo primeiro (seção 11).
2. **Fluxo de pareamento.** Precisa ser à prova de amigo de amigo: deep link funcionando nos 3 SOs, e um código fácil de digitar como fallback.
3. **Áudio por app nos três SOs**, sobretudo a exclusão do Discord no modo sistema no Windows.
4. **Precisão da medição de consumo.** Por isso a margem de 10%.
5. **Sem assinatura de código.** É atrito aceito pelo usuário (seção 3). Mitigação: página de instalação clara no site.

## 10. Questões em aberto e decisões pós-revisão

### Decididas por mim após a revisão do builder **[decisão do Claude]**
- **IP como sinal de ban:** um dispositivo novo vindo de um IP banido **entra**, mas aparece marcado para o dono e o admin como "possível ban evadido". O dono pode banir com um clique. Ao banir globalmente, o admin pode escolher **bloquear o IP de fato** (ban duro, por conta e risco do CGNAT). Os bans de lobby nunca bloqueiam por IP sozinho.
- **Taxas e consumo:**
  - A camada 720p30 fica limitada a ~2 Mbps (≈0,9 GB/h por espectador), e não 2,5.
  - Em grade com 2 ou mais tiles visíveis, todas recebem 360p. Só a tela cheia ou a tile em foco recebe 720p.
  - O painel admin mostra a **projeção** do consumo até o fim do mês, além do total atual.

### Respondidas pelo usuário
1. **Assistir:** sempre pelo navegador, em todos os SOs. O app é só o controlador da transmissão, pareado com o navegador (seção 5.2.1).
2. **Assinatura de código:** nenhuma, nem no macOS nem no Windows, por enquanto.
3. **Linux do usuário:** X11 + PulseAudio, sem servidor PipeWire.

## 11. Ordem de construção sugerida

1. **Protótipo descartável** (feito em 2026-12-21, resultados em `spikes/cf-sfu/README.md`: 720p30 a ~2 Mbps, latência p50 ~85 ms, troca de camada funcionando no Chrome e no Firefox; o lado Rust ficou para o plano do app): um app Rust mínimo publica a tela em 720p30 com simulcast na Cloudflare, via um backend Go mínimo, e uma página web assiste no Chrome e no Firefox. Medir latência, estabilidade e troca de camada.
2. Backend: lobbies, identidade, WS, presença e moderação, com o Postgres.
3. Site: lobby, assistir e moderação.
4. Pareamento app ↔ navegador, e transmitir no **Windows**.
5. Transmitir no **Linux** (X11 + PulseAudio, a máquina do usuário) e no **macOS**. Depois, Linux/Wayland.
6. Trava de orçamento, corte por ociosidade e miniaturas.
7. Painel admin.
8. Distribuição: CI, instaladores, auto-update e deploy.

## 12. Fica a cargo do builder
- Estrutura de pastas e módulos dentro do monorepo.
- Formato exato das mensagens e dos endpoints.
- Layout e visual da interface, seguindo o esboço da seção 5.4.
- Detalhes de reconexão e retry do WebSocket e do WebRTC.
- Escolha final entre `DesktopCapturer` do libwebrtc e os crates por SO, depois de testar.
- Esquema exato das tabelas e índices.
