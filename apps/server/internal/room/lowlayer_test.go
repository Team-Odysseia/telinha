package room

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/Team-Odysseia/telinha/apps/server/internal/protocol"
)

// startOnDemand: b transmite pelo navegador sem a camada 360p ligada.
func startOnDemand(t *testing.T, x *trio) string {
	t.Helper()
	if err := handle(x.sb, protocol.TypeStreamStart, protocol.StreamStart{Offer: "O", VideoMid: "0", LowOnDemand: true}); err != nil {
		t.Fatal(err)
	}
	if err := handle(x.sb, protocol.TypeStreamReady, struct{}{}); err != nil {
		t.Fatal(err)
	}
	return streamOf(t, x.cc).ID
}

func lowLayers(t *testing.T, c *FakeConn) []bool {
	t.Helper()
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []bool
	for _, e := range c.got {
		if e.Type == protocol.TypeLowLayer {
			var l protocol.LowLayer
			if err := jsonUnmarshal(e.Payload, &l); err != nil {
				t.Fatal(err)
			}
			out = append(out, l.Enabled)
		}
	}
	return out
}

func wantLowLayers(t *testing.T, c *FakeConn, want ...bool) {
	t.Helper()
	got := lowLayers(t, c)
	if len(got) != len(want) {
		t.Fatalf("low_layer = %v, want %v", got, want)
	}
	for i := range got {
		if got[i] != want[i] {
			t.Fatalf("low_layer = %v, want %v", got, want)
		}
	}
}

func ack(t *testing.T, s *Session, enabled bool) {
	t.Helper()
	if err := handle(s, protocol.TypeLowLayerAck, protocol.LowLayer{Enabled: enabled}); err != nil {
		t.Fatalf("low_layer_ack: %v", err)
	}
}

func setLayerCalls(f *FakeMedia, session string) []string {
	var out []string
	for _, c := range f.Calls("SetLayer") {
		if c.Session == session {
			out = append(out, c.Arg)
		}
	}
	return out
}

// sessionOfWatch devolve a sessão de assinatura de quem assiste.
func subSession(t *testing.T, f *FakeMedia, i int) string {
	t.Helper()
	subs := f.Calls("Subscribe")
	if len(subs) <= i {
		t.Fatalf("Subscribe = %+v", subs)
	}
	return subs[i].Session
}

func TestLowLayerLegacyPublisherAlwaysOn(t *testing.T) {
	x := newTrio(t)
	startStream(t, x.sb, false) // sem lowOnDemand: app antigo
	id := streamOf(t, x.cc).ID
	watchReady(t, x, x.sc, x.cc, id, protocol.LayerLow)
	if r := x.e.media.Calls("Subscribe")[0].Remote[0]; r.PreferredRid != "b" {
		t.Fatalf("rid = %q", r.PreferredRid)
	}
	wantLowLayers(t, x.cb)
	sl := x.e.media.Calls("SetLayer")
	if len(sl) != 0 {
		t.Fatalf("SetLayer = %+v", sl)
	}
}

func TestLowLayerTurnsOnAtFirstDemandAndSwitchesAfterAck(t *testing.T) {
	x := newTrio(t)
	id := startOnDemand(t, x)
	watchReady(t, x, x.sa, x.ca, id, protocol.LayerHigh)
	wantLowLayers(t, x.cb) // só 720p: nada a pedir

	watchReady(t, x, x.sc, x.cc, id, protocol.LayerLow)
	if r := x.e.media.Calls("Subscribe")[1].Remote[0]; r.PreferredRid != "a" {
		t.Fatalf("sem o 360p ligado, assina o 720p: rid = %q", r.PreferredRid)
	}
	wantLowLayers(t, x.cb, true)
	if n := len(x.e.media.Calls("SetLayer")); n != 0 {
		t.Fatalf("trocou de camada antes da confirmação: %d", n)
	}
	// Pedir de novo enquanto pendente não repete o low_layer.
	if err := handle(x.sc, protocol.TypeSetLayer, protocol.WatchRequest{StreamID: id, Layer: protocol.LayerLow}); err != nil {
		t.Fatal(err)
	}
	wantLowLayers(t, x.cb, true)

	ack(t, x.sb, true)
	if got := setLayerCalls(x.e.media, subSession(t, x.e.media, 1)); len(got) != 1 || got[0] != "b" {
		t.Fatalf("SetLayer de c = %v", got)
	}
	if got := setLayerCalls(x.e.media, subSession(t, x.e.media, 0)); len(got) != 0 {
		t.Fatalf("quem quer 720p não muda: %v", got)
	}
	// Ack repetido não troca de novo.
	ack(t, x.sb, true)
	if n := len(x.e.media.Calls("SetLayer")); n != 1 {
		t.Fatalf("SetLayer = %d", n)
	}
	// Com o 360p ligado, um novo pedido vai direto para "b".
	if err := handle(x.sa, protocol.TypeSetLayer, protocol.WatchRequest{StreamID: id, Layer: protocol.LayerLow}); err != nil {
		t.Fatal(err)
	}
	if got := setLayerCalls(x.e.media, subSession(t, x.e.media, 0)); len(got) != 1 || got[0] != "b" {
		t.Fatalf("SetLayer de a = %v", got)
	}
	wantLowLayers(t, x.cb, true)
}

