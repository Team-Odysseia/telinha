package db_test

import (
	"context"
	"net/netip"
	"testing"

	"github.com/Team-Odysseia/telinha/apps/server/internal/db/sqlc"
	"github.com/Team-Odysseia/telinha/apps/server/internal/testutil"
)

func TestMigrateCreatesUUIDv7(t *testing.T) {
	pool := testutil.NewPool(t)
	q := sqlc.New(pool)

	ip := netip.MustParseAddr("10.0.0.1")
	id, err := q.UpsertDevice(context.Background(), sqlc.UpsertDeviceParams{
		TokenHash:    []byte("hash-de-teste-32-bytes-0123456789"),
		LastNickname: "ana",
		LastIp:       &ip,
	})
	if err != nil {
		t.Fatalf("UpsertDevice: %v", err)
	}
	if id.Version() != 7 {
		t.Fatalf("id %s tem versão %d, want 7", id, id.Version())
	}
}
