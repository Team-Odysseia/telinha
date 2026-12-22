package ws_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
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

func newServer(t *testing.T) *httptest.Server {
	t.Helper()
	return newServerWith(t, ws.Options{JoinTimeout: 100 * time.Millisecond})
}

func newServerWith(t *testing.T, opts ws.Options) *httptest.Server {
	t.Helper()
	return newServerMedia(t, opts, nil)
}

func newServerMedia(t *testing.T, opts ws.Options, media room.Media) *httptest.Server {
	t.Helper()
	pool := testutil.NewPool(t)
	cfg := config.Config{DefaultMaxMembers: 15, LobbyCreateLimit: 100, LobbyEmptyGrace: 200 * time.Millisecond}
	lobbies := lobby.NewPgStore(pool)
	ids := identity.NewStore(pool)
	mgr := room.NewManager(lobbies, clockwork.NewRealClock(), room.Options{
		EmptyGrace: cfg.LobbyEmptyGrace, PasswordAttempts: 5, PasswordWindow: 5 * time.Minute,
		Media: media,
	})
	srv := httptest.NewServer(httpapi.NewRouter(httpapi.Deps{
		Identity: ids, Lobbies: lobbies, Rooms: mgr, Config: cfg,
		WS: ws.Handler(mgr, ids, cfg, opts),
	}))
	t.Cleanup(func() { srv.Close(); mgr.Shutdown() })
	return srv
}

func token() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

// createLobby cria a sala e devolve o código e o token do dono (criador).
func createLobby(t *testing.T, srv *httptest.Server, password string) (string, string) {
	t.Helper()
	ownerTok := token()
	body := map[string]any{"name": "Sala", "nickname": "dono", "deviceToken": ownerTok}
	if password != "" {
		body["password"] = password
	}
	b, _ := json.Marshal(body)
	res, err := http.Post(srv.URL+"/api/lobbies", "application/json", bytes.NewReader(b))
	if err != nil || res.StatusCode != 201 {
		t.Fatalf("criar sala: %v %v", res, err)
	}
	defer res.Body.Close()
	var out struct{ Code string }
	_ = json.NewDecoder(res.Body).Decode(&out)
	return out.Code, ownerTok
}

func dial(t *testing.T, srv *httptest.Server) *websocket.Conn {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(srv.URL, "http")+"/ws", nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.CloseNow() })
	return c
}

func send(t *testing.T, c *websocket.Conn, typ string, payload any) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := wsjson.Write(ctx, c, protocol.Make(typ, payload)); err != nil {
		t.Fatal(err)
	}
}

func join(t *testing.T, srv *httptest.Server, code, tok, nick string, pw *string) (*websocket.Conn, protocol.RoomState) {
	t.Helper()
	c := dial(t, srv)
	send(t, c, protocol.TypeJoin, protocol.JoinRequest{LobbyCode: code, Nickname: nick, DeviceToken: tok, Password: pw})
	var st protocol.RoomState
	readUntil(t, c, protocol.TypeRoomState, &st)
	return c, st
}

// readUntil lê mensagens até achar o tipo pedido.
func readUntil(t *testing.T, c *websocket.Conn, typ string, out any) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	for {
		var env protocol.Envelope
		if err := wsjson.Read(ctx, c, &env); err != nil {
			t.Fatalf("esperando %s: %v", typ, err)
		}
		if env.Type == typ {
			if out != nil {
				_ = json.Unmarshal(env.Payload, out)
			}
			return
		}
	}
}

// closeStatus lê até a conexão fechar e devolve o código de fechamento.
func closeStatus(t *testing.T, c *websocket.Conn) websocket.StatusCode {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	for {
		var env protocol.Envelope
		err := wsjson.Read(ctx, c, &env)
		if err != nil {
			var ce websocket.CloseError
			if errors.As(err, &ce) {
				return ce.Code
			}
			t.Fatalf("erro que não é fechamento: %v", err)
		}
	}
}

