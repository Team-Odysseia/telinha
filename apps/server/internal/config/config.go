// Package config carrega a configuração do servidor a partir de variáveis de ambiente.
package config

import (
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
}

// Load lê a configuração do ambiente.
func Load() (Config, error) {
	return env.ParseAs[Config]()
}
