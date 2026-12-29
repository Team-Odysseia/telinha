package room

import (
	"context"
	"encoding/json"
	"log/slog"

	"github.com/google/uuid"

	"github.com/Team-Odysseia/telinha/apps/server/internal/protocol"
)

// Mensagens do navegador sobre o app pareado.
var browserAppTypes = map[string]bool{
	protocol.TypeCreatePairingCode: true,
	protocol.TypeStreamRequest:     true,
	protocol.TypeUnpairApp:         true,
}

var (
	errAppOffline = protocol.NewError(protocol.ErrAppOffline, "O app do Telinha não está aberto neste computador.").WithRef(protocol.RefPublish)
	errNotInLobby = protocol.NewError(protocol.ErrNotInLobby, "Entre numa sala pelo navegador.")
)

// replyTo escolhe para onde vão as respostas de publicação.
func replyTo(out Conn, m *member) Conn {
	if out != nil {
		return out
	}
	return m.conn
}

// changedLocked avisa os apps que a presença do dispositivo mudou.
func (r *Room) changedLocked(id uuid.UUID) {
	if apps := r.mgr.opts.Apps; apps != nil {
		apps.Changed(id)
	}
}

// changedAllLocked avisa os apps de todos os membros (quem transmite mudou).
func (r *Room) changedAllLocked() {
	for id := range r.members {
		r.changedLocked(id)
	}
}

func (s *Session) handleAppRequest(ctx context.Context, env protocol.Envelope) *protocol.Error {
	r := s.room
	apps := r.mgr.opts.Apps
	if apps == nil {
		return errAppOffline
	}
	r.mu.Lock()
	active := r.activeLocked(s) != nil
	canShare := r.canShare(s.id)
	busy := r.busyLocked(s.id, false)
	code := r.lobby.Code
	m := r.members[s.id]
	r.mu.Unlock()
	if !active {
		return errInvalid
	}
	switch env.Type {
	case protocol.TypeCreatePairingCode:
		c, exp, err := apps.PairingCode(s.id)
		if err != nil {
			return protocol.NewError(protocol.ErrRateLimited, "Muitos códigos em pouco tempo. Espere um minuto.")
		}
		m.conn.Send(protocol.Make(protocol.TypePairingCode, protocol.PairingCode{Code: c, ExpiresAt: exp}))
	case protocol.TypeStreamRequest:
		if !canShare {
			return protocol.NewError(protocol.ErrShareForbidden, "Você não tem permissão para transmitir nesta sala.").WithRef(protocol.RefPublish)
		}
		if busy != nil {
			return roomBusyErr(busy)
		}
		if r.mgr.budgetLocked() {
			return errBudgetLocked.WithRef(protocol.RefPublish)
		}
		if !apps.RequestStream(s.id, code) {
			return errAppOffline
		}
	case protocol.TypeUnpairApp:
		if err := apps.Unpair(ctx, s.id); err != nil {
			return internalErr(err)
		}
	}
	return nil
}

type presence struct {
	r *Room
	s *Session
	m *member
}

// presencesOf lista as salas em que o dispositivo está (pode ter várias abas).
func (m *Manager) presencesOf(id uuid.UUID) []presence {
	m.mu.Lock()
	rooms := make([]*Room, 0, len(m.rooms))
	for _, r := range m.rooms {
		rooms = append(rooms, r)
	}
	m.mu.Unlock()
	var out []presence
	for _, r := range rooms {
		r.mu.Lock()
		if mem := r.members[id]; mem != nil {
			out = append(out, presence{r, mem.session, mem})
		}
		r.mu.Unlock()
	}
	return out
}

// sessionOf escolhe a sala em que o dispositivo entrou por último.
func (m *Manager) sessionOf(id uuid.UUID) (*Room, *Session) {
	var best *presence
	for _, p := range m.presencesOf(id) {
		if best == nil || p.m.joinedAt.After(best.m.joinedAt) {
			b := p
			best = &b
		}
	}
	if best == nil {
		return nil, nil
	}
	return best.r, best.s
}

// sessionIn acha a presença do dispositivo na sala de código code.
func (m *Manager) sessionIn(id uuid.UUID, code string) (*Room, *Session) {
	for _, p := range m.presencesOf(id) {
		if p.r.lobby.Code == code {
			return p.r, p.s
		}
	}
	return nil, nil
}

