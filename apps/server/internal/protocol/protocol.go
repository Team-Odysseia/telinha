// Package protocol define as mensagens trocadas pelo WebSocket das salas.
// É a fonte dos tipos TypeScript gerados pelo tygo (@telinha/protocol).
package protocol

import (
	"encoding/json"
	"time"
)

// Envelope é o formato de toda mensagem: {"type": ..., "payload": ...}.
type Envelope struct {
	Type    string          `json:"type"`
	Payload json.RawMessage `json:"payload,omitempty"`
}

// Tipos de mensagem enviados pelo cliente.
const (
	TypeJoin           = "join"
	TypeKick           = "kick"
	TypeBan            = "ban"
	TypeTransferOwner  = "transfer_owner"
	TypeSetSharePolicy = "set_share_policy"
	TypeGrantShare     = "grant_share"
	TypeRevokeShare    = "revoke_share"
	TypeSetPassword    = "set_password"
)

// Tipos de mensagem enviados pelo servidor.
const (
	TypeRoomState     = "room_state"
	TypeMemberJoined  = "member_joined"
	TypeMemberLeft    = "member_left"
	TypeMemberUpdated = "member_updated"
	TypeOwnerChanged  = "owner_changed"
	TypeLobbyUpdated  = "lobby_updated"
	TypeRemoved       = "removed"
	TypeError         = "error"
)

// Códigos de erro.
const (
	ErrLobbyNotFound    = "lobby_not_found"
	ErrBanned           = "banned"
	ErrPasswordRequired = "password_required"
	ErrWrongPassword    = "wrong_password"
	ErrLobbyFull        = "lobby_full"
	ErrForbidden        = "forbidden"
	ErrRateLimited      = "rate_limited"
	ErrInvalidRequest   = "invalid_request"
	ErrInternal         = "internal"
)

// Motivos de saída/remoção.
const (
	ReasonLeft     = "left"
	ReasonKicked   = "kicked"
	ReasonBanned   = "banned"
	ReasonReplaced = "replaced"
)

// JoinRequest é a primeira mensagem do cliente.
type JoinRequest struct {
	LobbyCode   string  `json:"lobbyCode"`
	Nickname    string  `json:"nickname"`
	DeviceToken string  `json:"deviceToken"`
	Password    *string `json:"password,omitempty"`
}

// TargetRequest aponta para um membro (kick, ban, transfer_owner, grant/revoke_share).
type TargetRequest struct {
	MemberID string `json:"memberId"`
}

// SetSharePolicyRequest muda quem pode transmitir.
type SetSharePolicyRequest struct {
	Policy string `json:"policy"`
}

// SetPasswordRequest define, troca ou (com null) remove a senha.
type SetPasswordRequest struct {
	Password *string `json:"password"`
}

// LobbyInfo descreve a sala.
type LobbyInfo struct {
	Code        string `json:"code"`
	Name        string `json:"name"`
	HasPassword bool   `json:"hasPassword"`
	SharePolicy string `json:"sharePolicy"`
	MaxMembers  int    `json:"maxMembers"`
}

// Member é um membro presente na sala. ID é o UUID do dispositivo.
type Member struct {
	ID              string    `json:"id"`
	Nickname        string    `json:"nickname"`
	IsOwner         bool      `json:"isOwner"`
	CanShare        bool      `json:"canShare"`
	JoinedAt        time.Time `json:"joinedAt"`
	SuspectedEvader bool      `json:"suspectedEvader,omitempty"`
}

// RoomState é enviado a quem acabou de entrar.
type RoomState struct {
	Lobby   LobbyInfo `json:"lobby"`
	You     string    `json:"you"`
	Members []Member  `json:"members"`
}

// MemberLeft avisa que alguém saiu.
type MemberLeft struct {
	MemberID string `json:"memberId"`
	Reason   string `json:"reason"`
}

// OwnerChanged avisa o novo dono.
type OwnerChanged struct {
	MemberID string `json:"memberId"`
}

// Removed é enviado a quem foi tirado da sala.
type Removed struct {
	Reason string `json:"reason"`
}

// Error descreve uma falha.
type Error struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (e *Error) Error() string { return e.Code + ": " + e.Message }

// NewError cria um erro de protocolo.
func NewError(code, message string) *Error { return &Error{Code: code, Message: message} }

// Make monta um envelope com o payload serializado.
func Make(typ string, payload any) Envelope {
	if payload == nil {
		return Envelope{Type: typ}
	}
	b, err := json.Marshal(payload)
	if err != nil {
		panic(err)
	}
	return Envelope{Type: typ, Payload: b}
}
