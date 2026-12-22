package room

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/jonboulle/clockwork"

	"github.com/Team-Odysseia/telinha/apps/server/internal/protocol"
)

type fakeBudget struct {
	mu     sync.Mutex
	total  int64
	limit  int64
	locked bool
	adds   int
}

func (b *fakeBudget) Add(_ context.Context, n int64) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.total += n
	b.adds++
	if !b.locked && b.limit > 0 && b.total >= b.limit {
		b.locked = true
		return true
	}
	return false
}

func (b *fakeBudget) Locked() bool { b.mu.Lock(); defer b.mu.Unlock(); return b.locked }
func (b *fakeBudget) Total() int64 { b.mu.Lock(); defer b.mu.Unlock(); return b.total }
func (b *fakeBudget) Adds() int    { b.mu.Lock(); defer b.mu.Unlock(); return b.adds }

func newBudgetTrio(t *testing.T, b *fakeBudget, qualityCap string) *trio {
	t.Helper()
	return newBudgetTrioCap(t, b, func() string { return qualityCap })
}

func newBudgetTrioCap(t *testing.T, b *fakeBudget, qualityCap func() string) *trio {
	t.Helper()
	x := newTrio(t)
	x.e.mgr.Shutdown()
	s := x.e.store
	c := clockwork.NewFakeClock()
	m := NewManager(s, c, Options{
		EmptyGrace: 60 * time.Second, PasswordAttempts: 5, IPPasswordAttempts: 20, PasswordWindow: 5 * time.Minute,
		Media: x.e.media, DevBrowserPublish: true, ReadyTimeout: 15 * time.Second,
		Budget: b, MeterInterval: 10 * time.Second, QualityCap: qualityCap,
		IdleWarn: time.Hour, IdleStop: 2 * time.Hour,
	})
	t.Cleanup(m.Shutdown)
	x.e.env = &env{store: s, clock: c, mgr: m}
	x.sa, x.ca = x.e.mustJoin(t, "SALA0001", x.a)
	x.sb, x.cb = x.e.mustJoin(t, "SALA0001", x.b)
	x.sc, x.cc = x.e.mustJoin(t, "SALA0001", x.c)
	return x
}

const highWithAudio = int64(250_000 + 16_000)

func TestMeterEstimatesHighLayer(t *testing.T) {
	b := &fakeBudget{}
	x := newBudgetTrio(t, b, "720p")
	startStream(t, x.sb, true)
	watchReady(t, x, x.sc, x.cc, streamOf(t, x.cc).ID, protocol.LayerHigh)
	x.e.clock.Advance(10 * time.Second)
	eventually(t, func() bool { return b.Total() == 10*highWithAudio })
	x.e.clock.Advance(10 * time.Second)
	eventually(t, func() bool { return b.Total() == 20*highWithAudio })
}

func TestMeterUsesReportedWhenLarger(t *testing.T) {
	b := &fakeBudget{}
	x := newBudgetTrio(t, b, "720p")
	startStream(t, x.sb, true)
	id := streamOf(t, x.cc).ID
	watchReady(t, x, x.sc, x.cc, id, protocol.LayerHigh)
	x.e.clock.Advance(10 * time.Second)
	eventually(t, func() bool { return b.Total() == 10*highWithAudio })
	if err := handle(x.sc, protocol.TypeUsageReport, protocol.UsageReport{StreamID: id, Bytes: 9_000_000}); err != nil {
		t.Fatal(err)
	}
	x.e.clock.Advance(10 * time.Second)
	eventually(t, func() bool { return b.Total() == 9_000_000 })
	never(t, func() bool { return b.Total() != 9_000_000 })
}

func TestMeterIgnoresWatchesNotReady(t *testing.T) {
	b := &fakeBudget{}
	x := newBudgetTrio(t, b, "720p")
	startStream(t, x.sb, false)
	if err := handle(x.sc, protocol.TypeWatch, protocol.WatchRequest{StreamID: streamOf(t, x.cc).ID, Layer: protocol.LayerLow}); err != nil {
		t.Fatal(err)
	}
	x.e.clock.Advance(10 * time.Second)
	never(t, func() bool { return b.Total() != 0 })
}

