// Package room mantém o estado ao vivo das salas: membros, dono, moderação e
// o ciclo de vida (sala vazia é excluída depois da tolerância).
package room

import (
	"context"
	"errors"
	"log/slog"
	"net/netip"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jonboulle/clockwork"

	"github.com/Team-Odysseia/telinha/apps/server/internal/lobby"
	"github.com/Team-Odysseia/telinha/apps/server/internal/protocol"
)

// Store é a persistência que as salas usam.
type Store interface {
	GetLiveByCode(ctx context.Context, code string) (lobby.Lobby, error)
	SetOwner(ctx context.Context, lobbyID, deviceID uuid.UUID) error
	SoftDelete(ctx context.Context, lobbyID uuid.UUID) error
	SetSharePolicy(ctx context.Context, lobbyID uuid.UUID, policy string) error
	SetPasswordHash(ctx context.Context, lobbyID uuid.UUID, hash *string) error
	GrantShare(ctx context.Context, lobbyID, deviceID, grantedBy uuid.UUID) error
	RevokeShare(ctx context.Context, lobbyID, deviceID uuid.UUID) error
	ListSharePermissions(ctx context.Context, lobbyID uuid.UUID) ([]uuid.UUID, error)
	AddLobbyBan(ctx context.Context, lobbyID, deviceID uuid.UUID, ip netip.Addr, bannedBy uuid.UUID) error
	IsLobbyBanned(ctx context.Context, lobbyID, deviceID uuid.UUID) (bool, error)
	IsGloballyBanned(ctx context.Context, deviceID uuid.UUID) (bool, error)
	IsIPHardBlocked(ctx context.Context, ip netip.Addr) (bool, error)
	IsIPFlagged(ctx context.Context, lobbyID uuid.UUID, ip netip.Addr) (bool, error)
}

// Conn é a conexão de um membro. Send não pode bloquear.
type Conn interface {
	Send(env protocol.Envelope)
	Close(reason string)
}

// Options ajusta o comportamento das salas.
type Options struct {
	EmptyGrace       time.Duration
	PasswordAttempts int
	PasswordWindow   time.Duration
}

// JoinParams são os dados de entrada numa sala.
type JoinParams struct {
	LobbyCode string
	Nickname  string
	DeviceID  uuid.UUID
	IP        netip.Addr
	Password  *string
	Conn      Conn
}

type pwKey struct {
	ip  netip.Addr
	dev uuid.UUID
}

// Manager guarda as salas abertas em memória.
type Manager struct {
	store Store
	clock clockwork.Clock
	opts  Options

	mu    sync.Mutex
	rooms map[string]*Room

	pwMu    sync.Mutex
	pwFails map[pwKey][]time.Time
}

// NewManager cria o gerenciador de salas.
func NewManager(store Store, clock clockwork.Clock, opts Options) *Manager {
	return &Manager{store: store, clock: clock, opts: opts, rooms: map[string]*Room{}, pwFails: map[pwKey][]time.Time{}}
}

var (
	errNotFound = protocol.NewError(protocol.ErrLobbyNotFound, "Essa sala não existe mais.")
	errBanned   = protocol.NewError(protocol.ErrBanned, "Você foi banido.")
	errInternal = protocol.NewError(protocol.ErrInternal, "Erro interno, tente de novo.")
)

func internalErr(err error) *protocol.Error {
	slog.Error("erro interno nas salas", "err", err)
	return errInternal
}

// LobbyCreated abre a sala recém-criada e inicia a tolerância de sala vazia.
func (m *Manager) LobbyCreated(l lobby.Lobby) {
	m.mu.Lock()
	r, ok := m.rooms[l.Code]
	if !ok {
		r = newRoom(m, l, nil)
		m.rooms[l.Code] = r
	}
	m.mu.Unlock()

	r.mu.Lock()
	if len(r.members) == 0 {
		r.startGraceLocked()
	}
	r.mu.Unlock()
}

