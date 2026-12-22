package room

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/jonboulle/clockwork"

	"github.com/Team-Odysseia/telinha/apps/server/internal/protocol"
)

// I-1: membros que entram no mesmo instante mantêm a ordem de entrada.
func TestSortedMembersKeepsJoinOrderOnTies(t *testing.T) {
	x := newTrio(t)
	for i := 0; i < 40; i++ {
		m := x.e.mgr.Snapshot()[0].Members
		if m[0].ID != x.a || m[1].ID != x.b || m[2].ID != x.c {
			t.Fatalf("ordem = %v %v %v", m[0].Nickname, m[1].Nickname, m[2].Nickname)
		}
	}
}

// C-1: um relatório absurdo não pode travar o serviço nem estourar o total.
func TestUsageReportClampedToPlausible(t *testing.T) {
	b := &fakeBudget{limit: 1_000_000_000}
	x := newBudgetTrio(t, b, "720p")
	startStream(t, x.sb, true)
	id := streamOf(t, x.cc).ID
	watchReady(t, x, x.sc, x.cc, id, protocol.LayerHigh)
	x.e.clock.Advance(10 * time.Second)
	eventually(t, func() bool { return b.Adds() == 1 })
	for _, n := range []int64{9_000_000_000_000_000_000, 1<<63 - 1} {
		if err := handle(x.sc, protocol.TypeUsageReport, protocol.UsageReport{StreamID: id, Bytes: n}); err != nil {
			t.Fatal(err)
		}
	}
	x.e.clock.Advance(10 * time.Second)
	eventually(t, func() bool { return b.Adds() == 2 })
	// teto: (20 s + 30 s de folga) × 2 × (250 000 + 16 000)
	if tot := b.Total(); tot <= 0 || tot > 50*2*highWithAudio || b.Locked() {
		t.Fatalf("total = %d travado = %v", tot, b.Locked())
	}
}

// I-3: o tempo medido é o tempo real entre ticks, não o intervalo nominal.
func TestMeterUsesElapsedTime(t *testing.T) {
	b := &fakeBudget{}
	x := newBudgetTrio(t, b, "720p")
	startStream(t, x.sb, true)
	watchReady(t, x, x.sc, x.cc, streamOf(t, x.cc).ID, protocol.LayerHigh)
	x.e.mgr.meterTick(x.e.clock.Now().Add(35 * time.Second))
	if b.Total() != 35*highWithAudio {
		t.Fatalf("total = %d, quer %d", b.Total(), 35*highWithAudio)
	}
}

type deadlineBudget struct {
	mu          sync.Mutex
	hadDeadline bool
}

func (d *deadlineBudget) Add(ctx context.Context, _ int64) bool {
	_, ok := ctx.Deadline()
	d.mu.Lock()
	d.hadDeadline = ok
	d.mu.Unlock()
	return false
}
func (d *deadlineBudget) Locked() bool { return false }

// I-3: gravar o consumo tem prazo, para o medidor nunca travar.
func TestMeterAddHasDeadline(t *testing.T) {
	d := &deadlineBudget{}
	x := newTrio(t)
	x.e.mgr.Shutdown()
	m := NewManager(x.e.store, clockwork.NewFakeClock(), Options{
		EmptyGrace: time.Minute, PasswordAttempts: 5, IPPasswordAttempts: 20, PasswordWindow: time.Minute,
		Media: x.e.media, DevBrowserPublish: true, ReadyTimeout: 15 * time.Second, Budget: d,
		IdleWarn: time.Hour, IdleStop: 2 * time.Hour,
	})
	t.Cleanup(m.Shutdown)
	m.addUsage(1)
	if !d.hadDeadline {
		t.Fatal("Budget.Add sem prazo")
	}
}

// I-4: mudar o teto de qualidade move quem já está assistindo, e a medição
// segue a camada que de fato está sendo enviada.
func TestQualityCapChangeMovesExistingWatches(t *testing.T) {
	b := &fakeBudget{}
	cap := "720p"
	var mu sync.Mutex
	x := newBudgetTrioCap(t, b, func() string { mu.Lock(); defer mu.Unlock(); return cap })
	startStream(t, x.sb, false)
	id := streamOf(t, x.cc).ID
	watchReady(t, x, x.sc, x.cc, id, protocol.LayerHigh)

	mu.Lock()
	cap = "360p"
	mu.Unlock()
	x.e.mgr.ApplyQualityCap(context.Background())
	calls := x.e.media.Calls("SetLayer")
	if len(calls) != 1 || calls[0].Arg != "b" {
		t.Fatalf("SetLayer = %+v", calls)
	}
	x.e.clock.Advance(10 * time.Second)
	eventually(t, func() bool { return b.Total() == 10*75_000 })

	mu.Lock()
	cap = "720p"
	mu.Unlock()
	x.e.mgr.ApplyQualityCap(context.Background())
	if calls := x.e.media.Calls("SetLayer"); len(calls) != 2 || calls[1].Arg != "a" {
		t.Fatalf("SetLayer = %+v", calls)
	}
	// Pedir de novo a camada alta não chama a Cloudflare: já está em "a".
	if err := handle(x.sc, protocol.TypeSetLayer, protocol.WatchRequest{StreamID: id, Layer: protocol.LayerHigh}); err != nil {
		t.Fatal(err)
	}
	if n := len(x.e.media.Calls("SetLayer")); n != 2 {
		t.Fatalf("SetLayer extra: %d", n)
	}
}