func TestE2EJoinAndPresence(t *testing.T) {
	srv := newServer(t)
	code, ownerTok := createLobby(t, srv, "")
	a, st := join(t, srv, code, ownerTok, "ana", nil)
	if len(st.Members) != 1 || st.Lobby.Code != code {
		t.Fatalf("room_state = %+v", st)
	}
	b, stB := join(t, srv, code, token(), "bia", nil)
	var m protocol.Member
	readUntil(t, a, protocol.TypeMemberJoined, &m)
	if m.Nickname != "bia" || m.ID != stB.You {
		t.Fatalf("member_joined = %+v", m)
	}
	_ = b.Close(websocket.StatusNormalClosure, "tchau")
	var left protocol.MemberLeft
	readUntil(t, a, protocol.TypeMemberLeft, &left)
	if left.MemberID != stB.You || left.Reason != protocol.ReasonLeft {
		t.Fatalf("member_left = %+v", left)
	}
}

func TestE2EJoinTimeout(t *testing.T) {
	srv := newServer(t)
	c := dial(t, srv)
	if code := closeStatus(t, c); code != 4000 {
		t.Fatalf("status = %d, want 4000", code)
	}
}

func TestE2EBadToken(t *testing.T) {
	srv := newServer(t)
	code, _ := createLobby(t, srv, "")
	c := dial(t, srv)
	send(t, c, protocol.TypeJoin, protocol.JoinRequest{LobbyCode: code, Nickname: "x", DeviceToken: "curto"})
	var e protocol.Error
	readUntil(t, c, protocol.TypeError, &e)
	if e.Code != protocol.ErrInvalidRequest {
		t.Fatalf("erro = %+v", e)
	}
	if st := closeStatus(t, c); st != 4001 {
		t.Fatalf("status = %d", st)
	}
}

func TestE2EWrongPasswordClosesWith4001(t *testing.T) {
	srv := newServer(t)
	code, _ := createLobby(t, srv, "segredo")
	c := dial(t, srv)
	pw := "errada"
	send(t, c, protocol.TypeJoin, protocol.JoinRequest{LobbyCode: code, Nickname: "x", DeviceToken: token(), Password: &pw})
	var e protocol.Error
	readUntil(t, c, protocol.TypeError, &e)
	if e.Code != protocol.ErrWrongPassword {
		t.Fatalf("erro = %+v", e)
	}
	if st := closeStatus(t, c); st != 4001 {
		t.Fatalf("status = %d", st)
	}
}

func TestE2EKickClosesTarget(t *testing.T) {
	srv := newServer(t)
	code, ownerTok := createLobby(t, srv, "")
	owner, _ := join(t, srv, code, ownerTok, "dono", nil)
	tgt, stT := join(t, srv, code, token(), "alvo", nil)
	send(t, owner, protocol.TypeKick, protocol.TargetRequest{MemberID: stT.You})
	var rm protocol.Removed
	readUntil(t, tgt, protocol.TypeRemoved, &rm)
	if rm.Reason != protocol.ReasonKicked {
		t.Fatalf("removed = %+v", rm)
	}
	if st := closeStatus(t, tgt); st != 4002 {
		t.Fatalf("status = %d", st)
	}
}

func TestE2ELobbyGoneAfterGrace(t *testing.T) {
	srv := newServer(t)
	code, ownerTok := createLobby(t, srv, "")
	a, _ := join(t, srv, code, ownerTok, "ana", nil)
	_ = a.Close(websocket.StatusNormalClosure, "")
	time.Sleep(400 * time.Millisecond)
	res, err := http.Get(srv.URL + "/api/lobbies/" + code)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 404 {
		t.Fatalf("status = %d, want 404", res.StatusCode)
	}
}

func TestE2ESilentClientIsDroppedByPing(t *testing.T) {
	srv := newServerWith(t, ws.Options{JoinTimeout: time.Second, PingInterval: 50 * time.Millisecond, PingTimeout: 100 * time.Millisecond})
	code, ownerTok := createLobby(t, srv, "")
	a, _ := join(t, srv, code, ownerTok, "ana", nil)

	// A continua lendo (e respondendo aos pings) em segundo plano.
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

	// B entra e para de ler: não responde aos pings, como um notebook que dormiu.
	_, stB := join(t, srv, code, token(), "bia", nil)

	deadline := time.After(3 * time.Second)
	for {
		select {
		case env, ok := <-msgs:
			if !ok {
				t.Fatal("A foi desconectado, mas deveria continuar")
			}
			if env.Type == protocol.TypeMemberLeft {
				var left protocol.MemberLeft
				_ = json.Unmarshal(env.Payload, &left)
				if left.MemberID == stB.You {
					return
				}
			}
		case <-deadline:
			t.Fatal("B silencioso não foi derrubado pelo ping")
		}
	}
}
