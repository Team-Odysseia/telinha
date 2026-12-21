package identity_test

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"net/netip"
	"testing"

	"github.com/Team-Odysseia/telinha/apps/server/internal/identity"
	"github.com/Team-Odysseia/telinha/apps/server/internal/testutil"
)

func randToken(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

func TestParseToken(t *testing.T) {
	valid := randToken(32)
	raw, err := identity.ParseToken(valid)
	if err != nil || len(raw) != 32 {
		t.Fatalf("token válido: raw=%d err=%v", len(raw), err)
	}

	padded := base64.URLEncoding.EncodeToString(make([]byte, 32)) // termina em "="
	for name, tok := range map[string]string{
		"31 bytes":     randToken(31),
		"com padding":  padded,
		"fora do b64":  valid[:40] + "+/" + valid[42:],
		"vazio":        "",
	} {
		if _, err := identity.ParseToken(tok); !errors.Is(err, identity.ErrInvalidToken) {
			t.Errorf("%s: err = %v, want ErrInvalidToken", name, err)
		}
	}
}

func TestUpsertSameTokenSameID(t *testing.T) {
	pool := testutil.NewPool(t)
	s := identity.NewStore(pool)
	ctx := context.Background()
	raw, _ := identity.ParseToken(randToken(32))
	h := identity.HashToken(raw)
	ip := netip.MustParseAddr("192.0.2.10")

	id1, err := s.Upsert(ctx, h, "ana", ip)
	if err != nil {
		t.Fatal(err)
	}
	id2, err := s.Upsert(ctx, h, "aninha", ip)
	if err != nil {
		t.Fatal(err)
	}
	if id1 != id2 {
		t.Fatalf("ids diferentes: %s vs %s", id1, id2)
	}
	var nick string
	if err := pool.QueryRow(ctx, "SELECT last_nickname FROM devices WHERE id = $1", id1).Scan(&nick); err != nil {
		t.Fatal(err)
	}
	if nick != "aninha" {
		t.Fatalf("last_nickname = %q, want aninha", nick)
	}
}
