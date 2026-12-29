package room

import (
	"context"
	"encoding/json"
	"net/netip"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Team-Odysseia/telinha/apps/server/internal/lobby"
	"github.com/Team-Odysseia/telinha/apps/server/internal/protocol"
)

// FakeStore é um room.Store em memória.
type FakeStore struct {
	mu          sync.Mutex
	lobbies     map[string]*lobby.Lobby
	deleted     map[uuid.UUID]bool
	globalBans  map[uuid.UUID]bool
	hardBlocked map[netip.Addr]bool
	globalIPs   map[netip.Addr]bool
	lobbyBans   map[uuid.UUID]map[uuid.UUID]netip.Addr
	perms       map[uuid.UUID]map[uuid.UUID]bool
	blocks      map[uuid.UUID]map[uuid.UUID]bool
}

func NewFakeStore() *FakeStore {
	return &FakeStore{
		lobbies:     map[string]*lobby.Lobby{},
		deleted:     map[uuid.UUID]bool{},
		globalBans:  map[uuid.UUID]bool{},
		hardBlocked: map[netip.Addr]bool{},
		globalIPs:   map[netip.Addr]bool{},
		lobbyBans:   map[uuid.UUID]map[uuid.UUID]netip.Addr{},
		perms:       map[uuid.UUID]map[uuid.UUID]bool{},
		blocks:      map[uuid.UUID]map[uuid.UUID]bool{},
	}
}

func (f *FakeStore) AddLobby(code string, owner uuid.UUID, maxMembers int, password string) lobby.Lobby {
	f.mu.Lock()
	defer f.mu.Unlock()
	o := owner
	l := &lobby.Lobby{ID: uuid.Must(uuid.NewV7()), Code: code, Name: "Sala " + code, OwnerDeviceID: &o,
		SharePolicy: lobby.PolicyEveryone, MaxMembers: maxMembers}
	if password != "" {
		h, _ := lobby.HashPassword(password)
		l.PasswordHash = &h
	}
	f.lobbies[code] = l
	return *l
}

func (f *FakeStore) byID(id uuid.UUID) *lobby.Lobby {
	for _, l := range f.lobbies {
		if l.ID == id {
			return l
		}
	}
	return nil
}

func (f *FakeStore) Owner(code string) uuid.UUID {
	f.mu.Lock()
	defer f.mu.Unlock()
	return *f.lobbies[code].OwnerDeviceID
}

func (f *FakeStore) IsDeleted(code string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.deleted[f.lobbies[code].ID]
}

func (f *FakeStore) GetLiveByCode(_ context.Context, code string) (lobby.Lobby, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	l, ok := f.lobbies[code]
	if !ok || f.deleted[l.ID] {
		return lobby.Lobby{}, lobby.ErrNotFound
	}
	return *l, nil
}

func (f *FakeStore) SetOwner(_ context.Context, lobbyID, deviceID uuid.UUID) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	d := deviceID
	f.byID(lobbyID).OwnerDeviceID = &d
	return nil
}

func (f *FakeStore) SoftDelete(_ context.Context, lobbyID uuid.UUID) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.deleted[lobbyID] = true
	return nil
}

func (f *FakeStore) SetSharePolicy(_ context.Context, lobbyID uuid.UUID, policy string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.byID(lobbyID).SharePolicy = policy
	return nil
}

func (f *FakeStore) SetPasswordHash(_ context.Context, lobbyID uuid.UUID, hash *string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.byID(lobbyID).PasswordHash = hash
	return nil
}

func (f *FakeStore) GrantShare(_ context.Context, lobbyID, deviceID, _ uuid.UUID) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.perms[lobbyID] == nil {
		f.perms[lobbyID] = map[uuid.UUID]bool{}
	}
	f.perms[lobbyID][deviceID] = true
	return nil
}

func (f *FakeStore) RevokeShare(_ context.Context, lobbyID, deviceID uuid.UUID) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.perms[lobbyID], deviceID)
	return nil
}

