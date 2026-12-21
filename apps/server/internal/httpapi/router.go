// Package httpapi monta as rotas HTTP do servidor.
package httpapi

import (
	"log/slog"
	"net/http"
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
}

// NewRouter cria o roteador HTTP.
func NewRouter(deps Deps) http.Handler {
	r := chi.NewRouter()
	r.Use(middleware.Recoverer)
	r.Use(requestLogger)
	r.Use(cors.Handler(cors.Options{
		AllowedOrigins: deps.Config.AllowedOrigins,
		AllowedMethods: []string{"GET", "POST", "OPTIONS"},
		AllowedHeaders: []string{"Content-Type"},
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
