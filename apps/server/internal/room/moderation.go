package room

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"

	"github.com/Team-Odysseia/telinha/apps/server/internal/lobby"
	"github.com/Team-Odysseia/telinha/apps/server/internal/protocol"
)

var (
	errInvalid   = protocol.NewError(protocol.ErrInvalidRequest, "Pedido inválido.")
	errForbidden = protocol.NewError(protocol.ErrForbidden, "Só o dono da sala pode fazer isso.")
)

// hashPassword é uma variável para os testes conferirem quando o argon2 roda.
var hashPassword = lobby.HashPassword

var ownerOnly = map[string]bool{
	protocol.TypeKick:           true,
	protocol.TypeBan:            true,
	protocol.TypeTransferOwner:  true,
	protocol.TypeSetSharePolicy: true,
	protocol.TypeGrantShare:     true,
	protocol.TypeRevokeShare:    true,
	protocol.TypeBlockShare:     true,
	protocol.TypeUnblockShare:   true,
	protocol.TypeSetPassword:    true,
	protocol.TypeEndStream:      true,
}

// Handle trata uma mensagem do cliente já dentro da sala.
func (s *Session) Handle(ctx context.Context, env protocol.Envelope) *protocol.Error {
	r := s.room
	// A conexão já caiu (o que sobrou na fila de mídia): a página não age mais.
	// Na tolerância de reconexão só o app pareado segue agindo (AppMedia).
	r.mu.Lock()
	left := s.left
	r.mu.Unlock()
	if left {
		return nil
	}
	if mediaTypes[env.Type] || env.Type == protocol.TypeStreamPreviewSend {
		return s.handleMedia(ctx, env)
	}
	if browserAppTypes[env.Type] {
		return s.handleAppRequest(ctx, env)
	}
	if !ownerOnly[env.Type] {
		return protocol.NewError(protocol.ErrInvalidRequest, "Mensagem desconhecida.")
	}

	// A senha é calculada fora do lock (argon2 é caro), mas só depois de
	// confirmar que quem pede é o dono.
	var newHash *string
	if env.Type == protocol.TypeSetPassword {
		r.mu.Lock()
		perr := r.checkOwnerLocked(s)
		r.mu.Unlock()
		if perr != nil {
			return perr
		}
		var req protocol.SetPasswordRequest
		if json.Unmarshal(env.Payload, &req) != nil {
			return errInvalid
		}
		if req.Password != nil {
			if lobby.ValidatePassword(*req.Password) != nil {
				return protocol.NewError(protocol.ErrInvalidRequest, "Senha inválida (1 a 64 caracteres).")
			}
			h, err := hashPassword(*req.Password)
			if err != nil {
				return internalErr(err)
			}
			newHash = &h
		}
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	if perr := r.checkOwnerLocked(s); perr != nil {
		return perr
	}

	switch env.Type {
	case protocol.TypeKick, protocol.TypeBan, protocol.TypeTransferOwner:
		tgt, perr := r.targetLocked(env.Payload)
		if perr != nil {
			return perr
		}
		if tgt.id == s.id {
			return errInvalid
		}
		switch env.Type {
		case protocol.TypeKick:
			r.ejectLocked(tgt, protocol.ReasonKicked)
		case protocol.TypeBan:
			if err := r.mgr.store.AddLobbyBan(ctx, r.lobby.ID, tgt.id, tgt.ip, s.id); err != nil {
				return internalErr(err)
			}
			r.ejectLocked(tgt, protocol.ReasonBanned)
		case protocol.TypeTransferOwner:
			r.setOwnerLocked(tgt.id)
			r.enforceShareLocked()
		}

	case protocol.TypeEndStream:
		tgt, perr := r.targetLocked(env.Payload)
		if perr != nil {
			return perr
		}
		st := r.byOwner[tgt.id]
		if st == nil {
			return errStreamNotFound
		}
		r.endStreamLocked(st, protocol.ReasonEndedByOwner)

	case protocol.TypeGrantShare, protocol.TypeRevokeShare:
		tgt, perr := r.targetLocked(env.Payload)
		if perr != nil {
			return perr
		}
		if env.Type == protocol.TypeGrantShare {
			if err := r.mgr.store.GrantShare(ctx, r.lobby.ID, tgt.id, s.id); err != nil {
				return internalErr(err)
			}
			r.granted[tgt.id] = true
		} else {
			if err := r.mgr.store.RevokeShare(ctx, r.lobby.ID, tgt.id); err != nil {
				return internalErr(err)
			}
			delete(r.granted, tgt.id)
		}
		r.broadcastMember(protocol.TypeMemberUpdated, tgt, uuid.Nil)
		r.enforceShareLocked()
		r.changedLocked(tgt.id)

	case protocol.TypeBlockShare, protocol.TypeUnblockShare:
		tgt, perr := r.targetLocked(env.Payload)
		if perr != nil {
			return perr
		}
		if tgt.id == s.id {
			return errInvalid
		}
		if env.Type == protocol.TypeBlockShare {
			if err := r.mgr.store.BlockShare(ctx, r.lobby.ID, tgt.id, s.id); err != nil {
				return internalErr(err)
			}
			r.blocked[tgt.id] = true
		} else {
			if err := r.mgr.store.UnblockShare(ctx, r.lobby.ID, tgt.id); err != nil {
				return internalErr(err)
			}
			delete(r.blocked, tgt.id)
		}
		r.broadcastMember(protocol.TypeMemberUpdated, tgt, uuid.Nil)
		r.enforceShareLocked()
		r.changedLocked(tgt.id)

	case protocol.TypeSetSharePolicy:
		var req protocol.SetSharePolicyRequest
		if json.Unmarshal(env.Payload, &req) != nil ||
			(req.Policy != lobby.PolicyEveryone && req.Policy != lobby.PolicyPermitted) {
			return errInvalid
		}
		if err := r.mgr.store.SetSharePolicy(ctx, r.lobby.ID, req.Policy); err != nil {
			return internalErr(err)
		}
		before := map[uuid.UUID]bool{}
		for id := range r.members {
			before[id] = r.canShare(id)
		}
		r.lobby.SharePolicy = req.Policy
		r.broadcast(protocol.Make(protocol.TypeLobbyUpdated, r.lobbyInfo()), uuid.Nil)
		for id, m := range r.members {
			if r.canShare(id) != before[id] {
				r.broadcastMember(protocol.TypeMemberUpdated, m, uuid.Nil)
			}
		}
		r.enforceShareLocked()
		for id := range r.members {
			r.changedLocked(id)
		}

	case protocol.TypeSetPassword:
		if err := r.mgr.store.SetPasswordHash(ctx, r.lobby.ID, newHash); err != nil {
			return internalErr(err)
		}
		r.lobby.PasswordHash = newHash
		r.broadcast(protocol.Make(protocol.TypeLobbyUpdated, r.lobbyInfo()), uuid.Nil)
	}
	return nil
}

// targetLocked decodifica {memberId} e devolve o membro presente.
func (r *Room) targetLocked(payload json.RawMessage) (*member, *protocol.Error) {
	var req protocol.TargetRequest
	if json.Unmarshal(payload, &req) != nil {
		return nil, errInvalid
	}
	id, err := uuid.Parse(req.MemberID)
	if err != nil {
		return nil, errInvalid
	}
	m := r.members[id]
	if m == nil {
		return nil, protocol.NewError(protocol.ErrInvalidRequest, "Essa pessoa não está na sala.")
	}
	return m, nil
}

// ejectLocked tira o membro da sala por expulsão ou ban.
func (r *Room) ejectLocked(m *member, reason string) {
	m.session.left = true
	m.conn.Send(protocol.Make(protocol.TypeRemoved, protocol.Removed{Reason: reason}))
	m.conn.Close(reason)
	r.removeLocked(m, reason)
}

// checkOwnerLocked confirma que a sessão ainda está na sala e é do dono.
func (r *Room) checkOwnerLocked(s *Session) *protocol.Error {
	if s.left || r.members[s.id] == nil || r.members[s.id].session != s {
		return errInvalid
	}
	if !r.isOwner(s.id) {
		return errForbidden
	}
	return nil
}