func (f *FakeStore) ListSharePermissions(_ context.Context, lobbyID uuid.UUID) ([]uuid.UUID, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []uuid.UUID
	for id := range f.perms[lobbyID] {
		out = append(out, id)
	}
	return out, nil
}

func (f *FakeStore) BlockShare(_ context.Context, lobbyID, deviceID, _ uuid.UUID) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.blocks[lobbyID] == nil {
		f.blocks[lobbyID] = map[uuid.UUID]bool{}
	}
	f.blocks[lobbyID][deviceID] = true
	return nil
}

func (f *FakeStore) UnblockShare(_ context.Context, lobbyID, deviceID uuid.UUID) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.blocks[lobbyID], deviceID)
	return nil
}

func (f *FakeStore) ListShareBlocks(_ context.Context, lobbyID uuid.UUID) ([]uuid.UUID, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []uuid.UUID
	for id := range f.blocks[lobbyID] {
		out = append(out, id)
	}
	return out, nil
}

func (f *FakeStore) AddLobbyBan(_ context.Context, lobbyID, deviceID uuid.UUID, ip netip.Addr, _ uuid.UUID) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.lobbyBans[lobbyID] == nil {
		f.lobbyBans[lobbyID] = map[uuid.UUID]netip.Addr{}
	}
	f.lobbyBans[lobbyID][deviceID] = ip
	return nil
}

func (f *FakeStore) IsLobbyBanned(_ context.Context, lobbyID, deviceID uuid.UUID) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	_, ok := f.lobbyBans[lobbyID][deviceID]
	return ok, nil
}

func (f *FakeStore) IsGloballyBanned(_ context.Context, deviceID uuid.UUID) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.globalBans[deviceID], nil
}

func (f *FakeStore) IsIPHardBlocked(_ context.Context, ip netip.Addr) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.hardBlocked[ip], nil
}

func (f *FakeStore) IsIPFlagged(_ context.Context, lobbyID uuid.UUID, ip netip.Addr) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.globalIPs[ip] || f.hardBlocked[ip] {
		return true, nil
	}
	for _, banned := range f.lobbyBans[lobbyID] {
		if banned == ip {
			return true, nil
		}
	}
	return false, nil
}

// FakeConn grava os envelopes recebidos.
type FakeConn struct {
	mu       sync.Mutex
	got      []protocol.Envelope
	closed   bool
	closeMsg string
}

func (c *FakeConn) Send(e protocol.Envelope) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.got = append(c.got, e)
}

func (c *FakeConn) Close(reason string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.closed = true
	c.closeMsg = reason
}

// Last devolve o último envelope do tipo, decodificando o payload em out.
func (c *FakeConn) Last(t *testing.T, typ string, out any) bool {
	t.Helper()
	c.mu.Lock()
	defer c.mu.Unlock()
	for i := len(c.got) - 1; i >= 0; i-- {
		if c.got[i].Type == typ {
			if out != nil {
				if err := json.Unmarshal(c.got[i].Payload, out); err != nil {
					t.Fatal(err)
				}
			}
			return true
		}
	}
	return false
}

func (c *FakeConn) Count(typ string) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	n := 0
	for _, e := range c.got {
		if e.Type == typ {
			n++
		}
	}
	return n
}

func (c *FakeConn) IsClosed() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.closed
}

// eventually espera cond ficar verdadeira (callbacks de timer rodam em goroutine).
func eventually(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("condição não ficou verdadeira a tempo")
}

// never confere que cond continua falsa por um curto período.
func never(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(100 * time.Millisecond)
	for time.Now().Before(deadline) {
		if cond() {
			t.Fatal("condição ficou verdadeira inesperadamente")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func jsonUnmarshal(b []byte, v any) error { return json.Unmarshal(b, v) }

func (f *FakeStore) ListLive(_ context.Context) ([]lobby.Lobby, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []lobby.Lobby
	for _, l := range f.lobbies {
		if !f.deleted[l.ID] {
			out = append(out, *l)
		}
	}
	return out, nil
}
