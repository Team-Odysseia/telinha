package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jonboulle/clockwork"

	"github.com/Team-Odysseia/telinha/apps/server/internal/config"
	"github.com/Team-Odysseia/telinha/apps/server/internal/lobby"
	"github.com/Team-Odysseia/telinha/apps/server/internal/room"
	"github.com/Team-Odysseia/telinha/apps/server/internal/usage"
)

type fakeAdminRooms struct {
	mu         sync.Mutex
	snaps      []room.RoomSnapshot
	deleted    []string
	ejected    []uuid.UUID
	ejectIPs   []netip.Addr
	locks      int
	capApplied int
}

func (f *fakeAdminRooms) Snapshot() []room.RoomSnapshot { return f.snaps }
func (f *fakeAdminRooms) DeleteRoom(_ context.Context, code string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if code == "NOPE0000" {
		return room.ErrRoomNotFound
	}
	f.deleted = append(f.deleted, code)
	return nil
}
func (f *fakeAdminRooms) EjectDevice(id uuid.UUID)        { f.ejected = append(f.ejected, id) }
func (f *fakeAdminRooms) EjectIP(ip netip.Addr)           { f.ejectIPs = append(f.ejectIPs, ip) }
func (f *fakeAdminRooms) LockAll()                        { f.locks++ }
func (f *fakeAdminRooms) ApplyQualityCap(context.Context) { f.capApplied++ }

type fakeAdminBudget struct {
	u            usage.Usage
	reevaluated  int
	relock       bool
	overFreeTier bool
}

func (f *fakeAdminBudget) Reevaluate(context.Context) bool { f.reevaluated++; return f.relock }

func (f *fakeAdminBudget) Snapshot() usage.Usage { return f.u }
func (f *fakeAdminBudget) SetLock(_ context.Context, locked bool) error {
	if !locked && f.overFreeTier {
		return usage.ErrOverFreeTier
	}
	f.u.Locked, f.u.Override = locked, !locked
	return nil
}

type fakeBans struct {
	bans []lobby.GlobalBan
}

func (f *fakeBans) AddGlobalBan(_ context.Context, d *uuid.UUID, ip *netip.Addr, block bool, reason string) error {
	f.bans = append(f.bans, lobby.GlobalBan{ID: uuid.New(), DeviceID: d, IP: ip, BlockIP: block, Reason: reason})
	return nil
}
func (f *fakeBans) ListGlobalBans(context.Context) ([]lobby.GlobalBan, error) { return f.bans, nil }
func (f *fakeBans) DeleteGlobalBan(_ context.Context, id uuid.UUID) error {
	for i, b := range f.bans {
		if b.ID == id {
			f.bans = append(f.bans[:i], f.bans[i+1:]...)
			return nil
		}
	}
	return lobby.ErrNotFound
}

type adminEnv struct {
	srv    *httptest.Server
	rooms  *fakeAdminRooms
	budget *fakeAdminBudget
	bans   *fakeBans
	live   *usage.Live
	saved  []usage.Settings
}

const secret = "segredo-de-teste"

func newAdminEnv(t *testing.T, sec string) *adminEnv {
	t.Helper()
	e := &adminEnv{
		rooms:  &fakeAdminRooms{},
		budget: &fakeAdminBudget{u: usage.Usage{PeriodStart: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), EgressBytes: 123_400_000_000}},
		bans:   &fakeBans{},
		live:   usage.NewLive(usage.Settings{LockGB: 900, WarnPercent: 75, QualityCap: "720p", DefaultMaxMembers: 15}),
	}
	clk := clockwork.NewFakeClockAt(time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC))
	e.srv = httptest.NewServer(NewRouter(Deps{Config: config.Config{}, Admin: &AdminDeps{
		Secret: sec, Rooms: e.rooms, Budget: e.budget, Bans: e.bans, Live: e.live, FreeGB: 1000, Clock: clk,
		SaveSettings: func(_ context.Context, s usage.Settings) error { e.saved = append(e.saved, s); return nil },
	}}))
	t.Cleanup(e.srv.Close)
	return e
}

func (e *adminEnv) do(t *testing.T, method, path, auth string, body any) (*http.Response, map[string]any) {
	t.Helper()
	var rd *bytes.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	} else {
		rd = bytes.NewReader(nil)
	}
	req, _ := http.NewRequest(method, e.srv.URL+path, rd)
	if auth != "" {
		req.Header.Set("Authorization", "Bearer "+auth)
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(res.Body).Decode(&out)
	return res, out
}

