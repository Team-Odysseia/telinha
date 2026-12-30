// Package config carrega a configuração do servidor a partir de variáveis de ambiente.
package config

import (
	"fmt"
	"time"

	"github.com/caarlos0/env/v11"
)

// Config reúne todas as configurações do servidor.
type Config struct {
	Port              int           `env:"PORT" envDefault:"8080"`
	DatabaseURL       string        `env:"DATABASE_URL,required,notEmpty"`
	AllowedOrigins    []string      `env:"ALLOWED_ORIGINS" envSeparator:","`
	ClientIPHeader    string        `env:"CLIENT_IP_HEADER"`
	DefaultMaxMembers int           `env:"DEFAULT_MAX_MEMBERS" envDefault:"15"`
	LobbyCreateLimit  int           `env:"LOBBY_CREATE_LIMIT" envDefault:"5"` // salas por minuto por IP
	LobbyEmptyGrace   time.Duration `env:"LOBBY_EMPTY_GRACE" envDefault:"60s"`
	// Quem cai sem sair de propósito (refresh, rede) fica na sala esse tempo.
	MemberGrace time.Duration `env:"MEMBER_GRACE" envDefault:"15s"`

	CloudflareAppID        string `env:"CLOUDFLARE_REALTIME_APP_ID"`
	CloudflareAppToken     string `env:"CLOUDFLARE_REALTIME_APP_TOKEN"`
	CloudflareTurnKeyID    string `env:"CLOUDFLARE_TURN_KEY_ID"`
	CloudflareTurnKeyToken string `env:"CLOUDFLARE_TURN_KEY_API_TOKEN"`
	BudgetFreeGB           int    `env:"BUDGET_FREE_GB" envDefault:"1000"`
	BudgetLockGB           int    `env:"BUDGET_LOCK_GB" envDefault:"900"`
	BudgetWarnPercent      int    `env:"BUDGET_WARN_PERCENT" envDefault:"75"`
	AdminSecret            string `env:"ADMIN_SECRET"`

	// Permite publicar pelo WebSocket do navegador (só desenvolvimento, até o app existir).
	DevBrowserPublish bool `env:"DEV_BROWSER_PUBLISH" envDefault:"false"`
}

// Load lê a configuração do ambiente.
func Load() (Config, error) {
	cfg, err := env.ParseAs[Config]()
	if err != nil {
		return cfg, err
	}
	// A trava precisa disparar antes de a cota grátis acabar.
	if cfg.BudgetLockGB <= 0 || cfg.BudgetLockGB > cfg.BudgetFreeGB {
		return cfg, fmt.Errorf("BUDGET_LOCK_GB (%d) precisa estar entre 1 e BUDGET_FREE_GB (%d)", cfg.BudgetLockGB, cfg.BudgetFreeGB)
	}
	if cfg.BudgetWarnPercent < 1 || cfg.BudgetWarnPercent > 100 {
		return cfg, fmt.Errorf("BUDGET_WARN_PERCENT (%d) precisa estar entre 1 e 100", cfg.BudgetWarnPercent)
	}
	return cfg, nil
}
