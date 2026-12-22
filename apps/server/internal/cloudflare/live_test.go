package cloudflare

import (
	"context"
	"os"
	"testing"
)

// TestLive fala com a Cloudflare de verdade. Só roda com TELINHA_CF_LIVE=1 e
// as credenciais no ambiente (set -a; . ./.env; set +a).
func TestLive(t *testing.T) {
	if os.Getenv("TELINHA_CF_LIVE") != "1" {
		t.Skip("defina TELINHA_CF_LIVE=1 para testar contra a Cloudflare")
	}
	c := New(Config{
		AppID: os.Getenv("CLOUDFLARE_REALTIME_APP_ID"), AppToken: os.Getenv("CLOUDFLARE_REALTIME_APP_TOKEN"),
		TurnKeyID: os.Getenv("CLOUDFLARE_TURN_KEY_ID"), TurnToken: os.Getenv("CLOUDFLARE_TURN_KEY_API_TOKEN"),
	})
	ctx := context.Background()
	id, err := c.NewSession(ctx)
	if err != nil || id == "" {
		t.Fatalf("NewSession = %q, %v", id, err)
	}
	ice, err := c.ICEServers(ctx)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, s := range ice {
		n += len(s.URLs)
	}
	if n < 1 || n > 4 {
		t.Fatalf("ICE com %d URLs: %+v", n, ice)
	}
	t.Logf("sessão %s, ICE %v", id, ice)
}
