// Package ws expõe as salas por WebSocket.
package ws

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/url"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"golang.org/x/time/rate"

	"github.com/Team-Odysseia/telinha/apps/server/internal/config"
	"github.com/Team-Odysseia/telinha/apps/server/internal/httpapi"
	"github.com/Team-Odysseia/telinha/apps/server/internal/identity"
	"github.com/Team-Odysseia/telinha/apps/server/internal/lobby"
	"github.com/Team-Odysseia/telinha/apps/server/internal/protocol"
	"github.com/Team-Odysseia/telinha/apps/server/internal/room"
)

const mediaQueueSize = 16

// Options ajusta o WebSocket.
type Options struct {
	JoinTimeout time.Duration
	// PingInterval > 0 liga o keepalive: quem não responder ao ping em
	// PingTimeout é desconectado (e sai da sala).
	PingInterval time.Duration
	PingTimeout  time.Duration
}

// readLimit cabe a prévia da transmissão (até protocol.PreviewMaxBytes) com folga.
const readLimit = 64 * 1024

// originPatterns converte origens completas (http://localhost:5173) nos padrões
// de host que o websocket.Accept espera.
func originPatterns(origins []string) []string {
	var out []string
	for _, o := range origins {
		if u, err := url.Parse(o); err == nil && u.Host != "" {
			out = append(out, u.Host)
		}
	}
	return out
}

// Handler atende GET /ws.
func Handler(mgr *room.Manager, ids *identity.Store, cfg config.Config, opts Options) http.Handler {
	patterns := originPatterns(cfg.AllowedOrigins)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ip := httpapi.ClientIP(r, cfg.ClientIPHeader)
		c, err := websocket.Accept(w, r, &websocket.AcceptOptions{OriginPatterns: patterns})
		if err != nil {
			return
		}
		c.SetReadLimit(readLimit)
		ctx := r.Context()
		cn := newConn(c)
		defer cn.wait(writeTimeout)

		fail := func(code, msg string) {
			cn.Send(protocol.Make(protocol.TypeError, protocol.NewError(code, msg)))
			cn.closeWith(statusJoinFailed, code)
		}

		// A primeira mensagem precisa ser join dentro do prazo.
		timer := time.AfterFunc(opts.JoinTimeout, func() { cn.closeWith(statusJoinTimeout, "join_timeout") })
		var env protocol.Envelope
		err = wsjson.Read(ctx, c, &env)
		if !timer.Stop() || err != nil {
			return
		}
		var req protocol.JoinRequest
		if env.Type != protocol.TypeJoin || json.Unmarshal(env.Payload, &req) != nil {
			fail(protocol.ErrInvalidRequest, "A primeira mensagem precisa ser join.")
			return
		}
		raw, err := identity.ParseToken(req.DeviceToken)
		if err != nil {
			fail(protocol.ErrInvalidRequest, "Token de dispositivo inválido.")
			return
		}
		nick, err := lobby.NormalizeNickname(req.Nickname)
		if err != nil {
			fail(protocol.ErrInvalidRequest, "Nickname inválido (1 a 24 caracteres).")
			return
		}
		devID, err := ids.Upsert(ctx, identity.HashToken(raw), nick, ip)
		if err != nil {
			slog.Error("upsert de dispositivo", "err", err)
			fail(protocol.ErrInternal, "Erro interno, tente de novo.")
			return
		}

		sess, perr := mgr.Join(ctx, room.JoinParams{
			LobbyCode: req.LobbyCode, Nickname: nick, DeviceID: devID, IP: ip, Password: req.Password, Conn: cn,
		})
		if perr != nil {
			fail(perr.Code, perr.Message)
			return
		}
		// Saída de propósito (o site fecha com 1000) tira da sala na hora; qualquer
		// outra queda (refresh, aba fechada, rede) deixa o membro na tolerância.
		purposeful := false
		defer func() {
			if purposeful {
				sess.Leave()
			} else {
				sess.Disconnect()
			}
		}()

		if opts.PingInterval > 0 {
			pingCtx, stopPing := context.WithCancel(ctx)
			defer stopPing()
			go keepalive(pingCtx, c, cn, opts)
		}

		// Mensagens de mídia esperam a Cloudflare (até ~20 s); vão para uma fila
		// própria, em ordem, para o laço continuar lendo (e respondendo aos pings).
		mediaQ := make(chan protocol.Envelope, mediaQueueSize)
		defer close(mediaQ)
		go func() {
			for env := range mediaQ {
				if perr := sess.Handle(context.WithoutCancel(ctx), env); perr != nil {
					cn.Send(protocol.Make(protocol.TypeError, perr))
				}
			}
		}()

		limiter := rate.NewLimiter(20, 40)
		for {
			var env protocol.Envelope
			if err := wsjson.Read(ctx, c, &env); err != nil {
				purposeful = websocket.CloseStatus(err) == websocket.StatusNormalClosure
				return
			}
			if !limiter.Allow() {
				cn.Send(protocol.Make(protocol.TypeError, protocol.NewError(protocol.ErrRateLimited, "Mensagens demais, vá com calma.")))
				continue
			}
			if room.IsMediaType(env.Type) {
				select {
				case mediaQ <- env:
				default:
					cn.Send(protocol.Make(protocol.TypeError, protocol.NewError(protocol.ErrRateLimited, "Mensagens demais, vá com calma.")))
				}
				continue
			}
			if perr := sess.Handle(context.WithoutCancel(ctx), env); perr != nil {
				cn.Send(protocol.Make(protocol.TypeError, perr))
			}
		}
	})
}

// keepalive pinga o cliente periodicamente e derruba a conexão se ele não
// responder: proxies (Railway, Cloudflare) escondem quedas silenciosas.
func keepalive(ctx context.Context, c *websocket.Conn, cn *conn, opts Options) {
	t := time.NewTicker(opts.PingInterval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			pctx, cancel := context.WithTimeout(ctx, opts.PingTimeout)
			err := c.Ping(pctx)
			cancel()
			if err != nil {
				if ctx.Err() == nil {
					cn.abort()
				}
				return
			}
		}
	}
}
