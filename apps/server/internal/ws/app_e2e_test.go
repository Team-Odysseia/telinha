package ws_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/google/uuid"
	"github.com/jonboulle/clockwork"

	"github.com/Team-Odysseia/telinha/apps/server/internal/apps"
	"github.com/Team-Odysseia/telinha/apps/server/internal/config"
	"github.com/Team-Odysseia/telinha/apps/server/internal/httpapi"
	"github.com/Team-Odysseia/telinha/apps/server/internal/identity"
	"github.com/Team-Odysseia/telinha/apps/server/internal/lobby"
	"github.com/Team-Odysseia/telinha/apps/server/internal/protocol"
	"github.com/Team-Odysseia/telinha/apps/server/internal/room"
	"github.com/Team-Odysseia/telinha/apps/server/internal/testutil"
	"github.com/Team-Odysseia/telinha/apps/server/internal/ws"
)

func newAppServer(t *testing.T) *httptest.Server {
	t.Helper()
	pool := testutil.NewPool(t)
	cfg := config.Config{DefaultMaxMembers: 15, LobbyCreateLimit: 100, LobbyEmptyGrace: 200 * time.Millisecond}
	lobbies := lobby.NewPgStore(pool)
	ids := identity.NewStore(pool)
	clock := clockwork.NewRealClock()
	pairing := apps.NewPairing(clock)
	creds := apps.NewPgStore(pool)
	hub := apps.NewHub(creds, pairing)
	mgr := room.NewManager(lobbies, clock, room.Options{
		EmptyGrace: cfg.LobbyEmptyGrace, PasswordAttempts: 5, PasswordWindow: 5 * time.Minute,
		Media: slowMedia{}, ReadyTimeout: 5 * time.Second, Apps: hub,
	})
	hub.SetRooms(mgr)
	opts := ws.Options{JoinTimeout: time.Second}
	srv := httptest.NewServer(httpapi.NewRouter(httpapi.Deps{
		Identity: ids, Lobbies: lobbies, Rooms: mgr, Config: cfg,
		WS:    ws.Handler(mgr, ids, cfg, opts),
		Apps:  &httpapi.AppDeps{Pairing: pairing, Creds: creds},
		AppWS: ws.AppHandler(hub, opts),
	}))
	t.Cleanup(func() { srv.Close(); mgr.Shutdown(); hub.Close() })
	return srv
}

func dialApp(t *testing.T, srv *httptest.Server) *websocket.Conn {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(srv.URL, "http")+"/ws/app", nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.CloseNow() })
	return c
}

// pairApp: o navegador pede o código e o app o troca por uma credencial.
func pairApp(t *testing.T, srv *httptest.Server, browser *websocket.Conn) string {
	t.Helper()
	send(t, browser, protocol.TypeCreatePairingCode, struct{}{})
	var pc protocol.PairingCode
	readUntil(t, browser, protocol.TypePairingCode, &pc)
	b, _ := json.Marshal(map[string]string{"code": pc.Code})
	res, err := http.Post(srv.URL+"/api/app/pair", "application/json", bytes.NewReader(b))
	if err != nil || res.StatusCode != 201 {
		t.Fatalf("parear: %v %v", res, err)
	}
	defer res.Body.Close()
	var out struct{ Token string }
	_ = json.NewDecoder(res.Body).Decode(&out)
	return out.Token
}

func helloApp(t *testing.T, srv *httptest.Server, tok string) (*websocket.Conn, protocol.AppState) {
	t.Helper()
	app := dialApp(t, srv)
	send(t, app, protocol.TypeAppHello, protocol.AppHello{Token: tok})
	var st protocol.AppState
	readUntil(t, app, protocol.TypeAppState, &st)
	return app, st
}

func TestAppHelloAndState(t *testing.T) {
	srv := newAppServer(t)
	code, ownerTok := createLobby(t, srv, "")
	a, _ := join(t, srv, code, ownerTok, "ana", nil)
	tok := pairApp(t, srv, a)
	_, st := helloApp(t, srv, tok)
	if !st.Paired || st.Lobby == nil || st.Lobby.Code != code || st.Lobby.Nickname != "ana" || !st.Lobby.CanShare {
		t.Fatalf("app_state = %+v %+v", st, st.Lobby)
	}
	var as protocol.AppStatus
	readUntil(t, a, protocol.TypeAppStatus, &as)
	if !as.Online {
		t.Fatal("o navegador deveria ver o app online")
	}
}

