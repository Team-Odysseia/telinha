package room

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jonboulle/clockwork"

	"github.com/Team-Odysseia/telinha/apps/server/internal/protocol"
)

type fakeApps struct {
	mu       sync.Mutex
	online   map[uuid.UUID]bool
	version  map[uuid.UUID]string
	proto    map[uuid.UUID]int
	requests []string
	changed  map[uuid.UUID]int
	unpaired []uuid.UUID
}

func newFakeApps() *fakeApps {
	return &fakeApps{online: map[uuid.UUID]bool{}, version: map[uuid.UUID]string{}, proto: map[uuid.UUID]int{},
		changed: map[uuid.UUID]int{}}
}

func (f *fakeApps) Status(id uuid.UUID) protocol.AppStatus {
	f.mu.Lock()
	defer f.mu.Unlock()
	return protocol.AppStatus{Online: f.online[id], Version: f.version[id], Protocol: f.proto[id]}
}
func (f *fakeApps) RequestStream(id uuid.UUID, code string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.online[id] {
		return false
	}
	f.requests = append(f.requests, code)
	return true
}
func (f *fakeApps) PairingCode(uuid.UUID) (string, time.Time, error) {
	return "ABCD-EFGH", time.Date(2026, 12, 21, 12, 10, 0, 0, time.UTC), nil
}
func (f *fakeApps) Unpair(_ context.Context, id uuid.UUID) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.unpaired = append(f.unpaired, id)
	return nil
}
func (f *fakeApps) Changed(id uuid.UUID) { f.mu.Lock(); defer f.mu.Unlock(); f.changed[id]++ }
func (f *fakeApps) Changes(id uuid.UUID) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.changed[id]
}

// newAppTrio: como newTrio, mas sem publicação pelo navegador e com apps.
func newAppTrio(t *testing.T) (*trio, *fakeApps) {
	t.Helper()
	x := newTrio(t)
	x.e.mgr.Shutdown()
	apps := newFakeApps()
	c := clockwork.NewFakeClock()
	m := NewManager(x.e.store, c, Options{
		EmptyGrace: 60 * time.Second, PasswordAttempts: 5, IPPasswordAttempts: 20, PasswordWindow: 5 * time.Minute,
		Media: x.e.media, DevBrowserPublish: false, ReadyTimeout: 15 * time.Second,
		IdleWarn: time.Minute, IdleStop: 2 * time.Minute, Apps: apps,
	})
	t.Cleanup(m.Shutdown)
	x.e.env = &env{store: x.e.store, clock: c, mgr: m}
	x.sa, x.ca = x.e.mustJoin(t, "SALA0001", x.a)
	x.sb, x.cb = x.e.mustJoin(t, "SALA0001", x.b)
	x.sc, x.cc = x.e.mustJoin(t, "SALA0001", x.c)
	return x, apps
}

func appMedia(m *Manager, dev uuid.UUID, out Conn, typ string, payload any) *protocol.Error {
	return m.AppMedia(context.Background(), dev, out, protocol.Make(typ, payload))
}

func TestAppStartsStreamInBrowserRoom(t *testing.T) {
	x, _ := newAppTrio(t)
	app := &FakeConn{}
	if err := appMedia(x.e.mgr, x.b, app, protocol.TypeICERequest, nil); err != nil {
		t.Fatal(err)
	}
	if app.Count(protocol.TypeICEServers) != 1 || x.cb.Count(protocol.TypeICEServers) != 0 {
		t.Fatal("ice_servers deveria ir para o app")
	}
	if err := appMedia(x.e.mgr, x.b, app, protocol.TypeStreamStart, protocol.StreamStart{Offer: "O", VideoMid: "0"}); err != nil {
		t.Fatalf("stream_start pelo app: %v", err)
	}
	if app.Count(protocol.TypeStreamAnswer) != 1 || x.cb.Count(protocol.TypeStreamAnswer) != 0 {
		t.Fatal("stream_answer deveria ir para o app")
	}
	if err := appMedia(x.e.mgr, x.b, app, protocol.TypeStreamReady, nil); err != nil {
		t.Fatal(err)
	}
	var si protocol.StreamInfo
	if !x.ca.Last(t, protocol.TypeStreamStarted, &si) || si.MemberID != x.b.String() {
		t.Fatalf("stream_started = %+v", si)
	}
	watchReady(t, x, x.sc, x.cc, si.ID, protocol.LayerHigh)
	var sv protocol.StreamViewers
	if !app.Last(t, protocol.TypeStreamViewers, &sv) || sv.Viewers != 1 {
		t.Fatalf("app deveria ver os espectadores: %+v", sv)
	}
	if err := appMedia(x.e.mgr, x.b, app, protocol.TypeStreamStop, nil); err != nil {
		t.Fatal(err)
	}
	if app.Count(protocol.TypeStreamEnded) != 1 {
		t.Fatal("stream_ended deveria ir para o app")
	}
}

