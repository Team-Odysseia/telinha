package room

import (
	"testing"
	"time"

	"github.com/jonboulle/clockwork"

	"github.com/Team-Odysseia/telinha/apps/server/internal/protocol"
)

const testMemberGrace = 10 * time.Second

// newGraceTrio: sala com app e tolerância de reconexão do membro (refresh da página).
func newGraceTrio(t *testing.T) (*trio, *clockwork.FakeClock) {
	t.Helper()
	x := newTrio(t)
	x.e.mgr.Shutdown()
	c := clockwork.NewFakeClock()
	m := NewManager(x.e.store, c, Options{
		EmptyGrace: 60 * time.Second, PasswordAttempts: 5, IPPasswordAttempts: 20, PasswordWindow: 5 * time.Minute,
		Media: x.e.media, DevBrowserPublish: true, ReadyTimeout: 15 * time.Second,
		IdleWarn: time.Minute, IdleStop: 2 * time.Minute, Apps: newFakeApps(), MemberGrace: testMemberGrace,
	})
	t.Cleanup(m.Shutdown)
	x.e.env = &env{store: x.e.store, clock: c, mgr: m}
	x.sa, x.ca = x.e.mustJoin(t, "SALA0001", x.a)
	x.sb, x.cb = x.e.mustJoin(t, "SALA0001", x.b)
	x.sc, x.cc = x.e.mustJoin(t, "SALA0001", x.c)
	return x, c
}

// appStream: b transmite pelo app.
func appStream(t *testing.T, x *trio) *FakeConn {
	t.Helper()
	app := &FakeConn{}
	if err := appMedia(x.e.mgr, x.b, app, protocol.TypeStreamStart, protocol.StreamStart{Offer: "O", VideoMid: "0"}); err != nil {
		t.Fatal(err)
	}
	if err := appMedia(x.e.mgr, x.b, app, protocol.TypeStreamReady, nil); err != nil {
		t.Fatal(err)
	}
	return app
}

func TestDisconnectKeepsMemberAndAppStreamDuringGrace(t *testing.T) {
	x, clock := newGraceTrio(t)
	app := appStream(t, x)

	x.sb.Disconnect() // refresh ou queda de rede
	if x.ca.Count(protocol.TypeMemberLeft) != 0 {
		t.Fatal("member_left não deveria sair durante a tolerância")
	}
	if x.ca.Count(protocol.TypeStreamEnded) != 0 || app.Count(protocol.TypeStreamEnded) != 0 {
		t.Fatal("a transmissão do app não deveria cair durante a tolerância")
	}

	clock.Advance(testMemberGrace)
	eventually(t, func() bool { return x.ca.Count(protocol.TypeMemberLeft) == 1 })
	var ml protocol.MemberLeft
	if !x.ca.Last(t, protocol.TypeMemberLeft, &ml) || ml.MemberID != x.b.String() || ml.Reason != protocol.ReasonLeft {
		t.Fatalf("member_left depois da tolerância = %+v", ml)
	}
	if app.Count(protocol.TypeStreamEnded) != 1 {
		t.Fatal("sem voltar, a transmissão do app termina com a saída")
	}
}

func TestReconnectWithinGraceKeepsAppStream(t *testing.T) {
	x, clock := newGraceTrio(t)
	app := appStream(t, x)
	joinedBefore := x.ca.Count(protocol.TypeMemberJoined)

	x.sb.Disconnect()
	clock.Advance(testMemberGrace / 2)
	_, cb2 := x.e.mustJoin(t, "SALA0001", x.b)

	var rs protocol.RoomState
	if !cb2.Last(t, protocol.TypeRoomState, &rs) || len(rs.Streams) != 1 || rs.Streams[0].MemberID != x.b.String() {
		t.Fatalf("room_state da volta deveria trazer a transmissão do app: %+v", rs.Streams)
	}
	if x.ca.Count(protocol.TypeMemberJoined) != joinedBefore {
		t.Fatal("voltar não é entrar de novo (sem member_joined)")
	}
	clock.Advance(testMemberGrace)
	never(t, func() bool {
		return x.ca.Count(protocol.TypeMemberLeft) != 0 || app.Count(protocol.TypeStreamEnded) != 0
	})
}

