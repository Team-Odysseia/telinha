package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/netip"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/Team-Odysseia/telinha/apps/server/internal/identity"
	"github.com/Team-Odysseia/telinha/apps/server/internal/lobby"
)

// LobbyCreator é o que a API precisa do store de salas.
type LobbyCreator interface {
	Create(ctx context.Context, p lobby.CreateParams) (lobby.Lobby, error)
	GetLiveByCode(ctx context.Context, code string) (lobby.Lobby, error)
	IsGloballyBanned(ctx context.Context, deviceID uuid.UUID) (bool, error)
	IsIPHardBlocked(ctx context.Context, ip netip.Addr) (bool, error)
}

// RoomNotifier é avisado quando uma sala é criada (inicia o timer de sala vazia).
type RoomNotifier interface {
	LobbyCreated(l lobby.Lobby)
}

type lobbyAPI struct {
	deps        Deps
	createLimit *ipLimiter
}

type createLobbyRequest struct {
	Name     string  `json:"name"`
	Password *string `json:"password"`
	// SharePolicy: "everyone" (padrão, lista de bloqueio) ou "permitted" (lista de liberação).
	SharePolicy string `json:"sharePolicy,omitempty"`
	Nickname    string `json:"nickname"`
	DeviceToken string `json:"deviceToken"`
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, status int, code string) {
	writeJSON(w, status, map[string]string{"error": code})
}

func (a *lobbyAPI) create(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	ip := ClientIP(r, a.deps.Config.ClientIPHeader)
	if !a.createLimit.Allow(ip) {
		writeErr(w, http.StatusTooManyRequests, "rate_limited")
		return
	}

	var req createLobbyRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid_request")
		return
	}
	name, err1 := lobby.NormalizeName(req.Name)
	nick, err2 := lobby.NormalizeNickname(req.Nickname)
	raw, err3 := identity.ParseToken(req.DeviceToken)
	var policyErr error
	if req.SharePolicy != "" && req.SharePolicy != lobby.PolicyEveryone && req.SharePolicy != lobby.PolicyPermitted {
		policyErr = errors.New("share policy")
	}
	var pwErr error
	if req.Password != nil {
		pwErr = lobby.ValidatePassword(*req.Password)
	}
	if err := errors.Join(err1, err2, err3, pwErr, policyErr); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid_request")
		return
	}

	deviceID, err := a.deps.Identity.Upsert(ctx, identity.HashToken(raw), nick, ip)
	if err != nil {
		a.internal(w, err)
		return
	}
	banned, err := a.deps.Lobbies.IsGloballyBanned(ctx, deviceID)
	if err != nil {
		a.internal(w, err)
		return
	}
	blocked, err := a.deps.Lobbies.IsIPHardBlocked(ctx, ip)
	if err != nil {
		a.internal(w, err)
		return
	}
	if banned || blocked {
		writeErr(w, http.StatusForbidden, "banned")
		return
	}

	var hash *string
	if req.Password != nil {
		h, err := lobby.HashPassword(*req.Password)
		if err != nil {
			a.internal(w, err)
			return
		}
		hash = &h
	}
	l, err := a.deps.Lobbies.Create(ctx, lobby.CreateParams{
		Name:          name,
		PasswordHash:  hash,
		OwnerDeviceID: deviceID,
		MaxMembers:    a.maxMembers(),
		SharePolicy:   req.SharePolicy,
	})
	if err != nil {
		a.internal(w, err)
		return
	}
	if a.deps.Rooms != nil {
		a.deps.Rooms.LobbyCreated(l)
	}
	writeJSON(w, http.StatusCreated, map[string]string{"code": l.Code})
}

func (a *lobbyAPI) get(w http.ResponseWriter, r *http.Request) {
	l, err := a.deps.Lobbies.GetLiveByCode(r.Context(), chi.URLParam(r, "code"))
	if errors.Is(err, lobby.ErrNotFound) {
		writeErr(w, http.StatusNotFound, "lobby_not_found")
		return
	}
	if err != nil {
		a.internal(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"code":        l.Code,
		"name":        l.Name,
		"hasPassword": l.PasswordHash != nil,
	})
}

func (a *lobbyAPI) internal(w http.ResponseWriter, err error) {
	slog.Error("erro interno na API de salas", "err", err)
	writeErr(w, http.StatusInternalServerError, "internal")
}

func (a *lobbyAPI) maxMembers() int {
	if a.deps.MaxMembers != nil {
		return a.deps.MaxMembers()
	}
	return a.deps.Config.DefaultMaxMembers
}