// publishedBy acha a sala em que a conexão out publica a transmissão de id.
func (m *Manager) publishedBy(id uuid.UUID, out Conn) (*Room, *Session) {
	for _, p := range m.presencesOf(id) {
		p.r.mu.Lock()
		st := p.r.byOwner[id]
		mine := st != nil && st.pub == out
		p.r.mu.Unlock()
		if mine {
			return p.r, p.s
		}
	}
	return nil, nil
}

// AppMedia trata uma mensagem de transmissão vinda do app pareado ao
// dispositivo id. stream_start vai para a sala pedida (lobbyCode) ou, sem
// ela, para a última em que o navegador entrou.
func (m *Manager) AppMedia(ctx context.Context, id uuid.UUID, out Conn, env protocol.Envelope) *protocol.Error {
	ref := protocol.RefPublish
	if env.Type == protocol.TypeICERequest {
		ref = protocol.RefICE
	}
	var s *Session
	switch env.Type {
	case protocol.TypeICERequest:
		_, s = m.sessionOf(id)
	case protocol.TypeStreamStart:
		var req protocol.StreamStart
		_ = json.Unmarshal(env.Payload, &req)
		if req.LobbyCode != "" {
			_, s = m.sessionIn(id, req.LobbyCode)
		} else {
			_, s = m.sessionOf(id)
		}
	case protocol.TypeStreamReady, protocol.TypeStreamStop:
		if _, s = m.publishedBy(id, out); s == nil {
			return errStreamNotFound.WithRef(protocol.RefPublish)
		}
	case protocol.TypeStreamPreviewSend, protocol.TypeLowLayerAck:
		// Sem ref: uma foto atrasada da transmissão anterior não pode
		// derrubar um stream_start que o app esteja esperando.
		if _, s = m.publishedBy(id, out); s == nil {
			return errStreamNotFound
		}
	default:
		return errInvalid
	}
	if s == nil {
		return errNotInLobby.WithRef(ref)
	}
	switch env.Type {
	case protocol.TypeICERequest:
		return s.iceRequest(ctx, out)
	case protocol.TypeStreamStart:
		return s.streamStart(ctx, env.Payload, out)
	case protocol.TypeStreamReady:
		return s.streamReady()
	case protocol.TypeStreamPreviewSend:
		return s.streamPreview(env.Payload, out)
	case protocol.TypeLowLayerAck:
		return s.lowLayerAck(ctx, env.Payload, out)
	default:
		return s.streamStop()
	}
}

// PresenceOf devolve a sala em que o dispositivo está (nil: nenhuma).
func (m *Manager) PresenceOf(id uuid.UUID) *protocol.AppLobby {
	r, s := m.sessionOf(id)
	if r == nil {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	mem := r.activeLocked(s)
	if mem == nil {
		return nil
	}
	al := &protocol.AppLobby{
		Code: r.lobby.Code, Name: r.lobby.Name, Nickname: mem.nickname,
		CanShare: r.canShare(id), Streaming: r.byOwner[id] != nil,
	}
	if other := r.busyLocked(id, true); other != nil {
		al.BusyBy = other.nickname
	}
	return al
}

// NotifyAppStatus avisa as abas do dispositivo que o app conectou (e em que
// versão) ou caiu.
func (m *Manager) NotifyAppStatus(id uuid.UUID, st protocol.AppStatus) {
	for _, p := range m.presencesOf(id) {
		p.r.mu.Lock()
		if mem := p.r.activeLocked(p.s); mem != nil {
			mem.conn.Send(protocol.Make(protocol.TypeAppStatus, st))
		}
		p.r.mu.Unlock()
	}
}

// AppDisconnected encerra a transmissão que a conexão out publicava.
func (m *Manager) AppDisconnected(id uuid.UUID, out Conn) {
	r, _ := m.publishedBy(id, out)
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if st := r.byOwner[id]; st != nil && st.pub == out {
		slog.Info("app desconectou: encerrando a transmissão", "device", id)
		r.endStreamLocked(st, protocol.ReasonStopped)
	}
}