func TestAppMediaWithoutLobby(t *testing.T) {
	x, _ := newAppTrio(t)
	err := appMedia(x.e.mgr, newDev(), &FakeConn{}, protocol.TypeStreamStart, protocol.StreamStart{Offer: "O", VideoMid: "0"})
	if err == nil || err.Code != protocol.ErrNotInLobby || err.Ref != protocol.RefPublish {
		t.Fatalf("sem sala = %+v", err)
	}
	if err := appMedia(x.e.mgr, x.b, &FakeConn{}, protocol.TypeWatch, protocol.WatchRequest{StreamID: "x", Layer: "high"}); err == nil {
		t.Fatal("o app só transmite")
	}
}

func TestBrowserPublishStillGated(t *testing.T) {
	x, _ := newAppTrio(t)
	err := handle(x.sb, protocol.TypeStreamStart, protocol.StreamStart{Offer: "O", VideoMid: "0"})
	if err == nil || err.Code != protocol.ErrPublishDisabled {
		t.Fatalf("navegador = %+v", err)
	}
}

func TestStreamRequestOfflineErrors(t *testing.T) {
	x, _ := newAppTrio(t)
	err := handle(x.sb, protocol.TypeStreamRequest, nil)
	if err == nil || err.Code != protocol.ErrAppOffline || err.Ref != protocol.RefPublish {
		t.Fatalf("sem app = %+v", err)
	}
}

func TestStreamRequestForwards(t *testing.T) {
	x, apps := newAppTrio(t)
	apps.online[x.b] = true
	if err := handle(x.sb, protocol.TypeStreamRequest, nil); err != nil {
		t.Fatal(err)
	}
	if len(apps.requests) != 1 || apps.requests[0] != "SALA0001" {
		t.Fatalf("pedidos = %v", apps.requests)
	}
	// Sem permissão de transmitir não repassa.
	if err := handle(x.sa, protocol.TypeSetSharePolicy, protocol.SetSharePolicyRequest{Policy: "permitted"}); err != nil {
		t.Fatal(err)
	}
	if err := handle(x.sb, protocol.TypeStreamRequest, nil); err == nil || err.Code != protocol.ErrShareForbidden {
		t.Fatalf("sem permissão = %+v", err)
	}
}

func TestStreamRequestRoomBusy(t *testing.T) {
	x, apps := newAppTrio(t)
	apps.online[x.c] = true
	app := &FakeConn{}
	if err := appMedia(x.e.mgr, x.b, app, protocol.TypeStreamStart, protocol.StreamStart{Offer: "O", VideoMid: "0"}); err != nil {
		t.Fatal(err)
	}
	if err := handle(x.sc, protocol.TypeStreamRequest, nil); err == nil || err.Code != protocol.ErrRoomBusy {
		t.Fatalf("sala ocupada = %+v", err)
	}
	if len(apps.requests) != 0 {
		t.Fatal("não deveria abrir o app")
	}
}

func TestPresenceOfBusyBy(t *testing.T) {
	x, apps := newAppTrio(t)
	app := &FakeConn{}
	if err := appMedia(x.e.mgr, x.b, app, protocol.TypeStreamStart, protocol.StreamStart{Offer: "O", VideoMid: "0"}); err != nil {
		t.Fatal(err)
	}
	if p := x.e.mgr.PresenceOf(x.c); p.BusyBy != "" {
		t.Fatalf("antes de pronta, busyBy = %q", p.BusyBy)
	}
	n := apps.Changes(x.c)
	if err := appMedia(x.e.mgr, x.b, app, protocol.TypeStreamReady, nil); err != nil {
		t.Fatal(err)
	}
	if apps.Changes(x.c) == n {
		t.Fatal("o app de c deveria saber que b começou")
	}
	pb, pc := x.e.mgr.PresenceOf(x.b), x.e.mgr.PresenceOf(x.c)
	if pc.BusyBy != pb.Nickname || pb.BusyBy != "" {
		t.Fatalf("busyBy: c=%q b=%q (nick de b %q)", pc.BusyBy, pb.BusyBy, pb.Nickname)
	}
	n = apps.Changes(x.c)
	if err := appMedia(x.e.mgr, x.b, app, protocol.TypeStreamStop, nil); err != nil {
		t.Fatal(err)
	}
	if apps.Changes(x.c) == n || x.e.mgr.PresenceOf(x.c).BusyBy != "" {
		t.Fatal("o fim deveria liberar a sala para o app de c")
	}
}