func TestLockEndsStreamsAndRefuses(t *testing.T) {
	b := &fakeBudget{limit: 15 * highWithAudio}
	x := newBudgetTrio(t, b, "720p")
	startStream(t, x.sb, true)
	id := streamOf(t, x.cc).ID
	watchReady(t, x, x.sc, x.cc, id, protocol.LayerHigh)
	x.e.clock.Advance(10 * time.Second)
	eventually(t, func() bool { return b.Adds() == 1 })
	x.e.clock.Advance(10 * time.Second)
	eventually(t, func() bool { return x.ca.Count(protocol.TypeStreamEnded) == 1 })
	if se := endedFor(t, x.ca); se.Reason != protocol.ReasonBudgetLocked {
		t.Fatalf("stream_ended = %+v", se)
	}
	wantRef(t, handle(x.sb, protocol.TypeStreamStart, protocol.StreamStart{Offer: "O", VideoMid: "0"}), protocol.ErrBudgetLocked, protocol.RefPublish)
	wantRef(t, handle(x.sc, protocol.TypeWatch, protocol.WatchRequest{StreamID: id, Layer: protocol.LayerHigh}), protocol.ErrBudgetLocked, id)
}

func TestQualityCap360MapsHighToB(t *testing.T) {
	b := &fakeBudget{}
	x := newBudgetTrio(t, b, "360p")
	startStream(t, x.sb, false)
	id := streamOf(t, x.cc).ID
	watchReady(t, x, x.sc, x.cc, id, protocol.LayerHigh)
	if r := x.e.media.Calls("Subscribe")[0].Remote[0]; r.PreferredRid != "b" {
		t.Fatalf("rid = %q", r.PreferredRid)
	}
	x.e.clock.Advance(10 * time.Second)
	eventually(t, func() bool { return b.Total() == 10*75_000 })
}

func newIdleTrio(t *testing.T) *trio {
	t.Helper()
	x := newTrio(t)
	x.e.mgr.Shutdown()
	s := x.e.store
	c := clockwork.NewFakeClock()
	m := NewManager(s, c, Options{
		EmptyGrace: 60 * time.Second, PasswordAttempts: 5, IPPasswordAttempts: 20, PasswordWindow: 5 * time.Minute,
		Media: x.e.media, DevBrowserPublish: true, ReadyTimeout: 15 * time.Second,
		IdleWarn: 4 * time.Minute, IdleStop: 5 * time.Minute,
	})
	t.Cleanup(m.Shutdown)
	x.e.env = &env{store: s, clock: c, mgr: m}
	x.sa, x.ca = x.e.mustJoin(t, "SALA0001", x.a)
	x.sb, x.cb = x.e.mustJoin(t, "SALA0001", x.b)
	x.sc, x.cc = x.e.mustJoin(t, "SALA0001", x.c)
	return x
}

func TestIdleWarnsThenStops(t *testing.T) {
	x := newIdleTrio(t)
	startStream(t, x.sb, false)
	id := streamOf(t, x.cc).ID
	x.e.clock.Advance(4*time.Minute - time.Second)
	never(t, func() bool { return x.cb.Count(protocol.TypeStreamIdleWarning) > 0 })
	x.e.clock.Advance(time.Second)
	eventually(t, func() bool { return x.cb.Count(protocol.TypeStreamIdleWarning) == 1 })
	var w protocol.StreamIdleWarning
	x.cb.Last(t, protocol.TypeStreamIdleWarning, &w)
	if w.StreamID != id || w.SecondsLeft != 60 {
		t.Fatalf("aviso = %+v", w)
	}
	if x.cc.Count(protocol.TypeStreamIdleWarning) != 0 {
		t.Fatal("só quem transmite recebe o aviso")
	}
	x.e.clock.Advance(time.Minute)
	eventually(t, func() bool { return x.cc.Count(protocol.TypeStreamEnded) == 1 })
	if se := endedFor(t, x.cc); se.Reason != protocol.ReasonIdle {
		t.Fatalf("stream_ended = %+v", se)
	}
}

func TestViewerResetsIdle(t *testing.T) {
	x := newIdleTrio(t)
	startStream(t, x.sb, false)
	id := streamOf(t, x.cc).ID
	x.e.clock.Advance(3 * time.Minute)
	watchReady(t, x, x.sc, x.cc, id, protocol.LayerHigh)
	x.e.clock.Advance(3 * time.Minute) // 6 min no total
	never(t, func() bool {
		return x.cc.Count(protocol.TypeStreamEnded) > 0 || x.cb.Count(protocol.TypeStreamIdleWarning) > 0
	})
	if err := handle(x.sc, protocol.TypeUnwatch, protocol.StreamRef{StreamID: id}); err != nil {
		t.Fatal(err)
	}
	x.e.clock.Advance(5*time.Minute - time.Second)
	never(t, func() bool { return x.ca.Count(protocol.TypeStreamEnded) > 0 })
	x.e.clock.Advance(time.Second)
	eventually(t, func() bool { return x.ca.Count(protocol.TypeStreamEnded) == 1 })
}
