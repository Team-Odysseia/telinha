package httpapi

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"sync"
	"testing"

	"github.com/Team-Odysseia/telinha/apps/server/internal/config"
	"github.com/Team-Odysseia/telinha/apps/server/internal/db/sqlc"
	"github.com/Team-Odysseia/telinha/apps/server/internal/identity"
	"github.com/Team-Odysseia/telinha/apps/server/internal/lobby"
	"github.com/Team-Odysseia/telinha/apps/server/internal/testutil"
	"github.com/jackc/pgx/v5/pgxpool"
)

type fakeRooms struct {
	mu      sync.Mutex
	created []lobby.Lobby
}

func (f *fakeRooms) LobbyCreated(l lobby.Lobby) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.created = append(f.created, l)
}

type apiEnv struct {
	srv   *httptest.Server
	pool  *pgxpool.Pool
	rooms *fakeRooms
}

func newAPIEnv(t *testing.T) *apiEnv {
	t.Helper()
	pool := testutil.NewPool(t)
	rooms := &fakeRooms{}
	h := NewRouter(Deps{
		Identity: identity.NewStore(pool),
		Lobbies:  lobby.NewPgStore(pool),
		Rooms:    rooms,
		Config:   config.Config{DefaultMaxMembers: 15, LobbyCreateLimit: 5, AllowedOrigins: []string{"http://localhost:5173"}},
	})
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return &apiEnv{srv: srv, pool: pool, rooms: rooms}
}

func newToken() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

func (e *apiEnv) create(t *testing.T, body map[string]any) (int, map[string]any) {
	t.Helper()
	b, _ := json.Marshal(body)
	res, err := http.Post(e.srv.URL+"/api/lobbies", "application/json", bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(res.Body).Decode(&out)
	return res.StatusCode, out
}

func (e *apiEnv) get(t *testing.T, code string) (int, map[string]any) {
	t.Helper()
	res, err := http.Get(e.srv.URL + "/api/lobbies/" + code)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(res.Body).Decode(&out)
	return res.StatusCode, out
}

func validBody() map[string]any {
	return map[string]any{"name": "Sala do Fulano", "nickname": "fulano", "deviceToken": newToken()}
}

func TestCreateLobby201(t *testing.T) {
	e := newAPIEnv(t)
	st, out := e.create(t, validBody())
	if st != http.StatusCreated {
		t.Fatalf("status %d %v", st, out)
	}
	code, _ := out["code"].(string)
	st, got := e.get(t, code)
	if st != 200 || got["name"] != "Sala do Fulano" || got["hasPassword"] != false || got["code"] != code {
		t.Fatalf("GET %d %v", st, got)
	}
}

func TestCreateLobbyWithPassword(t *testing.T) {
	e := newAPIEnv(t)
	b := validBody()
	b["password"] = "segredo"
	_, out := e.create(t, b)
	_, got := e.get(t, out["code"].(string))
	if got["hasPassword"] != true {
		t.Fatalf("hasPassword = %v", got["hasPassword"])
	}
}

func TestCreateLobbySharePolicy(t *testing.T) {
	e := newAPIEnv(t)
	b := validBody()
	b["sharePolicy"] = "permitted"
	st, out := e.create(t, b)
	if st != http.StatusCreated {
		t.Fatalf("status %d %v", st, out)
	}
	l, err := lobby.NewPgStore(e.pool).GetLiveByCode(context.Background(), out["code"].(string))
	if err != nil || l.SharePolicy != lobby.PolicyPermitted {
		t.Fatalf("sala = %+v, %v", l, err)
	}
	b = validBody()
	b["sharePolicy"] = "ninguem"
	if st, _ := e.create(t, b); st != 400 {
		t.Fatalf("modo inválido: %d", st)
	}
}

func TestCreateLobbyInvalidName400(t *testing.T) {
	e := newAPIEnv(t)
	b := validBody()
	b["name"] = "    "
	if st, out := e.create(t, b); st != 400 || out["error"] != "invalid_request" {
		t.Fatalf("got %d %v", st, out)
	}
	b = validBody()
	b["deviceToken"] = "curto"
	if st, _ := e.create(t, b); st != 400 {
		t.Fatalf("token inválido: %d", st)
	}
}

func TestCreateLobbyBannedDevice403(t *testing.T) {
	e := newAPIEnv(t)
	b := validBody()
	raw, _ := identity.ParseToken(b["deviceToken"].(string))
	id, err := identity.NewStore(e.pool).Upsert(context.Background(), identity.HashToken(raw), "x", netipZero())
	if err != nil {
		t.Fatal(err)
	}
	if err := sqlc.New(e.pool).AddGlobalBan(context.Background(), sqlc.AddGlobalBanParams{DeviceID: &id}); err != nil {
		t.Fatal(err)
	}
	if st, out := e.create(t, b); st != 403 || out["error"] != "banned" {
		t.Fatalf("got %d %v", st, out)
	}
}

func TestCreateLobbyRateLimit(t *testing.T) {
	e := newAPIEnv(t)
	for i := 1; i <= 5; i++ {
		if st, out := e.create(t, validBody()); st != 201 {
			t.Fatalf("criação %d: %d %v", i, st, out)
		}
	}
	if st, out := e.create(t, validBody()); st != 429 || out["error"] != "rate_limited" {
		t.Fatalf("6ª criação: %d %v", st, out)
	}
}

func TestGetUnknown404(t *testing.T) {
	e := newAPIEnv(t)
	if st, out := e.get(t, "NAOEXIST"); st != 404 || out["error"] != "lobby_not_found" {
		t.Fatalf("got %d %v", st, out)
	}
}

func TestCreateNotifiesRooms(t *testing.T) {
	e := newAPIEnv(t)
	_, out := e.create(t, validBody())
	e.rooms.mu.Lock()
	defer e.rooms.mu.Unlock()
	if len(e.rooms.created) != 1 || e.rooms.created[0].Code != out["code"] {
		t.Fatalf("notificações = %+v", e.rooms.created)
	}
}

func netipZero() netip.Addr { return netip.Addr{} }
