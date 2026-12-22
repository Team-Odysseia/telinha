package usage_test

import (
	"context"
	"testing"
	"time"

	"github.com/Team-Odysseia/telinha/apps/server/internal/testutil"
	"github.com/Team-Odysseia/telinha/apps/server/internal/usage"
)

var dec = time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
var jan = time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)

func TestAddEgressAccumulates(t *testing.T) {
	s := usage.NewPgStore(testutil.NewPool(t))
	ctx := context.Background()
	if total, err := s.AddEgress(ctx, dec, 100); err != nil || total != 100 {
		t.Fatalf("1ª soma = %d, %v", total, err)
	}
	if total, err := s.AddEgress(ctx, dec, 50); err != nil || total != 150 {
		t.Fatalf("2ª soma = %d, %v", total, err)
	}
	p, err := s.GetPeriod(ctx, dec)
	if err != nil || p.EgressBytes != 150 || p.Locked || p.Override {
		t.Fatalf("GetPeriod = %+v, %v", p, err)
	}
}

func TestPeriodsAreSeparate(t *testing.T) {
	s := usage.NewPgStore(testutil.NewPool(t))
	ctx := context.Background()
	_, _ = s.AddEgress(ctx, dec, 100)
	p, err := s.GetPeriod(ctx, jan)
	if err != nil || p.EgressBytes != 0 {
		t.Fatalf("janeiro = %+v, %v", p, err)
	}
}

func TestSetLockAndGetPeriod(t *testing.T) {
	s := usage.NewPgStore(testutil.NewPool(t))
	ctx := context.Background()
	if err := s.SetLock(ctx, dec, true, false); err != nil {
		t.Fatal(err)
	}
	p, _ := s.GetPeriod(ctx, dec)
	if !p.Locked || p.Override {
		t.Fatalf("travado = %+v", p)
	}
	if err := s.SetLock(ctx, dec, false, true); err != nil {
		t.Fatal(err)
	}
	p, _ = s.GetPeriod(ctx, dec)
	if p.Locked || !p.Override {
		t.Fatalf("destravado = %+v", p)
	}
}

func TestSettingsRoundTrip(t *testing.T) {
	s := usage.NewPgStore(testutil.NewPool(t))
	ctx := context.Background()
	if _, ok, err := s.LoadSettings(ctx); err != nil || ok {
		t.Fatalf("vazio: ok=%v err=%v", ok, err)
	}
	want := usage.Settings{LockGB: 800, WarnPercent: 70, QualityCap: "360p", DefaultMaxMembers: 10}
	if err := s.SaveSettings(ctx, want); err != nil {
		t.Fatal(err)
	}
	got, ok, err := s.LoadSettings(ctx)
	if err != nil || !ok || got != want {
		t.Fatalf("LoadSettings = %+v %v %v", got, ok, err)
	}
}

func TestPeriodStart(t *testing.T) {
	if got := usage.PeriodStart(time.Date(2026, 12, 21, 23, 59, 0, 0, time.UTC)); !got.Equal(dec) {
		t.Fatalf("dezembro = %v", got)
	}
	if got := usage.PeriodStart(jan); !got.Equal(jan) {
		t.Fatalf("janeiro = %v", got)
	}
	// Horário de Brasília ainda em 31/12 já é janeiro em UTC.
	brt := time.FixedZone("BRT", -3*3600)
	if got := usage.PeriodStart(time.Date(2026, 12, 31, 22, 0, 0, 0, brt)); !got.Equal(jan) {
		t.Fatalf("virada em UTC = %v", got)
	}
}
