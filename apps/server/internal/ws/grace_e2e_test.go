package ws_test

import (
	"context"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/jonboulle/clockwork"

	"github.com/Team-Odysseia/telinha/apps/server/internal/config"
	"github.com/Team-Odysseia/telinha/apps/server/internal/httpapi"
	"github.com/Team-Odysseia/telinha/apps/server/internal/identity"
	"github.com/Team-Odysseia/telinha/apps/server/internal/lobby"
	"github.com/Team-Odysseia/telinha/apps/server/internal/protocol"
	"github.com/Team-Odysseia/telinha/apps/server/internal/room"
	"github.com/Team-Odysseia/telinha/apps/server/internal/testutil"
	"github.com/Team-Odysseia/telinha/apps/server/internal/ws"
)

func newServerGrace(t *testing.T, grace time.Duration) *httptest.Server {
	t.Helper()
	pool := testutil.NewPool(t)
	cfg := config.Config{DefaultMaxMembers: 15, LobbyCreateLimit: 100, LobbyEmptyGrace: 2 * time.Second, MemberGrace: grace}
	lobbies := lobby.NewPgStore(pool)
	ids := identity.NewStore(pool)
	mgr := room.NewManager(lobbies, clockwork.NewRealClock(), room.Options{
		EmptyGrace: cfg.LobbyEmptyGrace, MemberGrace: cfg.MemberGrace, PasswordAttempts: 5, PasswordWindow: 5 * time.Minute,
	})
	srv := httptest.NewServer(httpapi.NewRouter(httpapi.Deps{
		Identity: ids, Lobbies: lobbies, Rooms: mgr, Config: cfg,
		WS: ws.Handler(mgr, ids, cfg, ws.Options{JoinTimeout: time.Second}),
	}))
	t.Cleanup(func() { srv.Close(); mgr.Shutdown() })
	return srv
}

// pump lê as mensagens de c em segundo plano.
func pump(c *websocket.Conn) <-chan protocol.Envelope {
	out := make(chan protocol.Envelope, 64)
	go func() {
		defer close(out)
		for {
			var env protocol.Envelope
			if err := wsjson.Read(context.Background(), c, &env); err != nil {
				return
			}
			out <- env
		}
	}()
	return out
}

// next espera a próxima mensagem de um dos tipos, ou nenhuma em `wait` ("" se nada chegou).
func next(msgs <-chan protocol.Envelope, wait time.Duration, types ...string) string {
	deadline := time.After(wait)
	for {
		select {
		case env, ok := <-msgs:
			if !ok {
				return "closed"
			}
			for _, typ := range types {
				if env.Type == typ {
					return typ
				}
			}
		case <-deadline:
			return ""
		}
	}
}

func TestE2ERefreshKeepsMemberLeaveIsImmediate(t *testing.T) {
	srv := newServerGrace(t, 600*time.Millisecond)
	code, ownerTok := createLobby(t, srv, "")
	a, _ := join(t, srv, code, ownerTok, "ana", nil)
	msgs := pump(a)
	tokB := token()
	b, _ := join(t, srv, code, tokB, "bia", nil)
	if got := next(msgs, time.Second, protocol.TypeMemberJoined); got != protocol.TypeMemberJoined {
		t.Fatalf("esperava member_joined, veio %q", got)
	}

	// Refresh: a página fecha com "going away" e volta logo.
	_ = b.Close(websocket.StatusGoingAway, "")
	if got := next(msgs, 300*time.Millisecond, protocol.TypeMemberLeft); got != "" {
		t.Fatalf("refresh não deveria tirar da sala, veio %q", got)
	}
	b2, _ := join(t, srv, code, tokB, "bia", nil)
	if got := next(msgs, time.Second, protocol.TypeMemberJoined, protocol.TypeMemberUpdated, protocol.TypeMemberLeft); got != protocol.TypeMemberUpdated {
		t.Fatalf("a volta deveria ser member_updated, veio %q", got)
	}
	// O prazo da queda antiga não tira quem voltou.
	if got := next(msgs, time.Second, protocol.TypeMemberLeft); got != "" {
		t.Fatalf("quem voltou não deveria sair, veio %q", got)
	}

	// Saída de propósito (o site fecha com 1000): sai na hora.
	_ = b2.Close(websocket.StatusNormalClosure, "tchau")
	if got := next(msgs, 300*time.Millisecond, protocol.TypeMemberLeft); got != protocol.TypeMemberLeft {
		t.Fatalf("sair deveria ser imediato, veio %q", got)
	}
}
