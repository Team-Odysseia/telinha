package ws

import (
	"context"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"github.com/Team-Odysseia/telinha/apps/server/internal/protocol"
)

const (
	outBuffer    = 64
	writeTimeout = 5 * time.Second

	statusJoinTimeout websocket.StatusCode = 4000
	statusJoinFailed  websocket.StatusCode = 4001
	statusRemoved     websocket.StatusCode = 4002
)

type outItem struct {
	env    *protocol.Envelope
	code   websocket.StatusCode
	reason string
}

// conn implementa room.Conn: as escritas passam por uma fila e uma goroutine
// escritora, então Send nunca bloqueia quem a chama.
type conn struct {
	ws   *websocket.Conn
	out  chan outItem
	done chan struct{}

	closeOnce sync.Once
	closing   chan struct{}
}

func newConn(c *websocket.Conn) *conn {
	cn := &conn{ws: c, out: make(chan outItem, outBuffer), done: make(chan struct{}), closing: make(chan struct{})}
	go cn.writer()
	return cn
}

func (c *conn) writer() {
	defer close(c.done)
	for {
		select {
		case it := <-c.out:
			if it.env == nil {
				_ = c.ws.Close(it.code, it.reason)
				return
			}
			ctx, cancel := context.WithTimeout(context.Background(), writeTimeout)
			err := wsjson.Write(ctx, c.ws, it.env)
			cancel()
			if err != nil {
				_ = c.ws.CloseNow()
				return
			}
		case <-c.closing:
			return
		}
	}
}

// Send enfileira a mensagem; com a fila cheia o cliente é lento e a conexão cai.
func (c *conn) Send(env protocol.Envelope) {
	select {
	case c.out <- outItem{env: &env}:
	default:
		c.abort()
	}
}

// Close fecha a conexão depois de enviar o que já estava na fila.
func (c *conn) Close(reason string) {
	if reason == protocol.ErrUnauthorized {
		c.closeWith(statusUnauthorized, reason) // app despareado
		return
	}
	c.closeWith(statusRemoved, reason)
}

func (c *conn) closeWith(code websocket.StatusCode, reason string) {
	select {
	case c.out <- outItem{code: code, reason: reason}:
	default:
		c.abort()
	}
}

// abort derruba a conexão imediatamente.
func (c *conn) abort() {
	c.closeOnce.Do(func() {
		close(c.closing)
		_ = c.ws.CloseNow()
	})
}

// wait espera a goroutine escritora terminar (ou o tempo esgotar).
func (c *conn) wait(d time.Duration) {
	select {
	case <-c.done:
	case <-time.After(d):
		c.abort()
	}
}
