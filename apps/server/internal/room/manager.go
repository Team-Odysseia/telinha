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
	ListLive(ctx context.Context) ([]lobby.Lobby, error)
	SetOwner(ctx context.Context, lobbyID, deviceID uuid.UUID) error
	SoftDelete(ctx context.Context, lobbyID uuid.UUID) error
	SetSharePolicy(ctx context.Context, lobbyID uuid.UUID, policy string) error
	SetPasswordHash(ctx context.Context, lobbyID uuid.UUID, hash *string) error
	GrantShare(ctx context.Context, lobbyID, deviceID, grantedBy uuid.UUID) error
	RevokeShare(ctx context.Context, lobbyID, deviceID uuid.UUID) error
	ListSharePermissions(ctx context.Context, lobbyID uuid.UUID) ([]uuid.UUID, error)
	BlockShare(ctx context.Context, lobbyID, deviceID, blockedBy uuid.UUID) error
	UnblockShare(ctx context.Context, lobbyID, deviceID uuid.UUID) error
	ListShareBlocks(ctx context.Context, lobbyID uuid.UUID) ([]uuid.UUID, error)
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

// AppLink é o que as salas usam dos apps desktop pareados.
type AppLink interface {
	// Status diz se o app do dispositivo está conectado, e em que versão.
	Status(id uuid.UUID) protocol.AppStatus
	RequestStream(id uuid.UUID, lobbyCode string) bool
	PairingCode(id uuid.UUID) (string, time.Time, error)
	Unpair(ctx context.Context, id uuid.UUID) error
	// Changed avisa (sem bloquear) que a presença do dispositivo mudou.
	Changed(id uuid.UUID)
}

// Options ajusta o comportamento das salas.
type Options struct {
	EmptyGrace time.Duration
	// MemberGrace: quem cai sem sair de propósito (refresh, rede) continua na
	// sala por esse tempo; voltando, nada muda e a transmissão do app segue.
	// Zero: sai na hora.
	MemberGrace        time.Duration
	PasswordAttempts   int // por (IP, dispositivo)
	IPPasswordAttempts int // por IP, para quem troca de token a cada tentativa
	PasswordWindow     time.Duration

	Media             Media         // nil: transmissões indisponíveis
	DevBrowserPublish bool          // aceita stream_start pelo WebSocket da sala
	ReadyTimeout      time.Duration // prazo para stream_ready (padrão 15 s)

	Budget        Budget        // nil: sem medição nem trava
	MeterInterval time.Duration // intervalo da medição (padrão 10 s)
	QualityCap    func() string // "360p" força a camada baixa; nil ou "720p": sem teto
	IdleWarn      time.Duration // aviso de transmissão sem espectadores (padrão 4 min)
	IdleStop      time.Duration // encerra a transmissão sem espectadores (padrão 5 min)
	Apps          AppLink       // apps desktop pareados (nil: sem app)
}

// Budget é a trava de orçamento (implementada por *usage.Budget).
type Budget interface {
	Add(ctx context.Context, bytes int64) (lockedNow bool)
	Locked() bool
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

	pwMu      sync.Mutex
	pwFails   map[pwKey][]time.Time
	ipFails   map[netip.Addr][]time.Time
	lastSweep time.Time

	stopMeter chan struct{}
	stopOnce  sync.Once
}

// NewManager cria o gerenciador de salas.
func NewManager(store Store, clock clockwork.Clock, opts Options) *Manager {
	m := &Manager{store: store, clock: clock, opts: opts, rooms: map[string]*Room{},
		pwFails: map[pwKey][]time.Time{}, ipFails: map[netip.Addr][]time.Time{}, stopMeter: make(chan struct{})}
	if opts.Budget != nil {
		interval := opts.MeterInterval
		if interval <= 0 {
			interval = 10 * time.Second
		}
		ticker := clock.NewTicker(interval)
		go m.meterLoop(ticker)
	}
	return m
}

