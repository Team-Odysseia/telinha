# 06 — Miniaturas das transmissões

**Spec:** §5.4 (prévia pequena e barata, como no Discord) e §8 (`POST /lobbies/{code}/streams/{id}/thumbnail`).

## Abordagem

- O **app** gera uma miniatura JPEG pequena (ex.: 320×180, qualidade 60) a cada ~10 s a partir do quadro
  capturado e envia por HTTP (`POST /api/lobbies/{code}/streams/{id}/thumbnail`, autenticado pela credencial
  do app, limite de tamanho ~50 KB e de frequência).
- O backend guarda só a última em memória por transmissão e avisa a sala (`stream_thumbnail {streamId, version}`);
  o site busca `GET …/thumbnail?v=N` (cache curto).
- Não passa pela Cloudflare: não gasta a cota de egress do SFU (só a banda do Railway, ~3 KB/s por sala).
- "Quem só vê a miniatura não conta como espectador" (já é assim: só `watch` conta).

## Tarefas

- [ ] Backend: endpoint, armazenamento em memória, mensagem, limites; testes.
- [ ] App: gerar JPEG (crate `image` ou `turbojpeg`), enviar a cada 10 s enquanto ao vivo.
- [ ] Site: mostrar a miniatura no card de quem transmite e na lista de membros (hover).
