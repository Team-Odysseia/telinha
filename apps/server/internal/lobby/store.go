package lobby

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Team-Odysseia/telinha/apps/server/internal/db/sqlc"
)

// CreateParams são os dados para criar uma sala.
type CreateParams struct {
	Name          string
	PasswordHash  *string
	OwnerDeviceID uuid.UUID
	MaxMembers    int
	SharePolicy   string // vazio = PolicyEveryone
}

// PgStore persiste salas, permissões e bans no Postgres.
type PgStore struct {
	q *sqlc.Queries
}

// NewPgStore cria um PgStore sobre o pool.
func NewPgStore(pool *pgxpool.Pool) *PgStore {
	return &PgStore{q: sqlc.New(pool)}
}

func fromRow(r sqlc.Lobby) Lobby {
	return Lobby{
		ID:            r.ID,
		Code:          r.Code,
		Name:          r.Name,
		OwnerDeviceID: r.OwnerDeviceID,
		PasswordHash:  r.PasswordHash,
		SharePolicy:   r.SharePolicy,
		MaxMembers:    int(r.MaxMembers),
		CreatedAt:     r.CreatedAt.Time,
	}
}

// Create cria a sala com um código novo, tentando de novo em caso de colisão.
func (s *PgStore) Create(ctx context.Context, p CreateParams) (Lobby, error) {
	owner := p.OwnerDeviceID
	policy := p.SharePolicy
	if policy == "" {
		policy = PolicyEveryone
	}
	for attempt := 0; attempt < 5; attempt++ {
		row, err := s.q.CreateLobby(ctx, sqlc.CreateLobbyParams{
			Code:          NewCode(),
			Name:          p.Name,
			OwnerDeviceID: &owner,
			PasswordHash:  p.PasswordHash,
			MaxMembers:    int32(p.MaxMembers),
			SharePolicy:   policy,
		})
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == "lobbies_code_key" {
			continue
		}
		if err != nil {
			return Lobby{}, err
		}
		return fromRow(row), nil
	}
	return Lobby{}, fmt.Errorf("não foi possível gerar código único de sala")
}

// GetLiveByCode busca uma sala viva pelo código.
func (s *PgStore) GetLiveByCode(ctx context.Context, code string) (Lobby, error) {
	row, err := s.q.GetLiveLobbyByCode(ctx, code)
	if errors.Is(err, pgx.ErrNoRows) {
		return Lobby{}, ErrNotFound
	}
	if err != nil {
		return Lobby{}, err
	}
	return fromRow(row), nil
}

// SetOwner grava o dono atual.
func (s *PgStore) SetOwner(ctx context.Context, lobbyID, deviceID uuid.UUID) error {
	return s.q.SetLobbyOwner(ctx, sqlc.SetLobbyOwnerParams{ID: lobbyID, OwnerDeviceID: &deviceID})
}

// SoftDelete marca a sala como excluída; o código continua reservado.
func (s *PgStore) SoftDelete(ctx context.Context, lobbyID uuid.UUID) error {
	return s.q.SoftDeleteLobby(ctx, lobbyID)
}

// SetSharePolicy grava a política de transmissão.
func (s *PgStore) SetSharePolicy(ctx context.Context, lobbyID uuid.UUID, policy string) error {
	return s.q.SetLobbySharePolicy(ctx, sqlc.SetLobbySharePolicyParams{ID: lobbyID, SharePolicy: policy})
}

// SetPasswordHash grava (ou remove, com nil) o hash da senha.
func (s *PgStore) SetPasswordHash(ctx context.Context, lobbyID uuid.UUID, hash *string) error {
	return s.q.SetLobbyPasswordHash(ctx, sqlc.SetLobbyPasswordHashParams{ID: lobbyID, PasswordHash: hash})
}

// GrantShare dá permissão de transmitir.
func (s *PgStore) GrantShare(ctx context.Context, lobbyID, deviceID, grantedBy uuid.UUID) error {
	return s.q.GrantShare(ctx, sqlc.GrantShareParams{LobbyID: lobbyID, DeviceID: deviceID, GrantedBy: grantedBy})
}

// RevokeShare tira a permissão de transmitir.
func (s *PgStore) RevokeShare(ctx context.Context, lobbyID, deviceID uuid.UUID) error {
	return s.q.RevokeShare(ctx, sqlc.RevokeShareParams{LobbyID: lobbyID, DeviceID: deviceID})
}

// ListSharePermissions lista os dispositivos com permissão de transmitir.
func (s *PgStore) ListSharePermissions(ctx context.Context, lobbyID uuid.UUID) ([]uuid.UUID, error) {
	return s.q.ListSharePermissions(ctx, lobbyID)
}