func TestAppHelloVersionReachesBrowser(t *testing.T) {
	srv := newAppServer(t)
	code, ownerTok := createLobby(t, srv, "")
	a, _ := join(t, srv, code, ownerTok, "ana", nil)
	tok := pairApp(t, srv, a)
	app := dialApp(t, srv)
	send(t, app, protocol.TypeAppHello, protocol.AppHello{Token: tok, Version: "0.1.7", Protocol: protocol.ProtocolVersion})
	readUntil(t, app, protocol.TypeAppState, nil)
	var as protocol.AppStatus
	readUntil(t, a, protocol.TypeAppStatus, &as)
	for !as.Online {
		readUntil(t, a, protocol.TypeAppStatus, &as)
	}
	if as.Version != "0.1.7" || as.Protocol != protocol.ProtocolVersion {
		t.Fatalf("app_status = %+v", as)
	}
	// Outra aba do mesmo navegador também fica sabendo, ao entrar.
	a2, _ := join(t, srv, code, ownerTok, "ana", nil)
	readUntil(t, a2, protocol.TypeAppStatus, &as)
	if !as.Online || as.Version != "0.1.7" {
		t.Fatalf("app_status ao entrar = %+v", as)
	}
}

// A prévia (até ~48 KB) passa pelo limite de leitura do WebSocket e chega à sala.
func TestAppPreviewReachesRoom(t *testing.T) {
	srv := newAppServer(t)
	code, ownerTok := createLobby(t, srv, "")
	a, _ := join(t, srv, code, ownerTok, "ana", nil)
	b, _ := join(t, srv, code, token(), "bia", nil)
	app, _ := helloApp(t, srv, pairApp(t, srv, a))
	a.SetReadLimit(1 << 20) // o padrão do cliente de teste é 32 KB
	b.SetReadLimit(1 << 20)
	send(t, app, protocol.TypeStreamStart, protocol.StreamStart{Offer: "O", VideoMid: "0", LowOnDemand: true})
	readUntil(t, app, protocol.TypeStreamAnswer, nil)
	send(t, app, protocol.TypeStreamReady, struct{}{})
	var si protocol.StreamInfo
	readUntil(t, b, protocol.TypeStreamStarted, &si)
	img := protocol.PreviewPrefix + strings.Repeat("A", protocol.PreviewMaxBytes-len(protocol.PreviewPrefix))
	send(t, app, protocol.TypeStreamPreviewSend, protocol.StreamPreviewSend{Image: img})
	var p protocol.StreamPreview
	readUntil(t, b, protocol.TypeStreamPreview, &p)
	if p.StreamID != si.ID || p.Image != img {
		t.Fatalf("stream_preview: id=%q tamanho=%d", p.StreamID, len(p.Image))
	}
	readUntil(t, a, protocol.TypeStreamPreview, nil) // o dono também vê
}

func TestAppBadToken(t *testing.T) {
	srv := newAppServer(t)
	app := dialApp(t, srv)
	send(t, app, protocol.TypeAppHello, protocol.AppHello{Token: "nada"})
	var e protocol.Error
	readUntil(t, app, protocol.TypeError, &e)
	if e.Code != protocol.ErrUnauthorized {
		t.Fatalf("erro = %+v", e)
	}
	if st := closeStatus(t, app); st != 4003 {
		t.Fatalf("fechamento = %d", st)
	}
}

func TestAppFollowsBrowserLobby(t *testing.T) {
	srv := newAppServer(t)
	code, ownerTok := createLobby(t, srv, "")
	a, _ := join(t, srv, code, ownerTok, "ana", nil)
	tok := pairApp(t, srv, a)
	app, _ := helloApp(t, srv, tok)
	_ = a.Close(websocket.StatusNormalClosure, "")
	var st protocol.AppState
	readUntil(t, app, protocol.TypeAppState, &st)
	if st.Lobby != nil {
		t.Fatalf("depois de sair = %+v", st.Lobby)
	}
	_, _ = join(t, srv, code, ownerTok, "ana", nil)
	readUntil(t, app, protocol.TypeAppState, &st)
	if st.Lobby == nil || st.Lobby.Code != code {
		t.Fatalf("ao voltar = %+v", st.Lobby)
	}
}

