package lobby_test

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Team-Odysseia/telinha/apps/server/internal/db/sqlc"
	"github.com/Team-Odysseia/telinha/apps/server/internal/lobby"
	"github.com/Team-Odysseia/telinha/apps/server/internal/testutil"
)

var devSeq int

func newDevice(t *testing.T, pool *pgxpool.Pool) uuid.UUID {
	t.Helper()
	devSeq++
	id, err := sqlc.New(pool).UpsertDevice(context.Background(), sqlc.UpsertDeviceParams{
		TokenHash:    []byte(fmt.Sprintf("hash-%d", devSeq)),
		LastNickname: "dev",
	})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func newLobby(t *testing.T, s *lobby.PgStore, owner uuid.UUID) lobby.Lobby {
	t.Helper()
	l, err := s.Create(context.Background(), lobby.CreateParams{Name: "sala", OwnerDeviceID: owner, MaxMembers: 15})
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func TestStoreCreateAndGet(t *testing.T) {
	pool := testutil.NewPool(t)
	s := lobby.NewPgStore(pool)
	ctx := context.Background()
	owner := newDevice(t, pool)

	l := newLobby(t, s, owner)
	if l.ID.Version() != 7 || len(l.Code) != 8 || l.SharePolicy != lobby.PolicyEveryone || *l.OwnerDeviceID != owner {
		t.Fatalf("lobby inesperado: %+v", l)
	}
	got, err := s.GetLiveByCode(ctx, l.Code)
	if err != nil || got.ID != l.ID {
		t.Fatalf("GetLiveByCode: %+v, %v", got, err)
	}
	if err := s.SoftDelete(ctx, l.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetLiveByCode(ctx, l.Code); !errors.Is(err, lobby.ErrNotFound) {
		t.Fatalf("depois de SoftDelete: err = %v, want ErrNotFound", err)
	}
	if _, err := s.GetLiveByCode(ctx, "NAOEXIST"); !errors.Is(err, lobby.ErrNotFound) {
		t.Fatalf("código inexistente: err = %v", err)
	}
}

func TestStoreBansAndFlags(t *testing.T) {
	pool := testutil.NewPool(t)
	s := lobby.NewPgStore(pool)
	ctx := context.Background()
	owner, d1 := newDevice(t, pool), newDevice(t, pool)
	l, outro := newLobby(t, s, owner), newLobby(t, s, owner)
	ip1 := netip.MustParseAddr("10.0.0.1")

	if err := s.AddLobbyBan(ctx, l.ID, d1, ip1, owner); err != nil {
		t.Fatal(err)
	}
	check := func(name string, got bool, err error, want bool) {
		t.Helper()
		if err != nil || got != want {
			t.Errorf("%s = %v (err %v), want %v", name, got, err, want)
		}
	}
	b, err := s.IsLobbyBanned(ctx, l.ID, d1)
	check("IsLobbyBanned(L,D1)", b, err, true)
	b, err = s.IsLobbyBanned(ctx, outro.ID, d1)
	check("IsLobbyBanned(outro,D1)", b, err, false)
	b, err = s.IsIPFlagged(ctx, l.ID, ip1)
	check("IsIPFlagged(L,ip1)", b, err, true)
	b, err = s.IsIPFlagged(ctx, outro.ID, ip1)
	check("IsIPFlagged(outro,ip1)", b, err, false)

	ip9 := netip.MustParseAddr("10.0.0.9")
	if err := sqlc.New(pool).AddGlobalBan(ctx, sqlc.AddGlobalBanParams{Ip: &ip9, BlockIp: true}); err != nil {
		t.Fatal(err)
	}
	b, err = s.IsIPHardBlocked(ctx, ip9)
	check("IsIPHardBlocked(ip9)", b, err, true)
	b, err = s.IsIPHardBlocked(ctx, ip1)
	check("IsIPHardBlocked(ip1)", b, err, false)
	b, err = s.IsIPFlagged(ctx, outro.ID, ip9)
	check("IsIPFlagged(outro,ip9)", b, err, true)

	if err := sqlc.New(pool).AddGlobalBan(ctx, sqlc.AddGlobalBanParams{DeviceID: &d1}); err != nil {
		t.Fatal(err)
	}
	b, err = s.IsGloballyBanned(ctx, d1)
	check("IsGloballyBanned(d1)", b, err, true)
	b, err = s.IsGloballyBanned(ctx, owner)
	check("IsGloballyBanned(owner)", b, err, false)
}

func TestStoreSharePermissions(t *testing.T) {
	pool := testutil.NewPool(t)
	s := lobby.NewPgStore(pool)
	ctx := context.Background()
	owner, d1 := newDevice(t, pool), newDevice(t, pool)
	l := newLobby(t, s, owner)

	for i := 0; i < 2; i++ {
		if err := s.GrantShare(ctx, l.ID, d1, owner); err != nil {
			t.Fatalf("Grant %d: %v", i, err)
		}
	}
	ids, err := s.ListSharePermissions(ctx, l.ID)
	if err != nil || len(ids) != 1 || ids[0] != d1 {
		t.Fatalf("List = %v, %v", ids, err)
	}
	if err := s.RevokeShare(ctx, l.ID, d1); err != nil {
		t.Fatal(err)
	}
	if ids, _ := s.ListSharePermissions(ctx, l.ID); len(ids) != 0 {
		t.Fatalf("depois de Revoke: %v", ids)
	}
}

func TestStoreShareBlocks(t *testing.T) {
	pool := testutil.NewPool(t)
	s := lobby.NewPgStore(pool)
	ctx := context.Background()
	owner, d1 := newDevice(t, pool), newDevice(t, pool)
	l := newLobby(t, s, owner)

	for i := 0; i < 2; i++ {
		if err := s.BlockShare(ctx, l.ID, d1, owner); err != nil {
			t.Fatalf("Block %d: %v", i, err)
		}
	}
	ids, err := s.ListShareBlocks(ctx, l.ID)
	if err != nil || len(ids) != 1 || ids[0] != d1 {
		t.Fatalf("List = %v, %v", ids, err)
	}
	if err := s.UnblockShare(ctx, l.ID, d1); err != nil {
		t.Fatal(err)
	}
	if ids, _ := s.ListShareBlocks(ctx, l.ID); len(ids) != 0 {
		t.Fatalf("depois de Unblock: %v", ids)
	}
}

func TestStoreCreateWithPolicy(t *testing.T) {
	pool := testutil.NewPool(t)
	s := lobby.NewPgStore(pool)
	owner := newDevice(t, pool)
	l, err := s.Create(context.Background(), lobby.CreateParams{Name: "x", OwnerDeviceID: owner, MaxMembers: 15, SharePolicy: lobby.PolicyPermitted})
	if err != nil || l.SharePolicy != lobby.PolicyPermitted {
		t.Fatalf("Create = %+v, %v", l, err)
	}
	l, err = s.Create(context.Background(), lobby.CreateParams{Name: "y", OwnerDeviceID: owner, MaxMembers: 15})
	if err != nil || l.SharePolicy != lobby.PolicyEveryone {
		t.Fatalf("padrão = %+v, %v", l, err)
	}
}

func TestStoreOwnerPolicyPassword(t *testing.T) {
	pool := testutil.NewPool(t)
	s := lobby.NewPgStore(pool)
	ctx := context.Background()
	owner, d1 := newDevice(t, pool), newDevice(t, pool)
	l := newLobby(t, s, owner)

	h := "$argon2id$x"
	if err := s.SetOwner(ctx, l.ID, d1); err != nil {
		t.Fatal(err)
	}
	if err := s.SetSharePolicy(ctx, l.ID, lobby.PolicyPermitted); err != nil {
		t.Fatal(err)
	}
	if err := s.SetPasswordHash(ctx, l.ID, &h); err != nil {
		t.Fatal(err)
	}
	got, _ := s.GetLiveByCode(ctx, l.Code)
	if *got.OwnerDeviceID != d1 || got.SharePolicy != lobby.PolicyPermitted || got.PasswordHash == nil || *got.PasswordHash != h {
		t.Fatalf("lobby = %+v", got)
	}
	if err := s.SetPasswordHash(ctx, l.ID, nil); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.GetLiveByCode(ctx, l.Code); got.PasswordHash != nil {
		t.Fatal("senha não foi removida")
	}
}

func TestStoreListLive(t *testing.T) {
	pool := testutil.NewPool(t)
	s := lobby.NewPgStore(pool)
	ctx := context.Background()
	owner := newDevice(t, pool)
	a, b := newLobby(t, s, owner), newLobby(t, s, owner)
	if err := s.SoftDelete(ctx, b.ID); err != nil {
		t.Fatal(err)
	}
	live, err := s.ListLive(ctx)
	if err != nil || len(live) != 1 || live[0].Code != a.Code {
		t.Fatalf("ListLive = %+v, %v", live, err)
	}
}

func TestStoreGlobalBansListAndDelete(t *testing.T) {
	pool := testutil.NewPool(t)
	s := lobby.NewPgStore(pool)
	ctx := context.Background()
	dev := newDevice(t, pool)
	ip := netip.MustParseAddr("203.0.113.7")
	if err := s.AddGlobalBan(ctx, &dev, &ip, true, "spam"); err != nil {
		t.Fatal(err)
	}
	bans, err := s.ListGlobalBans(ctx)
	if err != nil || len(bans) != 1 {
		t.Fatalf("ListGlobalBans = %+v, %v", bans, err)
	}
	b := bans[0]
	if *b.DeviceID != dev || *b.IP != ip || !b.BlockIP || b.Reason != "spam" || b.Nickname != "dev" {
		t.Fatalf("ban = %+v", b)
	}
	if banned, _ := s.IsGloballyBanned(ctx, dev); !banned {
		t.Fatal("deveria estar banido")
	}
	if err := s.DeleteGlobalBan(ctx, b.ID); err != nil {
		t.Fatal(err)
	}
	if banned, _ := s.IsGloballyBanned(ctx, dev); banned {
		t.Fatal("ban removido")
	}
	if err := s.DeleteGlobalBan(ctx, b.ID); !errors.Is(err, lobby.ErrNotFound) {
		t.Fatalf("remover de novo = %v", err)
	}
}