func TestLowLayerSetLayerLowWhileOffAsksPublisher(t *testing.T) {
	x := newTrio(t)
	id := startOnDemand(t, x)
	watchReady(t, x, x.sc, x.cc, id, protocol.LayerHigh)
	if err := handle(x.sc, protocol.TypeSetLayer, protocol.WatchRequest{StreamID: id, Layer: protocol.LayerLow}); err != nil {
		t.Fatal(err)
	}
	if n := len(x.e.media.Calls("SetLayer")); n != 0 {
		t.Fatalf("fica no 720p até o publicador confirmar: %d", n)
	}
	wantLowLayers(t, x.cb, true)
	ack(t, x.sb, true)
	if got := setLayerCalls(x.e.media, subSession(t, x.e.media, 0)); len(got) != 1 || got[0] != "b" {
		t.Fatalf("SetLayer = %v", got)
	}
}

func TestLowLayerTurnsOffAfter15s(t *testing.T) {
	x := newTrio(t)
	id := startOnDemand(t, x)
	watchReady(t, x, x.sc, x.cc, id, protocol.LayerLow)
	ack(t, x.sb, true)
	if err := handle(x.sc, protocol.TypeUnwatch, protocol.StreamRef{StreamID: id}); err != nil {
		t.Fatal(err)
	}
	x.e.clock.Advance(14 * time.Second)
	never(t, func() bool { return len(lowLayers(t, x.cb)) != 1 })
	x.e.clock.Advance(time.Second)
	eventually(t, func() bool { return len(lowLayers(t, x.cb)) == 2 })
	wantLowLayers(t, x.cb, true, false)

	// Demanda nova: pede de novo e assina o 720p até a confirmação.
	watchReady(t, x, x.sc, x.cc, id, protocol.LayerLow)
	if r := x.e.media.Calls("Subscribe")[1].Remote[0]; r.PreferredRid != "a" {
		t.Fatalf("rid = %q", r.PreferredRid)
	}
	wantLowLayers(t, x.cb, true, false, true)
}

func TestLowLayerOffCanceledWhenDemandReturns(t *testing.T) {
	x := newTrio(t)
	id := startOnDemand(t, x)
	watchReady(t, x, x.sc, x.cc, id, protocol.LayerLow)
	ack(t, x.sb, true)
	sess := subSession(t, x.e.media, 0)
	if err := handle(x.sc, protocol.TypeSetLayer, protocol.WatchRequest{StreamID: id, Layer: protocol.LayerHigh}); err != nil {
		t.Fatal(err)
	}
	x.e.clock.Advance(10 * time.Second)
	if err := handle(x.sc, protocol.TypeSetLayer, protocol.WatchRequest{StreamID: id, Layer: protocol.LayerLow}); err != nil {
		t.Fatal(err)
	}
	if got := setLayerCalls(x.e.media, sess); len(got) != 3 || got[1] != "a" || got[2] != "b" {
		t.Fatalf("SetLayer = %v (o 360p ainda está ligado: volta direto)", got)
	}
	x.e.clock.Advance(10 * time.Second)
	never(t, func() bool { return len(lowLayers(t, x.cb)) != 1 })
}

func TestLowLayerOffWhenWatcherLeaves(t *testing.T) {
	x := newTrio(t)
	id := startOnDemand(t, x)
	watchReady(t, x, x.sc, x.cc, id, protocol.LayerLow)
	ack(t, x.sb, true)
	x.sc.Leave()
	x.e.clock.Advance(15 * time.Second)
	eventually(t, func() bool { return len(lowLayers(t, x.cb)) == 2 })
	wantLowLayers(t, x.cb, true, false)
}

