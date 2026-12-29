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
	TypeBlockShare     = "block_share"   // modo "todos": tira a pessoa da transmissão
	TypeUnblockShare   = "unblock_share" // desfaz o block_share
	TypeSetPassword    = "set_password"

	TypeICERequest  = "ice_request"
	TypeStreamStart = "stream_start"
	TypeStreamReady = "stream_ready"
	TypeStreamStop  = "stream_stop"
	TypeWatch       = "watch"
	TypeWatchAnswer = "watch_answer"
	TypeSetLayer    = "set_layer"
	TypeUnwatch     = "unwatch"
	TypeEndStream   = "end_stream" // só o dono; payload TargetRequest
	TypeUsageReport = "usage_report"

	// Pareamento com o app desktop (navegador → servidor).
	TypeCreatePairingCode = "create_pairing_code"
	TypeStreamRequest     = "stream_request" // também servidor → app: {lobbyCode}
	TypeUnpairApp         = "unpair_app"

	// App desktop → servidor (WebSocket /ws/app).
	TypeAppHello = "app_hello"

	// Publicador (app ou navegador do dono) → servidor.
	TypeStreamPreviewSend = "stream_preview_send" // foto da transmissão a cada ~3 s
	TypeLowLayerAck       = "low_layer_ack"       // camada 360p ligada/desligada
)

// ProtocolVersion sobe a cada mudança incompatível nas mensagens. Site, app e
// servidor precisam concordar (o app e o site avisam quando não concordam).
const ProtocolVersion = 2

// Limites da prévia da transmissão.
const (
	PreviewPrefix   = "data:image/jpeg;base64,"
	PreviewMaxBytes = 48 * 1024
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

	TypeICEServers    = "ice_servers"
	TypeStreamAnswer  = "stream_answer"
	TypeStreamStarted = "stream_started"
	TypeStreamEnded   = "stream_ended"
	TypeStreamViewers = "stream_viewers"
	TypeWatchOffer    = "watch_offer"
	TypeWatchReady    = "watch_ready"
	TypeWatchEnded    = "watch_ended"

	TypeStreamIdleWarning = "stream_idle_warning"
	TypeStreamPreview     = "stream_preview" // → sala (inclusive o dono)
	TypeLowLayer          = "low_layer"      // → publicador: ligue/desligue a camada 360p

	TypePairingCode = "pairing_code" // → navegador
	TypeAppStatus   = "app_status"   // → navegador
	TypeAppState    = "app_state"    // → app
)

// Camadas de vídeo (simulcast).
const (
	LayerHigh = "high" // 720p
	LayerLow  = "low"  // 360p
)

// Refs de erros que não são de uma transmissão específica.
const (
	RefPublish = "publish" // publicação
	RefICE     = "ice"     // ice_request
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

	ErrPublishDisabled  = "publish_disabled"
	ErrAlreadyStreaming = "already_streaming"
	ErrShareForbidden   = "share_forbidden"
	ErrStreamNotFound   = "stream_not_found"
	ErrMediaUnavailable = "media_unavailable"
	ErrBudgetLocked     = "budget_locked"
	ErrRoomBusy         = "room_busy" // já tem alguém transmitindo na sala

	ErrAppOffline   = "app_offline"
	ErrNotInLobby   = "not_in_lobby"
	ErrUnauthorized = "unauthorized"
)

// Motivos de saída/remoção.
const (
	ReasonLeft     = "left"
	ReasonKicked   = "kicked"
	ReasonBanned   = "banned"
	ReasonReplaced = "replaced"
	ReasonDeleted  = "deleted" // sala apagada pelo admin

	// Motivos de fim de transmissão (além dos acima).
	ReasonStopped           = "stopped"
	ReasonEndedByOwner      = "ended_by_owner"
	ReasonPermissionRevoked = "permission_revoked"
	ReasonFailed            = "failed"
	ReasonBudgetLocked      = "budget_locked"
	ReasonIdle              = "idle"
)

// JoinRequest é a primeira mensagem do cliente.
type JoinRequest struct {
	LobbyCode   string  `json:"lobbyCode"`
	Nickname    string  `json:"nickname"`
	DeviceToken string  `json:"deviceToken"`
	Password    *string `json:"password,omitempty"`
}

// TargetRequest aponta para um membro (kick, ban, transfer_owner,
// grant/revoke_share, block/unblock_share, end_stream).
type TargetRequest struct {
	MemberID string `json:"memberId"`
}

// SetSharePolicyRequest muda quem pode transmitir: "everyone" (lista de
// bloqueio) ou "permitted" (lista de liberação).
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
	Lobby   LobbyInfo    `json:"lobby"`
	You     string       `json:"you"`
	Members []Member     `json:"members"`
	Streams []StreamInfo `json:"streams"`
}

// StreamInfo descreve uma transmissão ativa (já pronta para assistir).
type StreamInfo struct {
	ID        string    `json:"id"`
	MemberID  string    `json:"memberId"`
	HasAudio  bool      `json:"hasAudio"`
	Viewers   int       `json:"viewers"`
	StartedAt time.Time `json:"startedAt"`
}

// ICEServer segue o formato de RTCIceServer.
type ICEServer struct {
	URLs       []string `json:"urls"`
	Username   string   `json:"username,omitempty"`
	Credential string   `json:"credential,omitempty"`
}

// ICEServers responde a ice_request.
type ICEServers struct {
	ICEServers []ICEServer `json:"iceServers"`
}

