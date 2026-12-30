package room

import (
	"context"
	"fmt"
	"net/netip"
	"sort"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jonboulle/clockwork"

	"github.com/Team-Odysseia/telinha/apps/server/internal/lobby"
	"github.com/Team-Odysseia/telinha/apps/server/internal/protocol"
)

type member struct {
	id       uuid.UUID
	nickname string
	joinedAt time.Time
	seq      uint64 // ordem de entrada, desempata joinedAt iguais
	ip       netip.Addr
	suspect  bool
	conn     Conn
	session  *Session
	// away: a conexão caiu sem sair de propósito; awayTimer tira da sala ao fim da tolerância.
	away      bool
	awayTimer clockwork.Timer
}

// Room é uma sala aberta em memória.
type Room struct {
	mgr *Manager

	mu         sync.Mutex
	lobby      lobby.Lobby
	members    map[uuid.UUID]*member
	granted    map[uuid.UUID]bool      // lista de liberação (modo permitted)
	blocked    map[uuid.UUID]bool      // lista de bloqueio (modo everyone)
	recentLeft map[uuid.UUID]time.Time // quem saiu sozinho, para a tolerância de reconexão
	streams    map[string]*stream
	byOwner    map[uuid.UUID]*stream
	graceTimer clockwork.Timer
	graceGen   int
	dead       bool
	joinSeq    uint64
}

func newRoom(m *Manager, l lobby.Lobby, perms, blocks []uuid.UUID) *Room {
	r := &Room{mgr: m, lobby: l, members: map[uuid.UUID]*member{}, granted: map[uuid.UUID]bool{},
		blocked: map[uuid.UUID]bool{}, recentLeft: map[uuid.UUID]time.Time{},
		streams: map[string]*stream{}, byOwner: map[uuid.UUID]*stream{}}
	for _, id := range perms {
		r.granted[id] = true
	}
	for _, id := range blocks {
		r.blocked[id] = true
	}
	return r
}

// Session é a presença de um dispositivo numa sala.
type Session struct {
	room *Room
	id   uuid.UUID
	left bool
}

// MemberID devolve o ID (UUID do dispositivo) do membro.
func (s *Session) MemberID() string { return s.id.String() }

// Leave tira o membro da sala (saída de propósito). Pode ser chamado mais de uma vez.
func (s *Session) Leave() {
	s.room.leave(s)
}

// Disconnect: a conexão caiu sem o membro sair de propósito (refresh, rede).
// Com tolerância, ele fica na sala por Options.MemberGrace esperando voltar;
// o que dependia da página (transmissão do navegador, assinaturas) acaba já.
func (s *Session) Disconnect() {
	s.room.disconnect(s)
}

func (r *Room) isOwner(id uuid.UUID) bool {
	return r.lobby.OwnerDeviceID != nil && *r.lobby.OwnerDeviceID == id
}

// canShare: o dono sempre; no modo "todos", quem não está bloqueado; no modo
// "só quem tem permissão", quem foi liberado. As duas listas sobrevivem à troca de modo.
func (r *Room) canShare(id uuid.UUID) bool {
	if r.isOwner(id) {
		return true
	}
	if r.lobby.SharePolicy == lobby.PolicyEveryone {
		return !r.blocked[id]
	}
	return r.granted[id]
}

// busyLocked devolve quem já transmite (ou está começando a transmitir) na
// sala, se não for self. Só cabe uma transmissão por sala.
func (r *Room) busyLocked(self uuid.UUID, onlyReady bool) *member {
	for id, st := range r.byOwner {
		if id == self || (onlyReady && !st.ready) {
			continue
		}
		if m := r.members[id]; m != nil {
			return m
		}
		return &member{id: id, nickname: "Alguém"}
	}
	return nil
}

func roomBusyErr(m *member) *protocol.Error {
	return protocol.NewError(protocol.ErrRoomBusy, m.nickname+" já está transmitindo.").WithRef(protocol.RefPublish)
}

func (r *Room) view(m *member, viewer uuid.UUID) protocol.Member {
	return protocol.Member{
		ID:              m.id.String(),
		Nickname:        m.nickname,
		IsOwner:         r.isOwner(m.id),
		CanShare:        r.canShare(m.id),
		JoinedAt:        m.joinedAt,
		SuspectedEvader: m.suspect && r.isOwner(viewer),
	}
}

func (r *Room) lobbyInfo() protocol.LobbyInfo {
	return protocol.LobbyInfo{
		Code:        r.lobby.Code,
		Name:        r.lobby.Name,
		HasPassword: r.lobby.PasswordHash != nil,
		SharePolicy: r.lobby.SharePolicy,
		MaxMembers:  r.lobby.MaxMembers,
	}
}

