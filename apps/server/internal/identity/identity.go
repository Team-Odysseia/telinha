// Package identity cuida do token de dispositivo, que substitui contas no Telinha.
package identity

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"net/netip"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Team-Odysseia/telinha/apps/server/internal/db/sqlc"
)

// ErrInvalidToken indica um token de dispositivo malformado.
var ErrInvalidToken = errors.New("token de dispositivo inválido")

const tokenBytes = 32

// ParseToken decodifica um token base64url sem padding de exatamente 32 bytes.
func ParseToken(s string) ([]byte, error) {
	raw, err := base64.RawURLEncoding.Strict().DecodeString(s)
	if err != nil || len(raw) != tokenBytes {
		return nil, ErrInvalidToken
	}
	return raw, nil
}

// HashToken devolve o sha256 do token; só o hash é guardado no banco.
func HashToken(raw []byte) []byte {
	sum := sha256.Sum256(raw)
	return sum[:]
}

// Store persiste dispositivos.
type Store struct {
	q *sqlc.Queries
}

// NewStore cria um Store sobre o pool.
func NewStore(pool *pgxpool.Pool) *Store {
	return &Store{q: sqlc.New(pool)}
}

// Upsert cria ou atualiza o dispositivo do hash e devolve seu ID.
func (s *Store) Upsert(ctx context.Context, tokenHash []byte, nickname string, ip netip.Addr) (uuid.UUID, error) {
	var ipPtr *netip.Addr
	if ip.IsValid() {
		ipPtr = &ip
	}
	return s.q.UpsertDevice(ctx, sqlc.UpsertDeviceParams{
		TokenHash:    tokenHash,
		LastNickname: nickname,
		LastIp:       ipPtr,
	})
}