// BlockShare põe o dispositivo na lista de bloqueio de transmissão.
func (s *PgStore) BlockShare(ctx context.Context, lobbyID, deviceID, blockedBy uuid.UUID) error {
	return s.q.BlockShare(ctx, sqlc.BlockShareParams{LobbyID: lobbyID, DeviceID: deviceID, BlockedBy: blockedBy})
}

// UnblockShare tira o dispositivo da lista de bloqueio.
func (s *PgStore) UnblockShare(ctx context.Context, lobbyID, deviceID uuid.UUID) error {
	return s.q.UnblockShare(ctx, sqlc.UnblockShareParams{LobbyID: lobbyID, DeviceID: deviceID})
}

// ListShareBlocks lista os dispositivos bloqueados de transmitir.
func (s *PgStore) ListShareBlocks(ctx context.Context, lobbyID uuid.UUID) ([]uuid.UUID, error) {
	return s.q.ListShareBlocks(ctx, lobbyID)
}

func ipPtr(ip netip.Addr) *netip.Addr {
	if !ip.IsValid() {
		return nil
	}
	return &ip
}

// AddLobbyBan bane o dispositivo da sala, guardando o IP como sinal auxiliar.
func (s *PgStore) AddLobbyBan(ctx context.Context, lobbyID, deviceID uuid.UUID, ip netip.Addr, bannedBy uuid.UUID) error {
	return s.q.AddLobbyBan(ctx, sqlc.AddLobbyBanParams{LobbyID: lobbyID, DeviceID: deviceID, Ip: ipPtr(ip), BannedBy: bannedBy})
}

// IsLobbyBanned diz se o dispositivo está banido da sala.
func (s *PgStore) IsLobbyBanned(ctx context.Context, lobbyID, deviceID uuid.UUID) (bool, error) {
	return s.q.IsLobbyBanned(ctx, sqlc.IsLobbyBannedParams{LobbyID: lobbyID, DeviceID: deviceID})
}

// IsGloballyBanned diz se o dispositivo tem ban global.
func (s *PgStore) IsGloballyBanned(ctx context.Context, deviceID uuid.UUID) (bool, error) {
	return s.q.IsGloballyBanned(ctx, &deviceID)
}

// IsIPHardBlocked diz se o IP tem bloqueio duro (ban global com block_ip).
func (s *PgStore) IsIPHardBlocked(ctx context.Context, ip netip.Addr) (bool, error) {
	if !ip.IsValid() {
		return false, nil
	}
	return s.q.IsIPHardBlocked(ctx, &ip)
}

// IsIPFlagged diz se o IP aparece em algum ban global ou da sala.
func (s *PgStore) IsIPFlagged(ctx context.Context, lobbyID uuid.UUID, ip netip.Addr) (bool, error) {
	if !ip.IsValid() {
		return false, nil
	}
	return s.q.IsIPFlagged(ctx, sqlc.IsIPFlaggedParams{LobbyID: lobbyID, Ip: &ip})
}

// ListLive lista as salas vivas (usado na recuperação ao iniciar o servidor).
func (s *PgStore) ListLive(ctx context.Context) ([]Lobby, error) {
	rows, err := s.q.ListLiveLobbies(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Lobby, len(rows))
	for i, r := range rows {
		out[i] = fromRow(r)
	}
	return out, nil
}

// GlobalBan é um ban global (painel admin).
type GlobalBan struct {
	ID        uuid.UUID
	DeviceID  *uuid.UUID
	IP        *netip.Addr
	BlockIP   bool
	Reason    string
	CreatedAt time.Time
	Nickname  string
}

// AddGlobalBan bane um dispositivo e/ou IP de todas as salas.
func (s *PgStore) AddGlobalBan(ctx context.Context, deviceID *uuid.UUID, ip *netip.Addr, blockIP bool, reason string) error {
	return s.q.AddGlobalBan(ctx, sqlc.AddGlobalBanParams{DeviceID: deviceID, Ip: ip, BlockIp: blockIP, Reason: reason})
}

// ListGlobalBans lista os bans globais, mais recentes primeiro.
func (s *PgStore) ListGlobalBans(ctx context.Context) ([]GlobalBan, error) {
	rows, err := s.q.ListGlobalBans(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]GlobalBan, 0, len(rows))
	for _, r := range rows {
		b := GlobalBan{ID: r.ID, DeviceID: r.DeviceID, IP: r.Ip, BlockIP: r.BlockIp, Reason: r.Reason, CreatedAt: r.CreatedAt.Time}
		if r.LastNickname != nil {
			b.Nickname = *r.LastNickname
		}
		out = append(out, b)
	}
	return out, nil
}

// DeleteGlobalBan remove um ban global.
func (s *PgStore) DeleteGlobalBan(ctx context.Context, id uuid.UUID) error {
	n, err := s.q.DeleteGlobalBan(ctx, id)
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}
