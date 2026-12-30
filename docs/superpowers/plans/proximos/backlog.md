# Backlog: pendências menores registradas nas revisões

Nenhuma bloqueia o uso. Entram quando tocar no código vizinho ou numa rodada de polimento.

## Backend
- Operações de banco sob `r.mu` sem timeout (moderação, `setOwnerLocked`); falha do `SetOwner` é ignorada.
- `SoftDelete` falho no `expire` ressuscita a sala no próximo Join; `DeleteRoom` esquece a sala antes do SoftDelete.
- Nicknames com caracteres invisíveis/bidi passam; sufixo " (n)" pode passar de 24 caracteres.
- Desconexão normal segura a goroutine do handler por 5 s.
- Dono anterior mantém as marcações de suspeito depois de transferir.
- Sala pode ficar sem dono presente (dono sai por último e outros entram em < 60 s; dono gravado não volta após restart).
- Credenciais TURN compartilhadas por 6 h, sem revogação para expulsos/banidos nem renovação no cliente.
- `Subscribe` parcialmente falho deixa track aberta; `CloseTracks` não é repetido em falha.
- `stream_ready` não carrega o id da tentativa; `watch_offer` sem nonce.
- ~~Limite de leitura de 16 KiB no WebSocket~~: subiu para 64 KiB na rodada de 2026-12-29 (prévia).
- Orçamento: consumo dos últimos segundos perdido ao encerrar assinatura/servidor; transmissão pode ficar pronta logo após a trava; trava no boot só no primeiro tick; motivo do ban medido em bytes.
- Validar `BUDGET_LOCK_GB` ≤ `BUDGET_FREE_GB` no boot.

## Site
- `SetPasswordRequest` sem o campo remove a senha (fácil de errar no TS).
- Toast "Agora você é o dono" para quem criou a sala; erros depois de entrar são descartados; diálogo de configurações confirma antes do servidor e não fecha ao perder o cargo.
- Menu de contexto: sem limite na tela, não fecha se o alvo sai, sem teclado, sem long-press no iOS.
- `wsUrl` relativo com `VITE_API_URL` vazio; `getLobby` sem timeout.
- Acessibilidade: live region dos toasts, `aria-invalid`/`aria-describedby`, foco após fechar o menu.
- Ações durante "Reconectando…" são perdidas sem aviso.
- Aviso duplicado para quem transmite; `getStats` sem try/catch; sem fallback de autoplay ("clique para tocar").
- Relatório de consumo não conta cabeçalhos RTP.
- Painel admin: polling pode vazar se desmontar durante o carregamento; testes não desmontam os wrappers.

## App
- Ver a lista de minors em `01-fechar-plano-4.md`.
- Tirar o instalador NSIS da release (e a chave `windows-x86_64` do `latest.json`) quando todos os amigos
  tiverem passado da 0.1.1 para o exe portátil.
- Monitor de qualidade do site: com quem transmite e assiste na mesma máquina lenta, congelamentos reais
  levam o espectador ao 360p por 60 s (e mantêm o 360p ligado). Rever o critério se acontecer entre máquinas diferentes.

## Teste instável
- `salas.spec.ts › cria sala e outra pessoa entra pelo link` falhou 1 vez no Firefox sob a carga do E2E de mídia (rodada seguinte 28/28).

## Ideias registradas (2026-12-29)
- **Sessão sincronizada** para serviços com DRM (Netflix, Crunchyroll, Prime): cada pessoa assiste na própria
  conta e o Telinha sincroniza play/pause/posição (extensão de navegador por serviço). Capturar a tela desses
  serviços não é possível: o DRM bloqueia de propósito e não vamos contornar.
- **Embed por sala**: o card do link mostra o nome da sala (exige uma Function na Cloudflare Pages; hoje o
  card é o mesmo para todo link).
- **Troca de modo ao vivo e ligação "janela fechada" sem teste automático** (precisam de PeerConnection real);
  cobertos pelo roteiro de `docs/testar.md` §7.

- **H.264 por hardware no Mac**: testado em 2026-12-29 (VideoToolbox, Intel) e descartado — congelava a cada
  poucos segundos (1–5 fps, sem perda de pacotes) com simulcast; VP8 por software ficou estável (encode ~4,5 ms).

## Fora por enquanto (revisão de 2026-12-28)
- **Linux** (X11 + PulseAudio e Wayland): abordagem registrada no histórico do git (`proximos/04-linux.md`, removido
  no commit da revisão). Áudio: `libpulse-binding` por `sink-input`; vídeo: `DesktopCapturer` no X11.
- **Miniaturas das transmissões**: com uma transmissão por sala, deixam de fazer sentido.
- **Build e release do Mac no CI** e Apple Silicon (o Mac é só para o usuário, com build local).