func (r *Room) sortedMembers() []*member {
	ms := make([]*member, 0, len(r.members))
	for _, m := range r.members {
		ms = append(ms, m)
	}
	sort.Slice(ms, func(i, j int) bool {
		if !ms[i].joinedAt.Equal(ms[j].joinedAt) {
			return ms[i].joinedAt.Before(ms[j].joinedAt)
		}
		return ms[i].seq < ms[j].seq
	})
	return ms
}

// broadcastMember envia um evento sobre m para todos exceto skip, respeitando a
// visibilidade por espectador.
func (r *Room) broadcastMember(typ string, m *member, skip uuid.UUID) {
	for _, to := range r.members {
		if to.id == skip {
			continue
		}
		to.conn.Send(protocol.Make(typ, r.view(m, to.id)))
	}
}

func (r *Room) broadcast(env protocol.Envelope, skip uuid.UUID) {
	for _, to := range r.members {
		if to.id != skip {
			to.conn.Send(env)
		}
	}
}

func (r *Room) uniqueNickname(nick string, self uuid.UUID) string {
	taken := func(n string) bool {
		for _, m := range r.members {
			if m.id != self && m.nickname == n {
				return true
			}
		}
		return false
	}
	if !taken(nick) {
		return nick
	}
	for i := 2; ; i++ {
		if c := fmt.Sprintf("%s (%d)", nick, i); !taken(c) {
			return c
		}
	}
}

func (r *Room) enter(p JoinParams, flagged bool) (*Session, *protocol.Error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.dead {
		return nil, errNotFound
	}
	existing := r.members[p.DeviceID]
	if existing == nil && len(r.members) >= r.lobby.MaxMembers {
		return nil, protocol.NewError(protocol.ErrLobbyFull, "A sala está cheia.")
	}
	nick, err := lobby.NormalizeNickname(p.Nickname)
	if err != nil {
		return nil, protocol.NewError(protocol.ErrInvalidRequest, "Nickname inválido (1 a 24 caracteres).")
	}
	nick = r.uniqueNickname(nick, p.DeviceID)

	s := &Session{room: r, id: p.DeviceID}
	r.joinSeq++
	m := &member{id: p.DeviceID, nickname: nick, joinedAt: r.mgr.clock.Now(), seq: r.joinSeq, ip: p.IP, suspect: flagged, conn: p.Conn, session: s}
	if existing != nil {
		m.joinedAt, m.seq = existing.joinedAt, existing.seq
		// A transmissão do app não depende da aba; a do navegador morre com ela.
		if st := r.byOwner[existing.id]; st != nil && st.pub == nil {
			r.endStreamLocked(st, protocol.ReasonReplaced)
		}
		r.removeWatchesOfLocked(existing.id)
		stopAway(existing)
		if !existing.away {
			existing.session.left = true
			existing.conn.Send(protocol.Make(protocol.TypeRemoved, protocol.Removed{Reason: protocol.ReasonReplaced}))
			existing.conn.Close(protocol.ReasonReplaced)
		}
	}
	r.members[m.id] = m
	r.stopGraceLocked()

	members := make([]protocol.Member, 0, len(r.members))
	for _, x := range r.sortedMembers() {
		members = append(members, r.view(x, m.id))
	}
	m.conn.Send(protocol.Make(protocol.TypeRoomState, protocol.RoomState{Lobby: r.lobbyInfo(), You: m.id.String(), Members: members, Streams: r.streamsInfoLocked()}))
	if apps := r.mgr.opts.Apps; apps != nil {
		m.conn.Send(protocol.Make(protocol.TypeAppStatus, apps.Status(m.id)))
	}
	r.sendPreviewsLocked(m.conn)
	r.changedLocked(m.id)
	if existing != nil {
		r.broadcastMember(protocol.TypeMemberUpdated, m, m.id)
	} else {
		r.broadcastMember(protocol.TypeMemberJoined, m, m.id)
	}
	return s, nil
}

func (r *Room) leave(s *Session) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if s.left {
		return
	}
	s.left = true
	m := r.members[s.id]
	if m == nil || m.session != s {
		return
	}
	r.removeLocked(m, protocol.ReasonLeft)
}

