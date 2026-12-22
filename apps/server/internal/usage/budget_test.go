package usage

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/jonboulle/clockwork"
)

type memStore struct {
	mu      sync.Mutex
	periods map[time.Time]Period
}

func newMemStore() *memStore { return &memStore{periods: map[time.Time]Period{}} }

func (m *memStore) AddEgress(_ context.Context, p time.Time, b int64) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	x := m.periods[PeriodStart(p)]
	x.EgressBytes += b
	m.periods[PeriodStart(p)] = x
	return x.EgressBytes, nil
}
func (m *memStore) GetPeriod(_ context.Context, p time.Time) (Period, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.periods[PeriodStart(p)], nil
}
func (m *memStore) SetLock(_ context.Context, p time.Time, locked, override bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	x := m.periods[PeriodStart(p)]
	x.Locked, x.Override = locked, override
	m.periods[PeriodStart(p)] = x
	return nil
}

func newBudget(t *testing.T, limit int64, now time.Time) (*Budget, *memStore, *clockwork.FakeClock) {
	t.Helper()
	st := newMemStore()
	clk := clockwork.NewFakeClockAt(now)
	b := NewBudget(st, clk, func() Limits { return Limits{LockBytes: limit} })
	if err := b.Load(context.Background()); err != nil {
		t.Fatal(err)
	}
	return b, st, clk
}

var mid = time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)

func TestBudgetLocksAtLimit(t *testing.T) {
	b, st, _ := newBudget(t, 100, mid)
	ctx := context.Background()
	if b.Add(ctx, 60) || b.Locked() {
		t.Fatal("não deveria travar com 60")
	}
	if !b.Add(ctx, 50) || !b.Locked() {
		t.Fatal("deveria travar ao passar de 100")
	}
	if b.Add(ctx, 10) {
		t.Fatal("já travado: não é uma nova trava")
	}
	if p, _ := st.GetPeriod(ctx, mid); !p.Locked || p.EgressBytes != 120 {
		t.Fatalf("persistido = %+v", p)
	}
	if s := b.Snapshot(); s.EgressBytes != 120 || !s.Locked || !s.PeriodStart.Equal(PeriodStart(mid)) {
		t.Fatalf("Snapshot = %+v", s)
	}
}

func TestBudgetOverrideNeverRelocks(t *testing.T) {
	b, _, _ := newBudget(t, 100, mid)
	ctx := context.Background()
	b.Add(ctx, 150)
	if err := b.SetLock(ctx, false); err != nil {
		t.Fatal(err)
	}
	if b.Locked() || !b.Snapshot().Override {
		t.Fatal("destravar deveria marcar override")
	}
	if b.Add(ctx, 500) || b.Locked() {
		t.Fatal("com override não trava de novo no mês")
	}
	if err := b.SetLock(ctx, true); err != nil || !b.Locked() {
		t.Fatal("travar à mão deveria funcionar")
	}
}

func TestBudgetLoadsPersistedState(t *testing.T) {
	st := newMemStore()
	_ = st.SetLock(context.Background(), mid, true, false)
	_, _ = st.AddEgress(context.Background(), mid, 42)
	b := NewBudget(st, clockwork.NewFakeClockAt(mid), func() Limits { return Limits{LockBytes: 100} })
	if err := b.Load(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !b.Locked() || b.Snapshot().EgressBytes != 42 {
		t.Fatalf("Snapshot = %+v", b.Snapshot())
	}
}

func TestBudgetRollsOverMonth(t *testing.T) {
	b, _, clk := newBudget(t, 100, time.Date(2026, 12, 31, 23, 0, 0, 0, time.UTC))
	ctx := context.Background()
	b.Add(ctx, 150)
	if !b.Locked() {
		t.Fatal("deveria travar em dezembro")
	}
	clk.Advance(2 * time.Hour)
	if b.Locked() {
		t.Fatal("janeiro começa destravado")
	}
	s := b.Snapshot()
	if s.EgressBytes != 0 || !s.PeriodStart.Equal(time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("Snapshot = %+v", s)
	}
}