var (
	errNotFound = protocol.NewError(protocol.ErrLobbyNotFound, "Essa sala não existe mais.")
	errBanned   = protocol.NewError(protocol.ErrBanned, "Você foi banido.")
	errInternal = protocol.NewError(protocol.ErrInternal, "Erro interno, tente de novo.")
)

func (m *Manager) readyTimeout() time.Duration {
	if m.opts.ReadyTimeout > 0 {
		return m.opts.ReadyTimeout
	}
	return 15 * time.Second
}

func internalErr(err error) *protocol.Error {
	slog.Error("erro interno nas salas", "err", err)
	return errInternal
}

// LobbyCreated abre a sala recém-criada e inicia a tolerância de sala vazia.
func (m *Manager) LobbyCreated(l lobby.Lobby) {
	m.mu.Lock()
	r, ok := m.rooms[l.Code]
	if !ok {
		r = newRoom(m, l, nil, nil)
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
	blocks, err := m.store.ListShareBlocks(ctx, l.ID)
	if err != nil {
		return nil, internalErr(err)
	}

	m.mu.Lock()
	if existing := m.rooms[code]; existing != nil {
		r = existing
	} else {
		r = newRoom(m, l, perms, blocks)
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

// recent filtra as falhas ainda dentro da janela.
func recent(ts []time.Time, cutoff time.Time) []time.Time {
	out := ts[:0]
	for _, t := range ts {
		if t.After(cutoff) {
			out = append(out, t)
		}
	}
	return out
}

func prune[K comparable](mp map[K][]time.Time, cutoff time.Time) {
	for k, ts := range mp {
		if ts = recent(ts, cutoff); len(ts) == 0 {
			delete(mp, k)
		} else {
			mp[k] = ts
		}
	}
}

// pwLimited diz se o par (IP, dispositivo) ou o IP estourou as tentativas de senha.
func (m *Manager) pwLimited(k pwKey) bool {
	m.pwMu.Lock()
	defer m.pwMu.Unlock()
	now := m.clock.Now()
	cutoff := now.Add(-m.opts.PasswordWindow)
	if now.Sub(m.lastSweep) > time.Minute {
		prune(m.pwFails, cutoff)
		prune(m.ipFails, cutoff)
		m.lastSweep = now
	}
	pair := len(recent(m.pwFails[k], cutoff))
	ip := len(recent(m.ipFails[k.ip], cutoff))
	return pair >= m.opts.PasswordAttempts || (m.opts.IPPasswordAttempts > 0 && ip >= m.opts.IPPasswordAttempts)
}

func (m *Manager) pwFail(k pwKey) {
	m.pwMu.Lock()
	defer m.pwMu.Unlock()
	now := m.clock.Now()
	m.pwFails[k] = append(m.pwFails[k], now)
	m.ipFails[k.ip] = append(m.ipFails[k.ip], now)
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

	r.mu.Lock()
	hash := r.lobby.PasswordHash
	reconnecting := r.reconnectingLocked(p.DeviceID)
	r.mu.Unlock()
	key := pwKey{ip: p.IP, dev: p.DeviceID}
	if hash != nil && !reconnecting && m.pwLimited(key) {
		return nil, protocol.NewError(protocol.ErrRateLimited, "Muitas tentativas de senha. Espere alguns minutos.")
	}
	if hash != nil && !reconnecting {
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
	m.stopOnce.Do(func() { close(m.stopMeter) })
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

// Recover abre as salas vivas do banco ao iniciar o servidor e inicia a
// tolerância de cada uma: quem reconectar em até EmptyGrace mantém a sala; as
// demais são excluídas, como qualquer sala vazia.
func (m *Manager) Recover(ctx context.Context) error {
	live, err := m.store.ListLive(ctx)
	if err != nil {
		return err
	}
	for _, l := range live {
		if _, perr := m.room(ctx, l.Code); perr != nil && perr.Code != protocol.ErrLobbyNotFound {
			return perr
		}
	}
	return nil
}
