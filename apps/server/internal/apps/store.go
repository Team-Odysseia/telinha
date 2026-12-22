// Package apps cuida do app desktop: pareamento, credenciais e conexões.
package apps

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Team-Odysseia/telinha/apps/server/internal/db/sqlc"
)

// ErrUnknownToken: credencial do app inexistente (ou despareada).
var ErrUnknownToken = errors.New("credencial do app desconhecida")

// Store guarda as credenciais dos apps (só o hash).
type Store interface {
	Create(ctx context.Context, deviceID uuid.UUID) (string, error)
	Resolve(ctx context.Context, token string) (uuid.UUID, error)
	DeleteForDevice(ctx context.Context, deviceID uuid.UUID) error
}

// PgStore implementa Store no Postgres.
type PgStore struct{ q *sqlc.Queries }

// NewPgStore cria o store.
func NewPgStore(pool *pgxpool.Pool) *PgStore { return &PgStore{q: sqlc.New(pool)} }

func hashToken(tok string) []byte {
	h := sha256.Sum256([]byte(tok))
	return h[:]
}

// Create gera uma credencial nova para o dispositivo e devolve o token.
func (s *PgStore) Create(ctx context.Context, deviceID uuid.UUID) (string, error) {
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	tok := base64.RawURLEncoding.EncodeToString(b[:])
	if err := s.q.CreateAppCredential(ctx, sqlc.CreateAppCredentialParams{DeviceID: deviceID, TokenHash: hashToken(tok)}); err != nil {
		return "", err
	}
	return tok, nil
}

// Resolve devolve o dispositivo dono da credencial.
func (s *PgStore) Resolve(ctx context.Context, token string) (uuid.UUID, error) {
	if token == "" {
		return uuid.Nil, ErrUnknownToken
	}
	id, err := s.q.ResolveAppCredential(ctx, hashToken(token))
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, ErrUnknownToken
	}
	return id, err
}

// DeleteForDevice desfaz o pareamento de todos os apps do dispositivo.
func (s *PgStore) DeleteForDevice(ctx context.Context, deviceID uuid.UUID) error {
	return s.q.DeleteAppCredentials(ctx, deviceID)
}
