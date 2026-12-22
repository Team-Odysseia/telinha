package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"github.com/google/uuid"
	"golang.org/x/time/rate"

	"github.com/Team-Odysseia/telinha/apps/server/internal/apps"
)

// AppDeps são as dependências do pareamento do app desktop.
type AppDeps struct {
	Pairing interface {
		Redeem(code string) (uuid.UUID, error)
	}
	Creds interface {
		Create(ctx context.Context, deviceID uuid.UUID) (string, error)
	}
}

type appAPI struct {
	deps  Deps
	limit *ipLimiter
}

// pairAttemptsPerMin limita tentativas de código por IP (força bruta).
const pairAttemptsPerMin = 5

func mountApps(r interface {
	Post(string, http.HandlerFunc)
}, deps Deps) {
	a := &appAPI{deps: deps, limit: newIPLimiter(rate.Limit(float64(pairAttemptsPerMin)/60), pairAttemptsPerMin)}
	r.Post("/api/app/pair", a.pair)
}

func (a *appAPI) pair(w http.ResponseWriter, r *http.Request) {
	if !a.limit.Allow(ClientIP(r, a.deps.Config.ClientIPHeader)) {
		writeErr(w, http.StatusTooManyRequests, "rate_limited")
		return
	}
	var req struct {
		Code string `json:"code"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&req) != nil {
		writeErr(w, http.StatusBadRequest, "invalid_request")
		return
	}
	dev, err := a.deps.Apps.Pairing.Redeem(req.Code)
	if errors.Is(err, apps.ErrBadCode) {
		writeErr(w, http.StatusBadRequest, "invalid_code")
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal")
		return
	}
	tok, err := a.deps.Apps.Creds.Create(r.Context(), dev)
	if err != nil {
		slog.Error("criando credencial do app", "err", err)
		writeErr(w, http.StatusInternalServerError, "internal")
		return
	}
	writeJSON(w, http.StatusCreated, map[string]string{"token": tok})
}