// StreamStart começa uma transmissão: oferta SDP com simulcast e os mids.
type StreamStart struct {
	Offer    string `json:"offer"`
	VideoMid string `json:"videoMid"`
	AudioMid string `json:"audioMid,omitempty"`
	// LobbyCode: sala em que o app transmite (o navegador pode estar em várias).
	LobbyCode string `json:"lobbyCode,omitempty"`
	// LowOnDemand: o publicador começa sem a camada 360p e a liga quando o
	// servidor manda low_layer. Falso (apps antigos): as duas sempre ligadas.
	LowOnDemand bool `json:"lowOnDemand,omitempty"`
}

// StreamPreviewSend é a foto da transmissão enviada pelo publicador:
// data URL JPEG (PreviewPrefix), até PreviewMaxBytes.
type StreamPreviewSend struct {
	Image string `json:"image"`
}

// StreamPreview repassa à sala a última foto de uma transmissão.
type StreamPreview struct {
	StreamID string `json:"streamId"`
	Image    string `json:"image"`
}

// LowLayer pede ao publicador que ligue ou desligue a camada 360p (rid "b").
// LowLayerAck confirma, depois que a mudança foi aplicada.
type LowLayer struct {
	Enabled bool `json:"enabled"`
}

// StreamAnswer devolve a resposta SDP da Cloudflare ao publicador.
type StreamAnswer struct {
	Answer string `json:"answer"`
}

// StreamEnded avisa que uma transmissão acabou.
type StreamEnded struct {
	StreamID string `json:"streamId"`
	Reason   string `json:"reason"`
}

// StreamViewers atualiza quantos assistem.
type StreamViewers struct {
	StreamID string `json:"streamId"`
	Viewers  int    `json:"viewers"`
}

// WatchRequest pede para assistir (ou trocar a camada de) uma transmissão.
type WatchRequest struct {
	StreamID string `json:"streamId"`
	Layer    string `json:"layer"`
}

// StreamRef aponta para uma transmissão (unwatch, watch_ready).
type StreamRef struct {
	StreamID string `json:"streamId"`
}

// WatchOffer traz a oferta SDP da Cloudflare para quem vai assistir.
type WatchOffer struct {
	StreamID string `json:"streamId"`
	Offer    string `json:"offer"`
}

// WatchAnswer é a resposta SDP de quem assiste.
type WatchAnswer struct {
	StreamID string `json:"streamId"`
	Answer   string `json:"answer"`
}

// StreamIdleWarning avisa quem transmite que ninguém está assistindo e que a
// transmissão vai parar em SecondsLeft segundos.
type StreamIdleWarning struct {
	StreamID    string `json:"streamId"`
	SecondsLeft int    `json:"secondsLeft"`
}

// UsageReport é o total de bytes recebidos (cumulativo) numa assinatura,
// reportado pelo site para a medição de consumo.
type UsageReport struct {
	StreamID string `json:"streamId"`
	Bytes    int64  `json:"bytes"`
}

// WatchEnded avisa quem assistia que a assinatura acabou.
type WatchEnded struct {
	StreamID string `json:"streamId"`
	Reason   string `json:"reason"`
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
	// Ref correlaciona falhas de mídia: o streamId, ou "publish".
	Ref string `json:"ref,omitempty"`
}

func (e *Error) Error() string { return e.Code + ": " + e.Message }

// NewError cria um erro de protocolo.
func NewError(code, message string) *Error { return &Error{Code: code, Message: message} }

// WithRef devolve uma cópia do erro com Ref.
func (e *Error) WithRef(ref string) *Error {
	c := *e
	c.Ref = ref
	return &c
}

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

// PairingCode é o código para parear o app (uso único).
type PairingCode struct {
	Code      string    `json:"code"`
	ExpiresAt time.Time `json:"expiresAt"`
}

// AppStatus diz ao navegador se o app pareado está conectado.
type AppStatus struct {
	Online bool `json:"online"`
	// Versão e protocolo do app conectado (vazios/zero: app antigo ou offline).
	Version  string `json:"version,omitempty"`
	Protocol int    `json:"protocol,omitempty"`
}

// AppHello autentica o app desktop e diz a versão dele.
type AppHello struct {
	Token    string `json:"token"`
	Version  string `json:"version,omitempty"`
	Protocol int    `json:"protocol,omitempty"`
}

// VersionInfo responde GET /api/version.
type VersionInfo struct {
	Protocol int    `json:"protocol"`
	Server   string `json:"server"`
	// LatestApp é a versão do app na última release (vazio: desconhecida).
	LatestApp string `json:"latestApp"`
}

// AppLobby é a sala em que o navegador pareado está.
type AppLobby struct {
	Code      string `json:"code"`
	Name      string `json:"name"`
	Nickname  string `json:"nickname"`
	CanShare  bool   `json:"canShare"`
	Streaming bool   `json:"streaming"`
	// BusyBy é o apelido de quem já transmite na sala (vazio: ninguém, ou a própria pessoa).
	BusyBy string `json:"busyBy,omitempty"`
}

// AppState é o estado enviado ao app: pareado e em qual sala o navegador está.
type AppState struct {
	Paired bool      `json:"paired"`
	Lobby  *AppLobby `json:"lobby"`
}

// StreamRequest pede ao app que transmita na sala.
type StreamRequest struct {
	LobbyCode string `json:"lobbyCode"`
}
