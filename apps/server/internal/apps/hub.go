package apps

import (
	"context"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/Team-Odysseia/telinha/apps/server/internal/protocol"
	"github.com/Team-Odysseia/telinha/apps/server/internal/room"
)

// Rooms é o que o hub usa das salas (implementado por *room.Manager).
type Rooms interface {
	PresenceOf(id uuid.UUID) *protocol.AppLobby
	AppMedia(ctx context.Context, id uuid.UUID, out room.Conn, env protocol.Envelope) *protocol.Error
	NotifyAppStatus(id uuid.UUID, st protocol.AppStatus)
	AppDisconnected(id uuid.UUID, out room.Conn)
}

// Hub liga as conexões dos apps aos dispositivos. Implementa room.AppLink.
type Hub struct {
	store   Store
	pairing *Pairing
	rooms   Rooms

	mu    sync.Mutex
	conns map[uuid.UUID]room.Conn
	infos map[uuid.UUID]Info // versão de cada app conectado
	dirty map[uuid.UUID]bool

	wake chan struct{}
	stop chan struct{}
	once sync.Once
}

// NewHub cria o hub e a goroutine que envia app_state.
func NewHub(store Store, pairing *Pairing) *Hub {
	h := &Hub{store: store, pairing: pairing, conns: map[uuid.UUID]room.Conn{}, infos: map[uuid.UUID]Info{}, dirty: map[uuid.UUID]bool{},
		wake: make(chan struct{}, 1), stop: make(chan struct{})}
	go h.loop()
	return h
}

// SetRooms liga o hub às salas (as salas e o hub dependem um do outro).
func (h *Hub) SetRooms(r Rooms) { h.rooms = r }

// Close para a goroutine do hub.
func (h *Hub) Close() { h.once.Do(func() { close(h.stop) }) }

// Resolve troca a credencial pelo dispositivo.
func (h *Hub) Resolve(ctx context.Context, token string) (uuid.UUID, error) {
	return h.store.Resolve(ctx, token)
}

// Info é o que o app diz de si no app_hello (vazio/zero: app antigo).
type Info struct {
	Version  string
	Protocol int
}

// Attach registra a conexão do app; uma conexão anterior do mesmo dispositivo cai.
func (h *Hub) Attach(id uuid.UUID, c room.Conn, info Info) {
	h.mu.Lock()
	old := h.conns[id]
	h.conns[id] = c
	h.infos[id] = info
	h.mu.Unlock()
	if old != nil {
		old.Close("replaced")
		h.rooms.AppDisconnected(id, old)
	}
	h.rooms.NotifyAppStatus(id, h.Status(id))
	h.Changed(id)
}

// Detach tira a conexão (se ainda for a atual) e encerra o que ela transmitia.
func (h *Hub) Detach(id uuid.UUID, c room.Conn) {
	h.mu.Lock()
	current := h.conns[id] == c
	if current {
		delete(h.conns, id)
		delete(h.infos, id)
	}
	h.mu.Unlock()
	h.rooms.AppDisconnected(id, c)
	if current {
		h.rooms.NotifyAppStatus(id, protocol.AppStatus{Online: false})
	}
}

// Media repassa uma mensagem de transmissão do app para a sala.
func (h *Hub) Media(ctx context.Context, id uuid.UUID, c room.Conn, env protocol.Envelope) *protocol.Error {
	return h.rooms.AppMedia(ctx, id, c, env)
}

func (h *Hub) conn(id uuid.UUID) room.Conn {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.conns[id]
}

// Status diz se o app do dispositivo está conectado, e em que versão.
func (h *Hub) Status(id uuid.UUID) protocol.AppStatus {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.conns[id] == nil {
		return protocol.AppStatus{Online: false}
	}
	info := h.infos[id]
	return protocol.AppStatus{Online: true, Version: info.Version, Protocol: info.Protocol}
}

// RequestStream pede ao app que transmita na sala.
func (h *Hub) RequestStream(id uuid.UUID, lobbyCode string) bool {
	c := h.conn(id)
	if c == nil {
		return false
	}
	c.Send(protocol.Make(protocol.TypeStreamRequest, protocol.StreamRequest{LobbyCode: lobbyCode}))
	return true
}

// PairingCode gera um código de pareamento para o dispositivo.
func (h *Hub) PairingCode(id uuid.UUID) (string, time.Time, error) { return h.pairing.Code(id) }

// Unpair apaga as credenciais do dispositivo e derruba o app conectado.
func (h *Hub) Unpair(ctx context.Context, id uuid.UUID) error {
	if err := h.store.DeleteForDevice(ctx, id); err != nil {
		return err
	}
	h.mu.Lock()
	c := h.conns[id]
	delete(h.conns, id)
	delete(h.infos, id)
	h.mu.Unlock()
	if c != nil {
		c.Send(protocol.Make(protocol.TypeAppState, protocol.AppState{Paired: false}))
		c.Close(protocol.ErrUnauthorized)
		h.rooms.AppDisconnected(id, c)
		h.rooms.NotifyAppStatus(id, protocol.AppStatus{Online: false})
	}
	return nil
}

// Changed marca o dispositivo para receber um app_state novo (não bloqueia).
func (h *Hub) Changed(id uuid.UUID) {
	h.mu.Lock()
	if h.conns[id] != nil {
		h.dirty[id] = true
	}
	h.mu.Unlock()
	select {
	case h.wake <- struct{}{}:
	default:
	}
}

func (h *Hub) loop() {
	for {
		select {
		case <-h.stop:
			return
		case <-h.wake:
		}
		h.mu.Lock()
		ids := make([]uuid.UUID, 0, len(h.dirty))
		for id := range h.dirty {
			ids = append(ids, id)
		}
		clear(h.dirty)
		h.mu.Unlock()
		for _, id := range ids {
			if c := h.conn(id); c != nil {
				c.Send(protocol.Make(protocol.TypeAppState, protocol.AppState{Paired: true, Lobby: h.rooms.PresenceOf(id)}))
			}
		}
	}
}