func TestLowLayerOffWhenWatchFails(t *testing.T) {
	x := newTrio(t)
	id := startOnDemand(t, x)
	x.e.media.Fail("Subscribe")
	wantRef(t, handle(x.sc, protocol.TypeWatch, protocol.WatchRequest{StreamID: id, Layer: protocol.LayerLow}), protocol.ErrMediaUnavailable, id)
	wantLowLayers(t, x.cb, true)
	x.e.clock.Advance(15 * time.Second)
	eventually(t, func() bool { return len(lowLayers(t, x.cb)) == 2 })
	wantLowLayers(t, x.cb, true, false)
	// Confirmação atrasada do pedido antigo não liga nada.
	ack(t, x.sb, true)
	ack(t, x.sb, false)
}

func TestLowLayerTimerStoppedWhenStreamEnds(t *testing.T) {
	x := newTrio(t)
	id := startOnDemand(t, x)
	watchReady(t, x, x.sc, x.cc, id, protocol.LayerLow)
	ack(t, x.sb, true)
	if err := handle(x.sc, protocol.TypeUnwatch, protocol.StreamRef{StreamID: id}); err != nil {
		t.Fatal(err)
	}
	if err := handle(x.sb, protocol.TypeStreamStop, struct{}{}); err != nil {
		t.Fatal(err)
	}
	x.e.clock.Advance(time.Minute)
	never(t, func() bool { return len(lowLayers(t, x.cb)) != 1 })
}

func TestLowLayerWatchNegotiatingGetsLowAfterAnswer(t *testing.T) {
	x := newTrio(t)
	id := startOnDemand(t, x)
	if err := handle(x.sc, protocol.TypeWatch, protocol.WatchRequest{StreamID: id, Layer: protocol.LayerLow}); err != nil {
		t.Fatal(err)
	}
	ack(t, x.sb, true)
	if n := len(x.e.media.Calls("SetLayer")); n != 0 {
		t.Fatalf("ainda negociando: SetLayer = %d", n)
	}
	if err := handle(x.sc, protocol.TypeWatchAnswer, protocol.WatchAnswer{StreamID: id, Answer: "ANS"}); err != nil {
		t.Fatal(err)
	}
	if got := setLayerCalls(x.e.media, subSession(t, x.e.media, 0)); len(got) != 1 || got[0] != "b" {
		t.Fatalf("SetLayer = %v", got)
	}
}

func TestLowLayerAckOnlyFromPublisher(t *testing.T) {
	x := newTrio(t)
	startOnDemand(t, x)
	wantErr(t, handle(x.sc, protocol.TypeLowLayerAck, protocol.LowLayer{Enabled: true}), protocol.ErrStreamNotFound)
}

func TestLowLayerWithAppPublisher(t *testing.T) {
	x, _ := newAppTrio(t)
	app := &FakeConn{}
	if err := appMedia(x.e.mgr, x.b, app, protocol.TypeStreamStart, protocol.StreamStart{Offer: "O", VideoMid: "0", LowOnDemand: true}); err != nil {
		t.Fatal(err)
	}
	if err := appMedia(x.e.mgr, x.b, app, protocol.TypeStreamReady, nil); err != nil {
		t.Fatal(err)
	}
	id := streamOf(t, x.cc).ID
	watchReady(t, x, x.sc, x.cc, id, protocol.LayerLow)
	wantLowLayers(t, app, true)
	wantLowLayers(t, x.cb) // o navegador do dono não publica
	// O navegador do dono não confirma pela transmissão do app.
	wantErr(t, handle(x.sb, protocol.TypeLowLayerAck, protocol.LowLayer{Enabled: true}), protocol.ErrStreamNotFound)
	if err := appMedia(x.e.mgr, x.b, app, protocol.TypeLowLayerAck, protocol.LowLayer{Enabled: true}); err != nil {
		t.Fatal(err)
	}
	if got := setLayerCalls(x.e.media, subSession(t, x.e.media, 0)); len(got) != 1 || got[0] != "b" {
		t.Fatalf("SetLayer = %v", got)
	}
}

func TestLowLayerWithQualityCap(t *testing.T) {
	b := &fakeBudget{}
	cp := "360p"
	var mu sync.Mutex
	x := newBudgetTrioCap(t, b, func() string { mu.Lock(); defer mu.Unlock(); return cp })
	id := startOnDemand(t, x)
	watchReady(t, x, x.sc, x.cc, id, protocol.LayerHigh)
	if r := x.e.media.Calls("Subscribe")[0].Remote[0]; r.PreferredRid != "a" {
		t.Fatalf("rid = %q", r.PreferredRid)
	}
	wantLowLayers(t, x.cb, true)
	// A medição segue a camada real (720p) enquanto o publicador não confirma.
	x.e.clock.Advance(10 * time.Second)
	eventually(t, func() bool { return b.Total() == 10*rateHigh })
	ack(t, x.sb, true)
	sess := subSession(t, x.e.media, 0)
	if got := setLayerCalls(x.e.media, sess); len(got) != 1 || got[0] != "b" {
		t.Fatalf("SetLayer = %v", got)
	}
	x.e.clock.Advance(10 * time.Second)
	eventually(t, func() bool { return b.Total() == 10*rateHigh+10*rateLow })

	// Teto removido: volta ao 720p e o 360p desliga depois de 15 s.
	mu.Lock()
	cp = "720p"
	mu.Unlock()
	x.e.mgr.ApplyQualityCap(context.Background())
	if got := setLayerCalls(x.e.media, sess); len(got) != 2 || got[1] != "a" {
		t.Fatalf("SetLayer = %v", got)
	}
	x.e.clock.Advance(15 * time.Second)
	eventually(t, func() bool { return len(lowLayers(t, x.cb)) == 2 })
	wantLowLayers(t, x.cb, true, false)
}

