package ws

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"golang.org/x/time/rate"

	"github.com/Team-Odysseia/telinha/apps/server/internal/apps"
	"github.com/Team-Odysseia/telinha/apps/server/internal/protocol"
	"github.com/Team-Odysseia/telinha/apps/server/internal/room"
)

const statusUnauthorized websocket.StatusCode = 4003

// AppHandler atende GET /ws/app: a conexão do app desktop pareado.
func AppHandler(hub *apps.Hub, opts Options) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// O app não é um navegador: sem Origin, o Accept não restringe.
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		c.SetReadLimit(readLimit)
		ctx := r.Context()
		cn := newConn(c)
		defer cn.wait(writeTimeout)

		timer := time.AfterFunc(opts.JoinTimeout, func() { cn.closeWith(statusJoinTimeout, "hello_timeout") })
		var env protocol.Envelope
		err = wsjson.Read(ctx, c, &env)
		if !timer.Stop() || err != nil {
			return
		}
		var hello protocol.AppHello
		if env.Type != protocol.TypeAppHello || json.Unmarshal(env.Payload, &hello) != nil {
			cn.Send(protocol.Make(protocol.TypeError, protocol.NewError(protocol.ErrInvalidRequest, "A primeira mensagem precisa ser app_hello.")))
			cn.closeWith(statusJoinFailed, protocol.ErrInvalidRequest)
			return
		}
		id, err := hub.Resolve(ctx, hello.Token)
		if err != nil && !errors.Is(err, apps.ErrUnknownToken) {
			// Falha passageira (banco): o app tenta de novo sem perder o pareamento.
			slog.Error("resolvendo credencial do app", "err", err)
			cn.Send(protocol.Make(protocol.TypeError, protocol.NewError(protocol.ErrInternal, "Erro no servidor, tentando de novo.")))
			cn.closeWith(websocket.StatusTryAgainLater, protocol.ErrInternal)
			return
		}
		if err != nil {
			cn.Send(protocol.Make(protocol.TypeError, protocol.NewError(protocol.ErrUnauthorized, "Este app não está pareado. Pareie de novo pelo site.")))
			cn.closeWith(statusUnauthorized, protocol.ErrUnauthorized)
			return
		}
		hub.Attach(id, cn, apps.Info{Version: hello.Version, Protocol: hello.Protocol})
		defer hub.Detach(id, cn)

		if opts.PingInterval > 0 {
			pingCtx, stopPing := context.WithCancel(ctx)
			defer stopPing()
			go keepalive(pingCtx, c, cn, opts)
		}

		// Mensagens que falam com a Cloudflare vão para a fila; as rápidas
		// (prévia) e as desconhecidas são tratadas aqui mesmo.
		mediaQ := make(chan protocol.Envelope, mediaQueueSize)
		defer close(mediaQ)
		go func() {
			for env := range mediaQ {
				if perr := hub.Media(context.WithoutCancel(ctx), id, cn, env); perr != nil {
					cn.Send(protocol.Make(protocol.TypeError, perr))
				}
			}
		}()

		limiter := rate.NewLimiter(20, 40)
		for {
			var env protocol.Envelope
			if err := wsjson.Read(ctx, c, &env); err != nil {
				return
			}
			if !limiter.Allow() {
				cn.Send(protocol.Make(protocol.TypeError, protocol.NewError(protocol.ErrRateLimited, "Mensagens demais, vá com calma.")))
				continue
			}
			if !room.IsMediaType(env.Type) {
				if perr := hub.Media(context.WithoutCancel(ctx), id, cn, env); perr != nil {
					cn.Send(protocol.Make(protocol.TypeError, perr))
				}
				continue
			}
			select {
			case mediaQ <- env:
			default:
				cn.Send(protocol.Make(protocol.TypeError, protocol.NewError(protocol.ErrRateLimited, "Mensagens demais, vá com calma.")))
			}
		}
	})
}