func TestPresenceOf(t *testing.T) {
	x, _ := newAppTrio(t)
	p := x.e.mgr.PresenceOf(x.b)
	if p == nil || p.Code != "SALA0001" || p.Nickname == "" || !p.CanShare || p.Streaming {
		t.Fatalf("PresenceOf = %+v", p)
	}
	if x.e.mgr.PresenceOf(newDev()) != nil {
		t.Fatal("fora de sala = nil")
	}
	x.sb.Leave()
	if x.e.mgr.PresenceOf(x.b) != nil {
		t.Fatal("depois de sair = nil")
	}
}

func TestChangedOnJoinLeaveAndShare(t *testing.T) {
	x, apps := newAppTrio(t)
	if apps.Changes(x.b) == 0 {
		t.Fatal("entrar deveria avisar")
	}
	n := apps.Changes(x.c)
	if err := handle(x.sa, protocol.TypeSetSharePolicy, protocol.SetSharePolicyRequest{Policy: "permitted"}); err != nil {
		t.Fatal(err)
	}
	if apps.Changes(x.c) == n {
		t.Fatal("mudar a política deveria avisar")
	}
	n = apps.Changes(x.c)
	x.sc.Leave()
	if apps.Changes(x.c) == n {
		t.Fatal("sair deveria avisar")
	}
}

func TestAppStatusOnJoin(t *testing.T) {
	x, apps := newAppTrio(t)
	var st protocol.AppStatus
	if !x.cb.Last(t, protocol.TypeAppStatus, &st) || st.Online {
		t.Fatalf("app_status ao entrar = %+v", st)
	}
	x.e.mgr.NotifyAppStatus(x.b, protocol.AppStatus{Online: true, Version: "0.1.2", Protocol: 2})
	if !x.cb.Last(t, protocol.TypeAppStatus, &st) || !st.Online || st.Version != "0.1.2" || st.Protocol != 2 {
		t.Fatalf("app_status online = %+v", st)
	}
	if x.cc.Count(protocol.TypeAppStatus) != 1 {
		t.Fatal("só as abas do dispositivo recebem")
	}
	// Quem entra (outra aba) recebe a versão do app já conectado.
	apps.mu.Lock()
	apps.online[x.b], apps.version[x.b], apps.proto[x.b] = true, "0.1.2", 2
	apps.mu.Unlock()
	_, nb := x.e.mustJoin(t, "SALA0001", x.b)
	if !nb.Last(t, protocol.TypeAppStatus, &st) || !st.Online || st.Version != "0.1.2" || st.Protocol != 2 {
		t.Fatalf("app_status ao entrar = %+v", st)
	}
}

func TestCreatePairingCodeAndUnpair(t *testing.T) {
	x, apps := newAppTrio(t)
	if err := handle(x.sb, protocol.TypeCreatePairingCode, nil); err != nil {
		t.Fatal(err)
	}
	var pc protocol.PairingCode
	if !x.cb.Last(t, protocol.TypePairingCode, &pc) || pc.Code != "ABCD-EFGH" || pc.ExpiresAt.IsZero() {
		t.Fatalf("pairing_code = %+v", pc)
	}
	if err := handle(x.sb, protocol.TypeUnpairApp, nil); err != nil {
		t.Fatal(err)
	}
	if len(apps.unpaired) != 1 || apps.unpaired[0] != x.b {
		t.Fatalf("unpaired = %v", apps.unpaired)
	}
}

func TestAppDisconnectEndsItsStream(t *testing.T) {
	x, _ := newAppTrio(t)
	app := &FakeConn{}
	_ = appMedia(x.e.mgr, x.b, app, protocol.TypeStreamStart, protocol.StreamStart{Offer: "O", VideoMid: "0"})
	_ = appMedia(x.e.mgr, x.b, app, protocol.TypeStreamReady, nil)
	x.e.mgr.AppDisconnected(x.b, &FakeConn{}) // outra conexão: não mexe
	if x.e.mgr.PresenceOf(x.b) == nil || !x.e.mgr.PresenceOf(x.b).Streaming {
		t.Fatal("conexão diferente não deveria encerrar")
	}
	x.e.mgr.AppDisconnected(x.b, app)
	var se protocol.StreamEnded
	if !x.ca.Last(t, protocol.TypeStreamEnded, &se) || se.Reason != protocol.ReasonStopped {
		t.Fatalf("stream_ended = %+v", se)
	}
}