func TestLowLayerQualityCapTurnedOnAsksPublisher(t *testing.T) {
	b := &fakeBudget{}
	cp := "720p"
	var mu sync.Mutex
	x := newBudgetTrioCap(t, b, func() string { mu.Lock(); defer mu.Unlock(); return cp })
	id := startOnDemand(t, x)
	watchReady(t, x, x.sc, x.cc, id, protocol.LayerHigh)
	wantLowLayers(t, x.cb)
	mu.Lock()
	cp = "360p"
	mu.Unlock()
	x.e.mgr.ApplyQualityCap(context.Background())
	if n := len(x.e.media.Calls("SetLayer")); n != 0 {
		t.Fatalf("sem o 360p ligado não troca: %d", n)
	}
	wantLowLayers(t, x.cb, true)
	ack(t, x.sb, true)
	if got := setLayerCalls(x.e.media, subSession(t, x.e.media, 0)); len(got) != 1 || got[0] != "b" {
		t.Fatalf("SetLayer = %v", got)
	}
}

// O espectador volta a querer 720p enquanto o SetLayer "b" do ack ainda está na
// Cloudflare: no fim ele precisa estar no "a" (e não preso no 360p, que vai desligar).
func TestLowLayerSetLayerHighDuringAckSwitchEndsOnHigh(t *testing.T) {
	x := newTrio(t)
	id := startOnDemand(t, x)
	watchReady(t, x, x.sc, x.cc, id, protocol.LayerLow)
	sess := subSession(t, x.e.media, 0)

	release := x.e.media.Block("SetLayer")
	done := make(chan *protocol.Error, 1)
	go func() { done <- handle(x.sb, protocol.TypeLowLayerAck, protocol.LowLayer{Enabled: true}) }()
	eventually(t, func() bool { return len(setLayerCalls(x.e.media, sess)) == 1 })
	// Durante a troca para "b", pede 720p de volta.
	if err := handle(x.sc, protocol.TypeSetLayer, protocol.WatchRequest{StreamID: id, Layer: protocol.LayerHigh}); err != nil {
		t.Fatal(err)
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	eventually(t, func() bool {
		got := setLayerCalls(x.e.media, sess)
		return len(got) >= 2 && got[len(got)-1] == "a"
	})
	// Ninguém quer o 360p: desliga 15 s depois e nenhum espectador fica nele.
	x.e.clock.Advance(15 * time.Second)
	eventually(t, func() bool { return len(lowLayers(t, x.cb)) == 2 })
	got := setLayerCalls(x.e.media, sess)
	if got[len(got)-1] != "a" {
		t.Fatalf("SetLayer = %v", got)
	}
}

// Se alguém ainda está recebendo o "b" quando o 360p vai desligar (troca que
// falhou), o servidor o move para o "a" antes: senão o vídeo congela.
func TestLowLayerOffMovesStragglersToHigh(t *testing.T) {
	x := newTrio(t)
	id := startOnDemand(t, x)
	watchReady(t, x, x.sc, x.cc, id, protocol.LayerLow)
	sess := subSession(t, x.e.media, 0)
	ack(t, x.sb, true)
	// A volta para o 720p falha na Cloudflare: o espectador fica no "b".
	x.e.media.Fail("SetLayer")
	_ = handle(x.sc, protocol.TypeSetLayer, protocol.WatchRequest{StreamID: id, Layer: protocol.LayerHigh})
	x.e.media.Unfail("SetLayer")
	failed := len(setLayerCalls(x.e.media, sess))
	x.e.clock.Advance(15 * time.Second)
	eventually(t, func() bool {
		got := setLayerCalls(x.e.media, sess)
		return len(got) > failed && got[len(got)-1] == "a"
	})
	eventually(t, func() bool { return len(lowLayers(t, x.cb)) == 2 })
}
