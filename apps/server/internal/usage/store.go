// Package usage mede o consumo (egress) da Cloudflare e guarda as
// configurações do painel admin.
package usage

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Team-Odysseia/telinha/apps/server/internal/db/sqlc"
)

// Period é o consumo de um mês.
type Period struct {
	EgressBytes int64
	Locked      bool
	Override    bool // destravado à mão: a trava automática não volta neste mês
}

// Settings são as configurações ajustáveis no painel admin.
type Settings struct {
	LockGB            int    `json:"lockGB"`
	WarnPercent       int    `json:"warnPercent"`
	QualityCap        string `json:"qualityCap"`
	DefaultMaxMembers int    `json:"defaultMaxMembers"`
}

const settingsKey = "admin"

// PeriodStart devolve o início (dia 1, 00:00 UTC) do mês de t.
func PeriodStart(t time.Time) time.Time {
	u := t.UTC()
	return time.Date(u.Year(), u.Month(), 1, 0, 0, 0, 0, time.UTC)
}

// PgStore guarda consumo e configurações no Postgres.
type PgStore struct{ q *sqlc.Queries }

// NewPgStore cria o store.
func NewPgStore(pool *pgxpool.Pool) *PgStore { return &PgStore{q: sqlc.New(pool)} }

func date(t time.Time) pgtype.Date { return pgtype.Date{Time: PeriodStart(t), Valid: true} }

// AddEgress soma bytes ao mês e devolve o total.
func (s *PgStore) AddEgress(ctx context.Context, period time.Time, bytes int64) (int64, error) {
	return s.q.AddEgress(ctx, sqlc.AddEgressParams{PeriodStart: date(period), EgressBytes: bytes})
}

// GetPeriod devolve o consumo do mês (zerado se ainda não existe).
func (s *PgStore) GetPeriod(ctx context.Context, period time.Time) (Period, error) {
	r, err := s.q.GetUsagePeriod(ctx, date(period))
	if errors.Is(err, pgx.ErrNoRows) {
		return Period{}, nil
	}
	if err != nil {
		return Period{}, err
	}
	return Period{EgressBytes: r.EgressBytes, Locked: r.Locked, Override: r.Override}, nil
}

// SetLock grava o estado da trava do mês.
func (s *PgStore) SetLock(ctx context.Context, period time.Time, locked, override bool) error {
	return s.q.SetUsageLock(ctx, sqlc.SetUsageLockParams{PeriodStart: date(period), Locked: locked, Override: override})
}

// LoadSettings lê as configurações do admin; ok=false se nunca foram salvas.
func (s *PgStore) LoadSettings(ctx context.Context) (Settings, bool, error) {
	raw, err := s.q.GetSetting(ctx, settingsKey)
	if errors.Is(err, pgx.ErrNoRows) {
		return Settings{}, false, nil
	}
	if err != nil {
		return Settings{}, false, err
	}
	var st Settings
	if err := json.Unmarshal(raw, &st); err != nil {
		return Settings{}, false, err
	}
	return st, true, nil
}

// SaveSettings grava as configurações do admin.
func (s *PgStore) SaveSettings(ctx context.Context, st Settings) error {
	raw, err := json.Marshal(st)
	if err != nil {
		return err
	}
	return s.q.PutSetting(ctx, sqlc.PutSettingParams{Key: settingsKey, Value: raw})
}

// Live guarda as configurações em vigor, trocáveis pelo painel admin.
type Live struct {
	mu sync.RWMutex
	s  Settings
}

// NewLive cria o holder com as configurações iniciais.
func NewLive(s Settings) *Live { return &Live{s: s} }

// Get devolve as configurações atuais.
func (l *Live) Get() Settings {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return l.s
}

// Set troca as configurações atuais.
func (l *Live) Set(s Settings) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.s = s
}

// GB é 10⁹ bytes (a Cloudflare cobra em GB decimais).
const GB = int64(1_000_000_000)
