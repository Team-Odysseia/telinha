# Spike descartável: Cloudflare Realtime SFU

Valida, sem o app nativo: publicar 720p30 com simulcast na Cloudflare, assistir
no Chrome e no Firefox, trocar de camada e medir latência.

    go run main.go          # http://localhost:8099 (lê apps/server/.env)
    node run.mjs            # roda publicador + espectadores via Playwright

Código de protótipo: não é produção, não tem testes.

## Resultados (2026-12-21, Mac Intel, headless Chromium e Firefox do Playwright)

Publicador no Chromium (canvas 1280×720 com bastante movimento, 30 fps),
simulcast `a` = 720p (máx. 2 Mbps) e `b` = 360p (máx. 0,6 Mbps). Espectadores
no Chromium e no Firefox, cada um numa sessão própria do SFU.

| Medida | VP8 | H.264 |
|---|---|---|
| Camada `a` recebida | 1280×720, ~2,0 Mbps, 25–31 fps | 1280×720, ~2,0 Mbps, 17 fps* |
| Camada `b` recebida | 640×360, ~0,5 Mbps, 30 fps | — |
| Latência ponta a ponta p50 / p95 | 78–89 ms / 108–129 ms | 88–94 ms / 130–141 ms |
| Primeiro quadro após assinar | 270–350 ms | 340–400 ms |
| Congelamentos / quadros perdidos | 0 / 0 | 0 / 0 |
| Troca de camada (`tracks/update`) | funciona nos dois sentidos, nos dois navegadores, em < 8 s | — |

\* O fps do H.264 é limitado pelo encoder de software do Chromium no Mac Intel
(o publicador mostrou 17 fps já na saída), não pela Cloudflare. O app usa o
encoder de hardware.

Achados que mudam o design:

1. **`priorityOrdering: "asciibetical"` prende o espectador em 360p.** O SFU começa
   na camada baixa e não sobe sozinho (30+ s em 2 Mbps sem subir). Com `"none"`,
   o espectador recebe a camada pedida. O Telinha usa `"none"` e decide a camada
   no cliente (tamanho do tile + perda de pacotes), trocando via `tracks/update`.
2. **Firefox avisa com 5+ servidores ICE** ("slows down discovery"). A lista do
   TURN da Cloudflare vem com 6 URLs: o backend corta para STUN + TURN UDP 3478
   + TURNS TCP 443.
3. **`sessions/new` não aceita corpo JSON vazio** (`{}` → 400); manda sem corpo.
4. **Firefox decodifica H.264 e VP8** sem plugin extra nessa versão.

Ainda não validado: publicar a partir do Rust (`libwebrtc`) com encoder de
hardware. Fica para o início do plano do app desktop.