func TestAdminRequiresSecret(t *testing.T) {
	e := newAdminEnv(t, secret)
	if res, _ := e.do(t, "GET", "/api/admin/overview", "", nil); res.StatusCode != 401 {
		t.Fatalf("sem segredo = %d", res.StatusCode)
	}
	if res, _ := e.do(t, "GET", "/api/admin/overview", "errado", nil); res.StatusCode != 401 {
		t.Fatalf("segredo errado = %d", res.StatusCode)
	}
	if res, _ := e.do(t, "GET", "/api/admin/overview", secret, nil); res.StatusCode != 200 {
		t.Fatalf("segredo certo = %d", res.StatusCode)
	}
	empty := newAdminEnv(t, "")
	if res, _ := empty.do(t, "GET", "/api/admin/overview", "", nil); res.StatusCode != 404 {
		t.Fatalf("sem ADMIN_SECRET = %d", res.StatusCode)
	}
}

func TestAdminRateLimitsFailures(t *testing.T) {
	e := newAdminEnv(t, secret)
	for i := 0; i < 10; i++ {
		if res, _ := e.do(t, "GET", "/api/admin/overview", "errado", nil); res.StatusCode != 401 {
			t.Fatalf("falha %d = %d", i+1, res.StatusCode)
		}
	}
	if res, _ := e.do(t, "GET", "/api/admin/overview", "errado", nil); res.StatusCode != 429 {
		t.Fatalf("11ª falha = %d", res.StatusCode)
	}
	if res, _ := e.do(t, "GET", "/api/admin/overview", secret, nil); res.StatusCode != 429 {
		t.Fatalf("bloqueado mesmo com o segredo certo = %d", res.StatusCode)
	}
}

func TestAdminOverview(t *testing.T) {
	e := newAdminEnv(t, secret)
	dev := uuid.New()
	e.rooms.snaps = []room.RoomSnapshot{{Code: "SALA0001", Name: "Sala", Streams: 1, Members: []room.MemberSnapshot{
		{ID: dev, Nickname: "ana", IP: netip.MustParseAddr("203.0.113.1"), IsOwner: true, Streaming: true}}}}
	_, out := e.do(t, "GET", "/api/admin/overview", secret, nil)
	u := out["usage"].(map[string]any)
	if u["periodStart"] != "2026-12-01" || u["egressGB"].(float64) != 123.4 || u["freeGB"].(float64) != 1000 ||
		u["lockGB"].(float64) != 900 || u["warnPercent"].(float64) != 75 || u["locked"] != false {
		t.Fatalf("usage = %+v", u)
	}
	// 15,5 dias de 31: projeção = 123,4 / (15,5/31) = 246,8
	if p := u["projectedGB"].(float64); p < 246.7 || p > 246.9 {
		t.Fatalf("projectedGB = %v", p)
	}
	rooms := out["rooms"].([]any)
	r := rooms[0].(map[string]any)
	m := r["members"].([]any)[0].(map[string]any)
	if r["code"] != "SALA0001" || r["streams"].(float64) != 1 || m["id"] != dev.String() || m["ip"] != "203.0.113.1" || m["streaming"] != true {
		t.Fatalf("rooms = %+v", rooms)
	}
	if out["settings"].(map[string]any)["qualityCap"] != "720p" {
		t.Fatalf("settings = %+v", out["settings"])
	}
}

func TestAdminSettingsValidation(t *testing.T) {
	e := newAdminEnv(t, secret)
	bad := []usage.Settings{
		{LockGB: 0, WarnPercent: 75, QualityCap: "720p", DefaultMaxMembers: 15},
		{LockGB: 1001, WarnPercent: 75, QualityCap: "720p", DefaultMaxMembers: 15},
		{LockGB: 900, WarnPercent: 100, QualityCap: "720p", DefaultMaxMembers: 15},
		{LockGB: 900, WarnPercent: 75, QualityCap: "1080p", DefaultMaxMembers: 15},
		{LockGB: 900, WarnPercent: 75, QualityCap: "720p", DefaultMaxMembers: 1},
	}
	for _, s := range bad {
		if res, _ := e.do(t, "PUT", "/api/admin/settings", secret, s); res.StatusCode != 400 {
			t.Fatalf("%+v = %d", s, res.StatusCode)
		}
	}
	good := usage.Settings{LockGB: 800, WarnPercent: 60, QualityCap: "360p", DefaultMaxMembers: 10}
	if res, _ := e.do(t, "PUT", "/api/admin/settings", secret, good); res.StatusCode != 200 {
		t.Fatalf("válido = %d", res.StatusCode)
	}
	if e.live.Get() != good || len(e.saved) != 1 || e.saved[0] != good {
		t.Fatalf("live = %+v saved = %+v", e.live.Get(), e.saved)
	}
}