func (r *Room) disconnect(s *Session) {
	r.mu.Lock()
	defer r.mu.Unlock()
	grace := r.mgr.opts.MemberGrace
	m := r.members[s.id]
	if s.left || m == nil || m.session != s || grace <= 0 {
		r.mu.Unlock()
		r.leave(s)
		r.mu.Lock()
		return
	}
	s.left = true
	m.away = true
	if st := r.byOwner[m.id]; st != nil && st.pub == nil {
		r.endStreamLocked(st, protocol.ReasonLeft)
	}
	r.removeWatchesOfLocked(m.id)
	m.awayTimer = r.mgr.clock.AfterFunc(grace, func() { r.awayExpired(m) })
}

// awayExpired: acabou a tolerância e o membro não voltou.
func (r *Room) awayExpired(m *member) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if cur := r.members[m.id]; cur == m && m.away && !r.dead {
		r.removeLocked(m, protocol.ReasonLeft)
	}
}

func stopAway(m *member) {
	if m.awayTimer != nil {
		m.awayTimer.Stop()
		m.awayTimer = nil
	}
}

// removeLocked tira m da sala, avisa os outros e cuida de dono e tolerância.
func (r *Room) removeLocked(m *member, reason string) {
	stopAway(m)
	if st := r.byOwner[m.id]; st != nil {
		r.endStreamLocked(st, reason)
	}
	delete(r.members, m.id)
	r.removeWatchesOfLocked(m.id)
	r.changedLocked(m.id)
	if reason == protocol.ReasonLeft {
		now := r.mgr.clock.Now()
		for id, t := range r.recentLeft {
			if now.Sub(t) >= r.mgr.opts.EmptyGrace {
				delete(r.recentLeft, id)
			}
		}
		r.recentLeft[m.id] = now
	}
	r.broadcast(protocol.Make(protocol.TypeMemberLeft, protocol.MemberLeft{MemberID: m.id.String(), Reason: reason}), uuid.Nil)

	if len(r.members) == 0 {
		r.startGraceLocked()
		return
	}
	if r.isOwner(m.id) {
		r.setOwnerLocked(r.sortedMembers()[0].id)
	}
}

// setOwnerLocked troca o dono, grava no banco e avisa todos.
func (r *Room) setOwnerLocked(newOwner uuid.UUID) {
	prev := r.lobby.OwnerDeviceID
	if err := r.mgr.store.SetOwner(context.Background(), r.lobby.ID, newOwner); err != nil {
		internalErr(err)
	}
	o := newOwner
	r.lobby.OwnerDeviceID = &o
	r.broadcast(protocol.Make(protocol.TypeOwnerChanged, protocol.OwnerChanged{MemberID: newOwner.String()}), uuid.Nil)
	r.changedLocked(newOwner) // canShare depende de ser dono
	if prev != nil {
		r.changedLocked(*prev)
	}
	if prev != nil {
		if pm := r.members[*prev]; pm != nil {
			r.broadcastMember(protocol.TypeMemberUpdated, pm, uuid.Nil)
		}
	}
	if nm := r.members[newOwner]; nm != nil {
		r.broadcastMember(protocol.TypeMemberUpdated, nm, uuid.Nil)
		// O novo dono passa a ver quem é suspeito.
		for _, x := range r.members {
			if x.suspect && x.id != newOwner {
				nm.conn.Send(protocol.Make(protocol.TypeMemberUpdated, r.view(x, newOwner)))
			}
		}
	}
}

func (r *Room) startGraceLocked() {
	r.stopGraceLocked()
	r.graceGen++
	gen := r.graceGen
	r.graceTimer = r.mgr.clock.AfterFunc(r.mgr.opts.EmptyGrace, func() { r.expire(gen) })
}

func (r *Room) stopGraceLocked() {
	if r.graceTimer != nil {
		r.graceTimer.Stop()
		r.graceTimer = nil
	}
	r.graceGen++
}

func (r *Room) expire(gen int) {
	r.mu.Lock()
	if r.dead || gen != r.graceGen || len(r.members) > 0 {
		r.mu.Unlock()
		return
	}
	r.dead = true
	id := r.lobby.ID
	r.mu.Unlock()

	if err := r.mgr.store.SoftDelete(context.Background(), id); err != nil {
		internalErr(err)
	}
	r.mgr.forget(r)
}

// reconnectingLocked diz se o dispositivo ainda é membro ou saiu há menos que a
// tolerância; nesses casos a senha (talvez trocada depois) não é exigida.
func (r *Room) reconnectingLocked(id uuid.UUID) bool {
	if r.members[id] != nil {
		return true
	}
	t, ok := r.recentLeft[id]
	return ok && r.mgr.clock.Now().Sub(t) < r.mgr.opts.EmptyGrace
}
