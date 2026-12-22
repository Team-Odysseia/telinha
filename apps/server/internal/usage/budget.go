package usage

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/jonboulle/clockwork"
)

// Store é o que o Budget usa para persistir (implementado por *PgStore).
type Store interface {
	AddEgress(ctx context.Context, period time.Time, bytes int64) (int64, error)
	GetPeriod(ctx context.Context, period time.Time) (Period, error)
	SetLock(ctx context.Context, period time.Time, locked, override bool) error
}

// Limits são os limites em vigor (podem mudar pelo painel admin).
type Limits struct {
	LockBytes int64
}

// Usage é uma foto do consumo do mês.
type Usage struct {
	PeriodStart time.Time
	EgressBytes int64
	Locked      bool
	Override    bool
}

// Budget acumula o egress do mês e decide quando travar.
type Budget struct {
	store  Store
	clock  clockwork.Clock
	limits func() Limits

	mu     sync.Mutex
	period time.Time
	p      Period
}

// NewBudget cria o orçamento. Chame Load antes de usar.
func NewBudget(store Store, clock clockwork.Clock, limits func() Limits) *Budget {
	return &Budget{store: store, clock: clock, limits: limits}
}

// Load carrega o mês atual do banco.
func (b *Budget) Load(ctx context.Context) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.loadLocked(ctx, PeriodStart(b.clock.Now()))
}

func (b *Budget) loadLocked(ctx context.Context, period time.Time) error {
	p, err := b.store.GetPeriod(ctx, period)
	if err != nil {
		return err
	}
	b.period, b.p = period, p
	return nil
}

// rolloverLocked troca de mês quando o relógio passa para o próximo.
func (b *Budget) rolloverLocked(ctx context.Context) {
	if now := PeriodStart(b.clock.Now()); !now.Equal(b.period) {
		if err := b.loadLocked(ctx, now); err != nil {
			slog.Error("orçamento: carregando o novo mês", "err", err)
			b.period, b.p = now, Period{}
		}
	}
}

// Add soma bytes ao mês. Devolve true se esta soma acabou de travar.
func (b *Budget) Add(ctx context.Context, bytes int64) bool {
	if bytes <= 0 {
		return false
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.rolloverLocked(ctx)
	total, err := b.store.AddEgress(ctx, b.period, bytes)
	if err != nil {
		slog.Error("orçamento: gravando consumo", "err", err)
		total = b.p.EgressBytes + bytes
	}
	b.p.EgressBytes = total
	if b.p.Locked || b.p.Override || total < b.limits().LockBytes {
		return false
	}
	b.p.Locked = true
	if err := b.store.SetLock(ctx, b.period, true, false); err != nil {
		slog.Error("orçamento: gravando trava", "err", err)
	}
	slog.Warn("orçamento: cota travada", "egressBytes", total)
	return true
}

// Locked diz se novas transmissões e assinaturas estão bloqueadas.
func (b *Budget) Locked() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.rolloverLocked(context.Background())
	return b.p.Locked
}

// Snapshot devolve o consumo do mês.
func (b *Budget) Snapshot() Usage {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.rolloverLocked(context.Background())
	return Usage{PeriodStart: b.period, EgressBytes: b.p.EgressBytes, Locked: b.p.Locked, Override: b.p.Override}
}

// SetLock trava ou destrava à mão. Destravar marca override: a trava
// automática não volta a disparar neste mês.
func (b *Budget) SetLock(ctx context.Context, locked bool) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.rolloverLocked(ctx)
	override := !locked
	if err := b.store.SetLock(ctx, b.period, locked, override); err != nil {
		return err
	}
	b.p.Locked, b.p.Override = locked, override
	return nil
}