func TestAdminDeleteRoom(t *testing.T) {
	e := newAdminEnv(t, secret)
	if res, _ := e.do(t, "DELETE", "/api/admin/rooms/SALA0001", secret, nil); res.StatusCode != 204 {
		t.Fatalf("apagar = %d", res.StatusCode)
	}
	if len(e.rooms.deleted) != 1 || e.rooms.deleted[0] != "SALA0001" {
		t.Fatalf("deleted = %v", e.rooms.deleted)
	}
	if res, _ := e.do(t, "DELETE", "/api/admin/rooms/NOPE0000", secret, nil); res.StatusCode != 404 {
		t.Fatalf("inexistente = %d", res.StatusCode)
	}
}

func TestAdminGlobalBanEjects(t *testing.T) {
	e := newAdminEnv(t, secret)
	dev := uuid.New()
	res, _ := e.do(t, "POST", "/api/admin/bans", secret, map[string]any{"deviceId": dev.String(), "ip": "203.0.113.5", "blockIp": true, "reason": "spam"})
	if res.StatusCode != 201 {
		t.Fatalf("banir = %d", res.StatusCode)
	}
	if len(e.rooms.ejected) != 1 || e.rooms.ejected[0] != dev || len(e.rooms.ejectIPs) != 1 {
		t.Fatalf("ejetados = %v %v", e.rooms.ejected, e.rooms.ejectIPs)
	}
	if res, _ := e.do(t, "POST", "/api/admin/bans", secret, map[string]any{"reason": "nada"}); res.StatusCode != 400 {
		t.Fatalf("sem alvo = %d", res.StatusCode)
	}
	req, _ := http.NewRequest("GET", e.srv.URL+"/api/admin/bans", nil)
	req.Header.Set("Authorization", "Bearer "+secret)
	r2, _ := http.DefaultClient.Do(req)
	var list []map[string]any
	_ = json.NewDecoder(r2.Body).Decode(&list)
	r2.Body.Close()
	if len(list) != 1 || list[0]["deviceId"] != dev.String() || list[0]["blockIp"] != true {
		t.Fatalf("lista = %+v", list)
	}
	if res, _ := e.do(t, "DELETE", "/api/admin/bans/"+list[0]["id"].(string), secret, nil); res.StatusCode != 204 {
		t.Fatalf("remover = %d", res.StatusCode)
	}
}

func TestAdminLockAndUnlock(t *testing.T) {
	e := newAdminEnv(t, secret)
	if res, _ := e.do(t, "POST", "/api/admin/budget/lock", secret, nil); res.StatusCode != 204 || !e.budget.u.Locked || e.rooms.locks != 1 {
		t.Fatalf("travar = %d %+v", res.StatusCode, e.budget.u)
	}
	if res, _ := e.do(t, "POST", "/api/admin/budget/unlock", secret, nil); res.StatusCode != 204 || e.budget.u.Locked || !e.budget.u.Override {
		t.Fatalf("destravar = %d %+v", res.StatusCode, e.budget.u)
	}
}

func TestAdminSettingsReappliesCapAndBudget(t *testing.T) {
	e := newAdminEnv(t, secret)
	e.budget.relock = true
	good := usage.Settings{LockGB: 100, WarnPercent: 60, QualityCap: "360p", DefaultMaxMembers: 10}
	if res, _ := e.do(t, "PUT", "/api/admin/settings", secret, good); res.StatusCode != 200 {
		t.Fatalf("salvar = %d", res.StatusCode)
	}
	if e.rooms.capApplied != 1 || e.budget.reevaluated != 1 || e.rooms.locks != 1 {
		t.Fatalf("cap=%d reavaliado=%d travas=%d", e.rooms.capApplied, e.budget.reevaluated, e.rooms.locks)
	}
}

func TestAdminUnlockOverFreeTierConflicts(t *testing.T) {
	e := newAdminEnv(t, secret)
	e.budget.overFreeTier = true
	if res, out := e.do(t, "POST", "/api/admin/budget/unlock", secret, nil); res.StatusCode != 409 || out["error"] != "over_free_tier" {
		t.Fatalf("destravar = %d %v", res.StatusCode, out)
	}
}

func TestAdminFailureLimiterSweeps(t *testing.T) {
	clk := clockwork.NewFakeClockAt(time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC))
	a := newAdminAPI(&AdminDeps{Secret: secret, Clock: clk}, func(r *http.Request) netip.Addr {
		return netip.MustParseAddr(r.Header.Get("X-IP"))
	})
	h := a.auth(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	hit := func(ip string) {
		req := httptest.NewRequest("GET", "/api/admin/overview", nil)
		req.Header.Set("X-IP", ip)
		h.ServeHTTP(httptest.NewRecorder(), req)
	}
	for i := 1; i <= 100; i++ {
		hit(netip.AddrFrom4([4]byte{203, 0, 113, byte(i)}).String())
	}
	clk.Advance(11 * time.Minute)
	hit("198.51.100.1")
	a.mu.Lock()
	n := len(a.fails)
	a.mu.Unlock()
	if n != 1 {
		t.Fatalf("entradas = %d, quer 1", n)
	}
}