func TestIdleWarningGoesToApp(t *testing.T) {
	x, _ := newAppTrio(t)
	app := &FakeConn{}
	_ = appMedia(x.e.mgr, x.b, app, protocol.TypeStreamStart, protocol.StreamStart{Offer: "O", VideoMid: "0"})
	_ = appMedia(x.e.mgr, x.b, app, protocol.TypeStreamReady, nil)
	x.e.clock.Advance(time.Minute)
	eventually(t, func() bool { return app.Count(protocol.TypeStreamIdleWarning) == 1 })
}

// Revisão: o mesmo dispositivo em duas salas (duas abas).
func twoRooms(t *testing.T) (*trio, *Session, *FakeConn) {
	t.Helper()
	x, _ := newAppTrio(t)
	x.e.store.AddLobby("SALA0002", x.c, 15, "")
	x.e.clock.Advance(time.Second)
	s2, c2 := x.e.mustJoin(t, "SALA0002", x.b)
	return x, s2, c2
}

func TestAppStartRoutesByLobbyCode(t *testing.T) {
	x, _, c2 := twoRooms(t)
	app := &FakeConn{}
	for _, code := range []string{"SALA0001", "SALA0002"} {
		if err := appMedia(x.e.mgr, x.b, app, protocol.TypeStreamStart, protocol.StreamStart{Offer: "O", VideoMid: "0", LobbyCode: code}); err != nil {
			t.Fatalf("%s: %v", code, err)
		}
		if err := appMedia(x.e.mgr, x.b, app, protocol.TypeStreamReady, nil); err != nil {
			t.Fatalf("ready %s: %v", code, err)
		}
		if code == "SALA0001" {
			if x.ca.Count(protocol.TypeStreamStarted) != 1 {
				t.Fatal("deveria transmitir na SALA0001")
			}
			if err := appMedia(x.e.mgr, x.b, app, protocol.TypeStreamStop, nil); err != nil {
				t.Fatalf("stop: %v", err)
			}
		}
	}
	if c2.Count(protocol.TypeStreamStarted) != 1 || x.ca.Count(protocol.TypeStreamStarted) != 1 {
		t.Fatalf("started: sala1=%d sala2=%d", x.ca.Count(protocol.TypeStreamStarted), c2.Count(protocol.TypeStreamStarted))
	}
}

func TestAppDisconnectedFindsStreamInAnyRoom(t *testing.T) {
	for i := 0; i < 10; i++ {
		x, _, c2 := twoRooms(t)
		app := &FakeConn{}
		_ = appMedia(x.e.mgr, x.b, app, protocol.TypeStreamStart, protocol.StreamStart{Offer: "O", VideoMid: "0", LobbyCode: "SALA0001"})
		_ = appMedia(x.e.mgr, x.b, app, protocol.TypeStreamReady, nil)
		x.e.mgr.AppDisconnected(x.b, app)
		if x.ca.Count(protocol.TypeStreamEnded) != 1 {
			t.Fatalf("rodada %d: a transmissão da SALA0001 deveria acabar", i)
		}
		_ = c2
	}
}

func TestPresenceOfMostRecentRoom(t *testing.T) {
	for i := 0; i < 10; i++ {
		x, _, _ := twoRooms(t)
		if p := x.e.mgr.PresenceOf(x.b); p == nil || p.Code != "SALA0002" {
			t.Fatalf("rodada %d: PresenceOf = %+v", i, p)
		}
	}
}

func TestChangedOnOwnerChange(t *testing.T) {
	x, apps := newAppTrio(t)
	na, nb := apps.Changes(x.a), apps.Changes(x.b)
	if err := handle(x.sa, protocol.TypeTransferOwner, target(x.b)); err != nil {
		t.Fatal(err)
	}
	if apps.Changes(x.a) == na || apps.Changes(x.b) == nb {
		t.Fatal("trocar o dono deveria avisar o antigo e o novo")
	}
}

// Item 9: quem transmite pelo app também não assiste à própria transmissão
// (gastaria banda à toa).
func TestOwnerCannotWatchOwnAppStream(t *testing.T) {
	x, _ := newAppTrio(t)
	app := &FakeConn{}
	if err := appMedia(x.e.mgr, x.b, app, protocol.TypeStreamStart, protocol.StreamStart{Offer: "O", VideoMid: "0"}); err != nil {
		t.Fatal(err)
	}
	if err := appMedia(x.e.mgr, x.b, app, protocol.TypeStreamReady, nil); err != nil {
		t.Fatal(err)
	}
	id := streamOf(t, x.cb).ID
	n := len(x.e.media.Calls("Subscribe"))
	wantRef(t, handle(x.sb, protocol.TypeWatch, protocol.WatchRequest{StreamID: id, Layer: protocol.LayerLow}), protocol.ErrInvalidRequest, id)
	if len(x.e.media.Calls("Subscribe")) != n {
		t.Fatal("não deveria assinar na Cloudflare")
	}
}