func TestDisconnectEndsBrowserStreamAndWatchesNow(t *testing.T) {
	x, _ := newGraceTrio(t)
	startStream(t, x.sb, false) // publicação pelo próprio navegador: morre com a página
	var si protocol.StreamInfo
	x.ca.Last(t, protocol.TypeStreamStarted, &si)
	watchReady(t, x, x.sc, x.cc, si.ID, protocol.LayerHigh)

	x.sc.Disconnect()
	var sv protocol.StreamViewers
	if !x.cb.Last(t, protocol.TypeStreamViewers, &sv) || sv.Viewers != 0 {
		t.Fatalf("a assinatura de quem caiu deveria sair na hora: %+v", sv)
	}

	x.sb.Disconnect()
	if x.ca.Count(protocol.TypeStreamEnded) != 1 {
		t.Fatal("a transmissão do navegador cai junto com a página")
	}
	if x.ca.Count(protocol.TypeMemberLeft) != 0 {
		t.Fatal("o membro continua na tolerância")
	}
}

func TestLeaveIsImmediate(t *testing.T) {
	x, _ := newGraceTrio(t)
	x.sb.Leave() // saída de propósito
	var ml protocol.MemberLeft
	if !x.ca.Last(t, protocol.TypeMemberLeft, &ml) || ml.MemberID != x.b.String() {
		t.Fatalf("member_left = %+v", ml)
	}
}

// A página nova pode conectar antes de a antiga cair: a transmissão do app continua.
func TestReplacedTabKeepsAppStream(t *testing.T) {
	x, _ := newGraceTrio(t)
	app := appStream(t, x)
	_, _ = x.e.mustJoin(t, "SALA0001", x.b)
	if x.cb.Count(protocol.TypeRemoved) != 1 {
		t.Fatal("a aba antiga deveria ser avisada")
	}
	if app.Count(protocol.TypeStreamEnded) != 0 || x.ca.Count(protocol.TypeStreamEnded) != 0 {
		t.Fatal("a transmissão do app não depende da aba")
	}
	// A aba antiga, ao fechar, não derruba nada.
	x.sb.Disconnect()
	if x.ca.Count(protocol.TypeMemberLeft) != 0 {
		t.Fatal("a sessão antiga não manda mais no membro")
	}
}

func TestKickDuringGraceRemovesNow(t *testing.T) {
	x, clock := newGraceTrio(t)
	x.sb.Disconnect()
	if err := handle(x.sa, protocol.TypeKick, protocol.TargetRequest{MemberID: x.b.String()}); err != nil {
		t.Fatal(err)
	}
	left := x.ca.Count(protocol.TypeMemberLeft)
	if left != 1 {
		t.Fatalf("kick de quem está ausente: member_left = %d", left)
	}
	clock.Advance(testMemberGrace)
	never(t, func() bool { return x.ca.Count(protocol.TypeMemberLeft) != left })
}

// Com o navegador ausente, o app continua mandando na própria transmissão.
func TestAppControlsItsStreamWhileBrowserIsAway(t *testing.T) {
	x, _ := newGraceTrio(t)
	app := appStream(t, x)
	x.sb.Disconnect()
	if err := appMedia(x.e.mgr, x.b, app, protocol.TypeStreamPreviewSend, jpeg("AAAA")); err != nil {
		t.Fatalf("prévia do app durante a tolerância: %v", err)
	}
	if err := appMedia(x.e.mgr, x.b, app, protocol.TypeStreamStop, nil); err != nil {
		t.Fatalf("stream_stop do app durante a tolerância: %v", err)
	}
	if x.ca.Count(protocol.TypeStreamEnded) != 1 {
		t.Fatal("parar pelo app deveria encerrar na hora")
	}
}

// Mensagens que ficaram na fila da página que caiu não agem mais (só o app age na tolerância).
func TestQueuedBrowserMessagesAfterDisconnectAreDropped(t *testing.T) {
	x, _ := newGraceTrio(t)
	startStream(t, x.sb, false)
	var si protocol.StreamInfo
	x.ca.Last(t, protocol.TypeStreamStarted, &si)
	x.sc.Disconnect()
	_ = handle(x.sc, protocol.TypeWatch, protocol.WatchRequest{StreamID: si.ID, Layer: protocol.LayerHigh})
	if x.cc.Count(protocol.TypeWatchOffer) != 0 {
		t.Fatal("um watch de quem já caiu não pode criar assinatura")
	}
}