func TestAppStreamsEndToEnd(t *testing.T) {
	srv := newAppServer(t)
	code, ownerTok := createLobby(t, srv, "")
	a, _ := join(t, srv, code, ownerTok, "ana", nil)
	b, _ := join(t, srv, code, token(), "bia", nil)
	tok := pairApp(t, srv, a)
	app, _ := helloApp(t, srv, tok)

	send(t, a, protocol.TypeStreamRequest, struct{}{})
	var sr protocol.StreamRequest
	readUntil(t, app, protocol.TypeStreamRequest, &sr)
	if sr.LobbyCode != code {
		t.Fatalf("stream_request = %+v", sr)
	}
	send(t, app, protocol.TypeICERequest, struct{}{})
	readUntil(t, app, protocol.TypeICEServers, nil)
	send(t, app, protocol.TypeStreamStart, protocol.StreamStart{Offer: "O", VideoMid: "0"})
	readUntil(t, app, protocol.TypeStreamAnswer, nil)
	send(t, app, protocol.TypeStreamReady, struct{}{})
	var si protocol.StreamInfo
	readUntil(t, b, protocol.TypeStreamStarted, &si)
	var st protocol.AppState
	readUntil(t, app, protocol.TypeAppState, &st)
	for st.Lobby == nil || !st.Lobby.Streaming {
		readUntil(t, app, protocol.TypeAppState, &st)
	}
}

func TestAppDisconnectEndsStream(t *testing.T) {
	srv := newAppServer(t)
	code, ownerTok := createLobby(t, srv, "")
	a, _ := join(t, srv, code, ownerTok, "ana", nil)
	b, _ := join(t, srv, code, token(), "bia", nil)
	app, _ := helloApp(t, srv, pairApp(t, srv, a))
	send(t, app, protocol.TypeStreamStart, protocol.StreamStart{Offer: "O", VideoMid: "0"})
	readUntil(t, app, protocol.TypeStreamAnswer, nil)
	send(t, app, protocol.TypeStreamReady, struct{}{})
	readUntil(t, b, protocol.TypeStreamStarted, nil)
	_ = app.Close(websocket.StatusNormalClosure, "")
	var se protocol.StreamEnded
	readUntil(t, b, protocol.TypeStreamEnded, &se)
	var as protocol.AppStatus
	readUntil(t, a, protocol.TypeAppStatus, &as)
	for as.Online {
		readUntil(t, a, protocol.TypeAppStatus, &as)
	}
}

func TestUnpairClosesApp(t *testing.T) {
	srv := newAppServer(t)
	code, ownerTok := createLobby(t, srv, "")
	a, _ := join(t, srv, code, ownerTok, "ana", nil)
	tok := pairApp(t, srv, a)
	app, _ := helloApp(t, srv, tok)
	send(t, a, protocol.TypeUnpairApp, struct{}{})
	var st protocol.AppState
	readUntil(t, app, protocol.TypeAppState, &st)
	for st.Paired {
		readUntil(t, app, protocol.TypeAppState, &st)
	}
	if s := closeStatus(t, app); s != 4003 {
		t.Fatalf("fechamento = %d", s)
	}
	app2 := dialApp(t, srv)
	send(t, app2, protocol.TypeAppHello, protocol.AppHello{Token: tok})
	var e protocol.Error
	readUntil(t, app2, protocol.TypeError, &e)
	if e.Code != protocol.ErrUnauthorized {
		t.Fatalf("credencial antiga = %+v", e)
	}
}

type brokenStore struct{ apps.Store }

func (brokenStore) Resolve(context.Context, string) (uuid.UUID, error) {
	return uuid.Nil, errors.New("banco fora do ar")
}

// Revisão: um erro passageiro do banco não pode desparear o app.
func TestAppTransientErrorDoesNotUnpair(t *testing.T) {
	hub := apps.NewHub(brokenStore{}, apps.NewPairing(clockwork.NewRealClock()))
	defer hub.Close()
	srv := httptest.NewServer(ws.AppHandler(hub, ws.Options{JoinTimeout: time.Second}))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(srv.URL, "http"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer c.CloseNow()
	send(t, c, protocol.TypeAppHello, protocol.AppHello{Token: "qualquer"})
	var e protocol.Error
	readUntil(t, c, protocol.TypeError, &e)
	if e.Code == protocol.ErrUnauthorized {
		t.Fatalf("erro = %+v", e)
	}
	if st := closeStatus(t, c); st == 4003 {
		t.Fatal("fechou como despareado")
	}
}
