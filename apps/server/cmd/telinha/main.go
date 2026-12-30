// Comando telinha inicia o servidor do Telinha.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/joho/godotenv"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jonboulle/clockwork"

	"github.com/Team-Odysseia/telinha/apps/server/internal/apps"
	"github.com/Team-Odysseia/telinha/apps/server/internal/cloudflare"
	"github.com/Team-Odysseia/telinha/apps/server/internal/config"
	"github.com/Team-Odysseia/telinha/apps/server/internal/db"
	"github.com/Team-Odysseia/telinha/apps/server/internal/httpapi"
	"github.com/Team-Odysseia/telinha/apps/server/internal/identity"
	"github.com/Team-Odysseia/telinha/apps/server/internal/lobby"
	"github.com/Team-Odysseia/telinha/apps/server/internal/room"
	"github.com/Team-Odysseia/telinha/apps/server/internal/usage"
	"github.com/Team-Odysseia/telinha/apps/server/internal/ws"
)

func main() {
	// JSON no stdout: o Railway lê o campo "level" (o padrão do slog vai para o
	// stderr e tudo aparecia como erro).
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, nil)))
	if err := run(); err != nil {
		slog.Error("servidor encerrado com erro", "err", err)
		os.Exit(1)
	}
}

func run() error {
	// Em desenvolvimento lê apps/server/.env; em produção o Railway injeta as variáveis.
	_ = godotenv.Load()

	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("config: %w", err)
	}
	if cfg.ClientIPHeader == "" && os.Getenv("RAILWAY_ENVIRONMENT") != "" {
		slog.Warn("CLIENT_IP_HEADER vazio atrás do proxy do Railway: todos vão parecer ter o mesmo IP (use X-Real-IP)")
	}
	if cfg.DevBrowserPublish && os.Getenv("RAILWAY_ENVIRONMENT") != "" {
		slog.Warn("DEV_BROWSER_PUBLISH ligado em produção: qualquer navegador pode transmitir")
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	pool, err := pgxpool.New(ctx, cfg.DatabaseURL)
	if err != nil {
		return fmt.Errorf("postgres: %w", err)
	}
	defer pool.Close()
	if err := db.Migrate(ctx, pool); err != nil {
		return err
	}

	ids := identity.NewStore(pool)
	lobbies := lobby.NewPgStore(pool)
	cf := cloudflare.New(cloudflare.Config{
		AppID: cfg.CloudflareAppID, AppToken: cfg.CloudflareAppToken,
		TurnKeyID: cfg.CloudflareTurnKeyID, TurnToken: cfg.CloudflareTurnKeyToken,
	})
	if cfg.CloudflareAppID == "" || cfg.CloudflareTurnKeyID == "" {
		slog.Warn("Cloudflare Realtime não configurado: transmissões indisponíveis")
	}
	if cfg.DevBrowserPublish {
		slog.Warn("DEV_BROWSER_PUBLISH ligado: o navegador pode transmitir (só desenvolvimento)")
	}
	clock := clockwork.NewRealClock()
	usageStore := usage.NewPgStore(pool)
	settings := usage.Settings{LockGB: cfg.BudgetLockGB, WarnPercent: cfg.BudgetWarnPercent, QualityCap: "720p", DefaultMaxMembers: cfg.DefaultMaxMembers}
	if saved, ok, err := usageStore.LoadSettings(ctx); err != nil {
		return fmt.Errorf("lendo configurações: %w", err)
	} else if ok {
		settings = saved
	}
	live := usage.NewLive(settings)
	budget := usage.NewBudget(usageStore, clock, func() usage.Limits {
		return usage.Limits{LockBytes: int64(live.Get().LockGB) * usage.GB, FreeBytes: int64(cfg.BudgetFreeGB) * usage.GB}
	})
	if err := budget.Load(ctx); err != nil {
		return fmt.Errorf("carregando consumo: %w", err)
	}
	pairing := apps.NewPairing(clock)
	appCreds := apps.NewPgStore(pool)
	hub := apps.NewHub(appCreds, pairing)
	defer hub.Close()
	mgr := room.NewManager(lobbies, clock, room.Options{
		EmptyGrace:         cfg.LobbyEmptyGrace,
		MemberGrace:        cfg.MemberGrace,
		PasswordAttempts:   5,
		IPPasswordAttempts: 20,
		PasswordWindow:     5 * time.Minute,
		Media:              cf,
		DevBrowserPublish:  cfg.DevBrowserPublish,
		ReadyTimeout:       15 * time.Second,
		Budget:             budget,
		MeterInterval:      10 * time.Second,
		QualityCap:         func() string { return live.Get().QualityCap },
		IdleWarn:           4 * time.Minute,
		IdleStop:           5 * time.Minute,
		Apps:               hub,
	})
	defer mgr.Shutdown()
	hub.SetRooms(mgr)
	wsOpts := ws.Options{JoinTimeout: 10 * time.Second, PingInterval: 25 * time.Second, PingTimeout: 10 * time.Second}
	if err := mgr.Recover(ctx); err != nil {
		return fmt.Errorf("recuperar salas: %w", err)
	}
	latestApp := httpapi.NewLatestApp(httpapi.DefaultLatestAppURL, &http.Client{Timeout: 5 * time.Second}, clock)

	srv := &http.Server{
		Addr: fmt.Sprintf(":%d", cfg.Port),
		Handler: httpapi.NewRouter(httpapi.Deps{
			Identity: ids,
			Lobbies:  lobbies,
			Rooms:    mgr,
			Config:   cfg,
			Admin: &httpapi.AdminDeps{
				Secret: cfg.AdminSecret, Rooms: mgr, Budget: budget, Bans: lobbies, Live: live,
				SaveSettings: usageStore.SaveSettings, FreeGB: cfg.BudgetFreeGB, Clock: clock,
			},
			MaxMembers: func() int { return live.Get().DefaultMaxMembers },
			WS:         ws.Handler(mgr, ids, cfg, wsOpts),
			Apps:       &httpapi.AppDeps{Pairing: pairing, Creds: appCreds},
			AppWS:      ws.AppHandler(hub, wsOpts),
			Version: &httpapi.VersionDeps{
				Server:    httpapi.ShortCommit(os.Getenv("RAILWAY_GIT_COMMIT_SHA")),
				LatestApp: latestApp.Get,
			},
		}),
		ReadHeaderTimeout: 10 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		slog.Info("servidor ouvindo", "addr", srv.Addr)
		errCh <- srv.ListenAndServe()
	}()

	select {
	case err := <-errCh:
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		return nil
	case <-ctx.Done():
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return srv.Shutdown(shutdownCtx)
}
