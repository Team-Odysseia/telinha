package ws_test

import (
	"context"
	"testing"
	"time"

	"github.com/coder/websocket/wsjson"

	"github.com/Team-Odysseia/telinha/apps/server/internal/cloudflare"
	"github.com/Team-Odysseia/telinha/apps/server/internal/protocol"
	"github.com/Team-Odysseia/telinha/apps/server/internal/ws"
)

// slowMedia demora em toda chamada, como uma Cloudflare lenta.
type slowMedia struct{ delay time.Duration }

func (m slowMedia) wait()                                      { time.Sleep(m.delay) }
func (m slowMedia) NewSession(context.Context) (string, error) { m.wait(); return "S", nil }
func (m slowMedia) Publish(context.Context, string, string, []cloudflare.LocalTrack) (string, error) {
	m.wait()
	return "A", nil
}
func (m slowMedia) Subscribe(context.Context, string, []cloudflare.RemoteTrack) (cloudflare.Subscription, error) {
	m.wait()
	return cloudflare.Subscription{}, nil
}
func (m slowMedia) Renegotiate(context.Context, string, string) error      { m.wait(); return nil }
func (m slowMedia) SetLayer(context.Context, string, string, string) error { m.wait(); return nil }
func (m slowMedia) CloseTracks(context.Context, string, []string) error    { m.wait(); return nil }
func (m slowMedia) ICEServers(context.Context) ([]cloudflare.ICEServer, error) {
	m.wait()
	return []cloudflare.ICEServer{{URLs: []string{"stun:x"}}}, nil
}

// Uma chamada lenta à Cloudflare não pode travar a leitura da conexão: o
// keepalive precisa continuar recebendo os pongs.
func TestE2ESlowMediaDoesNotDropConnection(t *testing.T) {
	srv := newServerMedia(t, ws.Options{JoinTimeout: time.Second, PingInterval: 50 * time.Millisecond, PingTimeout: 100 * time.Millisecond},
		slowMedia{delay: 500 * time.Millisecond})
	code, ownerTok := createLobby(t, srv, "")
	a, _ := join(t, srv, code, ownerTok, "ana", nil)

	msgs := make(chan protocol.Envelope, 32)
	go func() {
		for {
			var env protocol.Envelope
			if err := wsjson.Read(context.Background(), a, &env); err != nil {
				close(msgs)
				return
			}
			msgs <- env
		}
	}()
	send(t, a, protocol.TypeICERequest, struct{}{})

	deadline := time.After(3 * time.Second)
	for {
		select {
		case env, ok := <-msgs:
			if !ok {
				t.Fatal("a conexão caiu durante a chamada lenta")
			}
			if env.Type == protocol.TypeICEServers {
				return
			}
		case <-deadline:
			t.Fatal("ice_servers não chegou")
		}
	}
}
