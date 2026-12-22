package usage

import (
	"context"
	"errors"
	"log/slog"
	"math"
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

// Limits são os limites em vigor (LockBytes pode mudar pelo painel admin).
// FreeBytes é o teto do plano gratuito: nem o override passa dele.
type Limits struct {
	LockBytes int64
	FreeBytes int64
}

// ErrOverFreeTier: não dá para destravar com o consumo acima do plano gratuito.
var ErrOverFreeTier = errors.New("consumo acima do plano gratuito")

func satAdd(a, b int64) int64 {
	if b > 0 && a > math.MaxInt64-b {
		return math.MaxInt64
	}
	return a + b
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

	mu      sync.Mutex
	period  time.Time
	p       Period
	pending int64 // bytes que falharam ao gravar e serão regravados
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
		b.pending = 0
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
	send := satAdd(b.pending, bytes)
	total, err := b.store.AddEgress(ctx, b.period, send)
	if err != nil {
		slog.Error("orçamento: gravando consumo", "err", err)
		b.pending = send
		total = satAdd(b.p.EgressBytes, bytes)
	} else {
		b.pending = 0
	}
	b.p.EgressBytes = total
	return b.checkLocked(ctx)
}

// checkLocked trava se o consumo passou da trava (sem override) ou do
// plano gratuito (sempre). Devolve true se acabou de travar.
func (b *Budget) checkLocked(ctx context.Context) bool {
	if b.p.Locked {
		return false
	}
	l := b.limits()
	over := b.p.EgressBytes >= l.LockBytes && !b.p.Override
	if l.FreeBytes > 0 && b.p.EgressBytes >= l.FreeBytes {
		over = true
	}
	if !over {
		return false
	}
	b.p.Locked = true
	if err := b.store.SetLock(ctx, b.period, true, b.p.Override); err != nil {
		slog.Error("orçamento: gravando trava", "err", err)
	}
	slog.Warn("orçamento: cota travada", "egressBytes", b.p.EgressBytes)
	return true
}

// Reevaluate rearma a trava automática depois de mudar as configurações:
// limpa o override e trava se o consumo já passou da nova trava.
func (b *Budget) Reevaluate(ctx context.Context) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.rolloverLocked(ctx)
	if b.p.Override {
		b.p.Override = false
		if err := b.store.SetLock(ctx, b.period, b.p.Locked, false); err != nil {
			slog.Error("orçamento: gravando override", "err", err)
		}
	}
	return b.checkLocked(ctx)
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

// SetLock trava ou destrava à mão. Destravar com o consumo acima da trava
// marca override (a trava automática não volta a disparar até as
// configurações mudarem); acima do plano gratuito, destravar é recusado.
func (b *Budget) SetLock(ctx context.Context, locked bool) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.rolloverLocked(ctx)
	l := b.limits()
	override := false
	if !locked {
		if l.FreeBytes > 0 && b.p.EgressBytes >= l.FreeBytes {
			return ErrOverFreeTier
		}
		override = b.p.EgressBytes >= l.LockBytes
	}
	if err := b.store.SetLock(ctx, b.period, locked, override); err != nil {
		return err
	}
	b.p.Locked, b.p.Override = locked, override
	return nil
}
