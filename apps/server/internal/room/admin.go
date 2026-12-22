package room

import (
	"context"
	"errors"
	"net/netip"

	"github.com/google/uuid"

	"github.com/Team-Odysseia/telinha/apps/server/internal/protocol"
)

// ErrRoomNotFound indica que a sala não existe (ou já foi apagada).
var ErrRoomNotFound = errors.New("sala não encontrada")

// MemberSnapshot descreve um membro para o painel admin.
type MemberSnapshot struct {
	ID        uuid.UUID
	Nickname  string
	IP        netip.Addr
	IsOwner   bool
	Streaming bool
}

// RoomSnapshot descreve uma sala aberta para o painel admin.
type RoomSnapshot struct {
	Code    string
	Name    string
	Members []MemberSnapshot
	Streams int
}

func (m *Manager) allRooms() []*Room {
	m.mu.Lock()
	defer m.mu.Unlock()
	rooms := make([]*Room, 0, len(m.rooms))
	for _, r := range m.rooms {
		rooms = append(rooms, r)
	}
	return rooms
}

// Snapshot lista as salas abertas, com membros e transmissões prontas.
func (m *Manager) Snapshot() []RoomSnapshot {
	var out []RoomSnapshot
	for _, r := range m.allRooms() {
		r.mu.Lock()
		if r.dead {
			r.mu.Unlock()
			continue
		}
		snap := RoomSnapshot{Code: r.lobby.Code, Name: r.lobby.Name, Members: []MemberSnapshot{}}
		for _, x := range r.sortedMembers() {
			st := r.byOwner[x.id]
			snap.Members = append(snap.Members, MemberSnapshot{ID: x.id, Nickname: x.nickname, IP: x.ip,
				IsOwner: r.isOwner(x.id), Streaming: st != nil && st.ready})
		}
		for _, st := range r.streams {
			if st.ready {
				snap.Streams++
			}
		}
		r.mu.Unlock()
		out = append(out, snap)
	}
	return out
}

// DeleteRoom tira todos da sala e a apaga.
func (m *Manager) DeleteRoom(ctx context.Context, code string) error {
	r, perr := m.room(ctx, code)
	if perr != nil {
		if perr.Code == protocol.ErrLobbyNotFound {
			return ErrRoomNotFound
		}
		return perr
	}
	r.mu.Lock()
	if r.dead {
		r.mu.Unlock()
		return ErrRoomNotFound
	}
	r.dead = true
	r.stopGraceLocked()
	for _, x := range r.sortedMembers() {
		r.ejectLocked(x, protocol.ReasonDeleted)
	}
	r.stopGraceLocked() // a saída do último membro religa a tolerância
	id := r.lobby.ID
	r.mu.Unlock()

	m.forget(r)
	return m.store.SoftDelete(ctx, id)
}

// EjectDevice tira o dispositivo de todas as salas (ban global).
func (m *Manager) EjectDevice(id uuid.UUID) {
	m.ejectWhere(func(x *member) bool { return x.id == id })
}

// EjectIP tira de todas as salas quem está no IP (ban global com bloqueio de IP).
func (m *Manager) EjectIP(ip netip.Addr) {
	m.ejectWhere(func(x *member) bool { return x.ip == ip })
}

func (m *Manager) ejectWhere(match func(*member) bool) {
	for _, r := range m.allRooms() {
		r.mu.Lock()
		for _, x := range r.sortedMembers() {
			if match(x) {
				r.ejectLocked(x, protocol.ReasonBanned)
			}
		}
		r.mu.Unlock()
	}
}