// room devolve a sala aberta ou a carrega do banco (sem segurar m.mu durante o I/O).
func (m *Manager) room(ctx context.Context, code string) (*Room, *protocol.Error) {
	m.mu.Lock()
	r := m.rooms[code]
	m.mu.Unlock()
	if r != nil {
		return r, nil
	}

	l, err := m.store.GetLiveByCode(ctx, code)
	if errors.Is(err, lobby.ErrNotFound) {
		return nil, errNotFound
	}
	if err != nil {
		return nil, internalErr(err)
	}
	perms, err := m.store.ListSharePermissions(ctx, l.ID)
	if err != nil {
		return nil, internalErr(err)
	}

	m.mu.Lock()
	if existing := m.rooms[code]; existing != nil {
		r = existing
	} else {
		r = newRoom(m, l, perms)
		m.rooms[code] = r
	}
	m.mu.Unlock()

	// Sala carregada sem ninguém dentro também morre se ninguém conseguir entrar.
	r.mu.Lock()
	if len(r.members) == 0 && r.graceTimer == nil && !r.dead {
		r.startGraceLocked()
	}
	r.mu.Unlock()
	return r, nil
}

func (m *Manager) forget(r *Room) {
	m.mu.Lock()
	if m.rooms[r.lobby.Code] == r {
		delete(m.rooms, r.lobby.Code)
	}
	m.mu.Unlock()
}

func (m *Manager) pwLimited(k pwKey) bool {
	m.pwMu.Lock()
	defer m.pwMu.Unlock()
	cutoff := m.clock.Now().Add(-m.opts.PasswordWindow)
	fails := m.pwFails[k][:0]
	for _, t := range m.pwFails[k] {
		if t.After(cutoff) {
			fails = append(fails, t)
		}
	}
	if len(fails) == 0 {
		delete(m.pwFails, k)
	} else {
		m.pwFails[k] = fails
	}
	return len(fails) >= m.opts.PasswordAttempts
}

func (m *Manager) pwFail(k pwKey) {
	m.pwMu.Lock()
	defer m.pwMu.Unlock()
	m.pwFails[k] = append(m.pwFails[k], m.clock.Now())
}

// Join valida e coloca o dispositivo na sala.
func (m *Manager) Join(ctx context.Context, p JoinParams) (*Session, *protocol.Error) {
	r, perr := m.room(ctx, p.LobbyCode)
	if perr != nil {
		return nil, perr
	}
	lobbyID := r.lobby.ID

	if banned, err := m.store.IsGloballyBanned(ctx, p.DeviceID); err != nil {
		return nil, internalErr(err)
	} else if banned {
		return nil, errBanned
	}
	if blocked, err := m.store.IsIPHardBlocked(ctx, p.IP); err != nil {
		return nil, internalErr(err)
	} else if blocked {
		return nil, errBanned
	}
	if banned, err := m.store.IsLobbyBanned(ctx, lobbyID, p.DeviceID); err != nil {
		return nil, internalErr(err)
	} else if banned {
		return nil, errBanned
	}

	key := pwKey{ip: p.IP, dev: p.DeviceID}
	if m.pwLimited(key) {
		return nil, protocol.NewError(protocol.ErrRateLimited, "Muitas tentativas de senha. Espere alguns minutos.")
	}
	r.mu.Lock()
	hash := r.lobby.PasswordHash
	r.mu.Unlock()
	if hash != nil {
		if p.Password == nil {
			return nil, protocol.NewError(protocol.ErrPasswordRequired, "Essa sala tem senha.")
		}
		if !lobby.VerifyPassword(*hash, *p.Password) {
			m.pwFail(key)
			return nil, protocol.NewError(protocol.ErrWrongPassword, "Senha incorreta.")
		}
	}

	flagged, err := m.store.IsIPFlagged(ctx, lobbyID, p.IP)
	if err != nil {
		return nil, internalErr(err)
	}
	return r.enter(p, flagged)
}

// Shutdown para os timers de todas as salas (usado ao desligar o servidor).
func (m *Manager) Shutdown() {
	m.mu.Lock()
	rooms := make([]*Room, 0, len(m.rooms))
	for _, r := range m.rooms {
		rooms = append(rooms, r)
	}
	m.mu.Unlock()
	for _, r := range rooms {
		r.mu.Lock()
		r.stopGraceLocked()
		r.mu.Unlock()
	}
}
