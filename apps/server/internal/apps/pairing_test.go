package apps

import (
	"errors"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jonboulle/clockwork"
)

var codeRE = regexp.MustCompile(`^[ABCDEFGHJKLMNPQRSTUVWXYZ23456789]{4}-[ABCDEFGHJKLMNPQRSTUVWXYZ23456789]{4}$`)

func TestPairingCodeSingleUse(t *testing.T) {
	p := NewPairing(clockwork.NewFakeClock())
	dev := uuid.New()
	code, exp, err := p.Code(dev)
	if err != nil || !codeRE.MatchString(code) || exp.IsZero() {
		t.Fatalf("Code = %q %v %v", code, exp, err)
	}
	if got, err := p.Redeem(code); err != nil || got != dev {
		t.Fatalf("Redeem = %v %v", got, err)
	}
	if _, err := p.Redeem(code); !errors.Is(err, ErrBadCode) {
		t.Fatalf("2º uso = %v", err)
	}
}

func TestPairingCodeExpires(t *testing.T) {
	clk := clockwork.NewFakeClock()
	p := NewPairing(clk)
	code, exp, _ := p.Code(uuid.New())
	if exp.Sub(clk.Now()) != 10*time.Minute {
		t.Fatalf("expira em %v", exp.Sub(clk.Now()))
	}
	clk.Advance(10*time.Minute + time.Second)
	if _, err := p.Redeem(code); !errors.Is(err, ErrBadCode) {
		t.Fatalf("expirado = %v", err)
	}
}

func TestPairingCodeNormalizes(t *testing.T) {
	p := NewPairing(clockwork.NewFakeClock())
	dev := uuid.New()
	code, _, _ := p.Code(dev)
	if got, err := p.Redeem("  " + strings.ToLower(strings.ReplaceAll(code, "-", "")) + " "); err != nil || got != dev {
		t.Fatalf("Redeem normalizado = %v %v", got, err)
	}
	if _, err := p.Redeem(""); !errors.Is(err, ErrBadCode) {
		t.Fatalf("vazio = %v", err)
	}
}

func TestPairingRateLimit(t *testing.T) {
	clk := clockwork.NewFakeClock()
	p := NewPairing(clk)
	dev := uuid.New()
	for i := 0; i < 5; i++ {
		if _, _, err := p.Code(dev); err != nil {
			t.Fatalf("código %d: %v", i+1, err)
		}
	}
	if _, _, err := p.Code(dev); !errors.Is(err, ErrTooMany) {
		t.Fatalf("6º código = %v", err)
	}
	clk.Advance(time.Minute)
	if _, _, err := p.Code(dev); err != nil {
		t.Fatalf("depois de 1 min = %v", err)
	}
}
