package apps_test

import (
	"context"
	"errors"
	"net/netip"
	"testing"

	"github.com/Team-Odysseia/telinha/apps/server/internal/apps"
	"github.com/Team-Odysseia/telinha/apps/server/internal/identity"
	"github.com/Team-Odysseia/telinha/apps/server/internal/testutil"
)

func TestStoreCreateResolveDelete(t *testing.T) {
	pool := testutil.NewPool(t)
	ctx := context.Background()
	dev, err := identity.NewStore(pool).Upsert(ctx, []byte("hash-do-navegador-0123456789abcd"), "ana", netip.MustParseAddr("203.0.113.1"))
	if err != nil {
		t.Fatal(err)
	}
	s := apps.NewPgStore(pool)
	tok, err := s.Create(ctx, dev)
	if err != nil || len(tok) < 40 {
		t.Fatalf("Create = %q %v", tok, err)
	}
	if got, err := s.Resolve(ctx, tok); err != nil || got != dev {
		t.Fatalf("Resolve = %v %v", got, err)
	}
	if _, err := s.Resolve(ctx, tok+"x"); !errors.Is(err, apps.ErrUnknownToken) {
		t.Fatalf("token errado = %v", err)
	}
	if err := s.DeleteForDevice(ctx, dev); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Resolve(ctx, tok); !errors.Is(err, apps.ErrUnknownToken) {
		t.Fatalf("depois de apagar = %v", err)
	}
}
