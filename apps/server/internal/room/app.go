package room

import (
	"context"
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

func (s *Session) handleAppRequest(ctx context.Context, env protocol.Envelope) *protocol.Error {
	r := s.room
	apps := r.mgr.opts.Apps
	if apps == nil {
		return errAppOffline
	}
	r.mu.Lock()
	active := r.activeLocked(s) != nil
	canShare := r.canShare(s.id)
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

// sessionOf acha a presença ativa do dispositivo em alguma sala.
func (m *Manager) sessionOf(id uuid.UUID) (*Room, *Session) {
	m.mu.Lock()
	rooms := make([]*Room, 0, len(m.rooms))
	for _, r := range m.rooms {
		rooms = append(rooms, r)
	}
	m.mu.Unlock()
	for _, r := range rooms {
		r.mu.Lock()
		mem := r.members[id]
		r.mu.Unlock()
		if mem != nil {
			return r, mem.session
		}
	}
	return nil, nil
}

// AppMedia trata uma mensagem de transmissão vinda do app pareado ao
// dispositivo id: ela vale na sala em que o navegador está.
func (m *Manager) AppMedia(ctx context.Context, id uuid.UUID, out Conn, env protocol.Envelope) *protocol.Error {
	ref := protocol.RefPublish
	if env.Type == protocol.TypeICERequest {
		ref = protocol.RefICE
	}
	switch env.Type {
	case protocol.TypeICERequest, protocol.TypeStreamStart, protocol.TypeStreamReady, protocol.TypeStreamStop:
	default:
		return errInvalid
	}
	_, s := m.sessionOf(id)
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
	return &protocol.AppLobby{
		Code: r.lobby.Code, Name: r.lobby.Name, Nickname: mem.nickname,
		CanShare: r.canShare(id), Streaming: r.byOwner[id] != nil,
	}
}

// NotifyAppStatus avisa o navegador do dispositivo que o app conectou ou caiu.
func (m *Manager) NotifyAppStatus(id uuid.UUID, online bool) {
	r, s := m.sessionOf(id)
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if mem := r.activeLocked(s); mem != nil {
		mem.conn.Send(protocol.Make(protocol.TypeAppStatus, protocol.AppStatus{Online: online}))
	}
}

// AppDisconnected encerra a transmissão que a conexão out publicava.
func (m *Manager) AppDisconnected(id uuid.UUID, out Conn) {
	r, _ := m.sessionOf(id)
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
