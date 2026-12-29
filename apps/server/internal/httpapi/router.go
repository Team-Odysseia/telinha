// Package httpapi monta as rotas HTTP do servidor.
package httpapi

import (
	"log/slog"
	"net/http"
	"net/netip"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/go-chi/cors"
	"golang.org/x/time/rate"

	"github.com/Team-Odysseia/telinha/apps/server/internal/config"
	"github.com/Team-Odysseia/telinha/apps/server/internal/identity"
)

// Deps são as dependências das rotas HTTP.
type Deps struct {
	Identity *identity.Store
	Lobbies  LobbyCreator
	Rooms    RoomNotifier
	Config   config.Config
	WS       http.Handler
	Admin    *AdminDeps
	Apps     *AppDeps
	AppWS    http.Handler
	Version  *VersionDeps
	// MaxMembers devolve o limite de pessoas por sala novo (painel admin);
	// nil usa Config.DefaultMaxMembers.
	MaxMembers func() int
}

// NewRouter cria o roteador HTTP.
func NewRouter(deps Deps) http.Handler {
	r := chi.NewRouter()
	r.Use(middleware.Recoverer)
	r.Use(requestLogger)
	r.Use(cors.Handler(cors.Options{
		AllowedOrigins: deps.Config.AllowedOrigins,
		AllowedMethods: []string{"GET", "POST", "PUT", "DELETE", "OPTIONS"},
		AllowedHeaders: []string{"Content-Type", "Authorization"},
		MaxAge:         300,
	}))
	r.Get("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write([]byte("ok"))
	})
	if deps.Lobbies != nil {
		n := max(deps.Config.LobbyCreateLimit, 1)
		api := &lobbyAPI{deps: deps, createLimit: newIPLimiter(rate.Every(time.Minute/time.Duration(n)), n)}
		r.Post("/api/lobbies", api.create)
		r.Get("/api/lobbies/{code}", api.get)
	}
	if deps.Version != nil {
		r.Get("/api/version", versionHandler(deps.Version))
	}
	if deps.Apps != nil {
		mountApps(r, deps)
	}
	if deps.AppWS != nil {
		r.Get("/ws/app", deps.AppWS.ServeHTTP)
	}
	if deps.Admin != nil && deps.Admin.Secret != "" {
		mountAdmin(r, deps.Admin, func(req *http.Request) netip.Addr { return ClientIP(req, deps.Config.ClientIPHeader) })
	}
	if deps.WS != nil {
		r.Get("/ws", deps.WS.ServeHTTP)
	}
	return r
}

// requestLogger registra cada requisição com slog.
func requestLogger(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		ww := middleware.NewWrapResponseWriter(w, r.ProtoMajor)
		next.ServeHTTP(ww, r)
		slog.Debug("http", "method", r.Method, "path", r.URL.Path, "status", ww.Status(), "dur", time.Since(start))
	})
}
