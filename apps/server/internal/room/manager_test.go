package room

import (
	"context"
	"net/netip"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jonboulle/clockwork"

	"github.com/Team-Odysseia/telinha/apps/server/internal/protocol"
)

type env struct {
	store *FakeStore
	clock *clockwork.FakeClock
	mgr   *Manager
}

func newEnv(t *testing.T) *env {
	t.Helper()
	s := NewFakeStore()
	c := clockwork.NewFakeClock()
	return &env{store: s, clock: c, mgr: NewManager(s, c, Options{
		EmptyGrace: 60 * time.Second, PasswordAttempts: 5, IPPasswordAttempts: 20, PasswordWindow: 5 * time.Minute,
	})}
}

var defaultIP = netip.MustParseAddr("198.51.100.1")

type joinOpt func(*JoinParams)

func withIP(ip string) joinOpt       { return func(p *JoinParams) { p.IP = netip.MustParseAddr(ip) } }
func withPassword(pw string) joinOpt { return func(p *JoinParams) { p.Password = &pw } }
func withNick(n string) joinOpt      { return func(p *JoinParams) { p.Nickname = n } }

func (e *env) join(t *testing.T, code string, dev uuid.UUID, opts ...joinOpt) (*Session, *FakeConn, *protocol.Error) {
	t.Helper()
	conn := &FakeConn{}
	p := JoinParams{LobbyCode: code, Nickname: "user", DeviceID: dev, IP: defaultIP, Conn: conn}
	for _, o := range opts {
		o(&p)
	}
	s, err := e.mgr.Join(context.Background(), p)
	return s, conn, err
}

func (e *env) mustJoin(t *testing.T, code string, dev uuid.UUID, opts ...joinOpt) (*Session, *FakeConn) {
	t.Helper()
	s, c, err := e.join(t, code, dev, opts...)
	if err != nil {
		t.Fatalf("join: %v", err)
	}
	return s, c
}

func wantErr(t *testing.T, err *protocol.Error, code string) {
	t.Helper()
	if err == nil || err.Code != code {
		t.Fatalf("err = %v, want %s", err, code)
	}
}

func newDev() uuid.UUID { return uuid.Must(uuid.NewV7()) }

func TestJoinSendsRoomStateAndBroadcasts(t *testing.T) {
	e := newEnv(t)
	a, b := newDev(), newDev()
	e.store.AddLobby("SALA0001", a, 15, "")

	_, ca := e.mustJoin(t, "SALA0001", a, withNick("ana"))
	var st protocol.RoomState
	if !ca.Last(t, protocol.TypeRoomState, &st) {
		t.Fatal("A não recebeu room_state")
	}
	if st.You != a.String() || len(st.Members) != 1 || !st.Members[0].IsOwner || !st.Members[0].CanShare || st.Lobby.Code != "SALA0001" {
		t.Fatalf("room_state = %+v", st)
	}

	_, cb := e.mustJoin(t, "SALA0001", b, withNick("bia"))
	var joined protocol.Member
	if !ca.Last(t, protocol.TypeMemberJoined, &joined) || joined.ID != b.String() || joined.Nickname != "bia" || joined.IsOwner {
		t.Fatalf("member_joined = %+v", joined)
	}
	cb.Last(t, protocol.TypeRoomState, &st)
	if len(st.Members) != 2 {
		t.Fatalf("B viu %d membros", len(st.Members))
	}
}

func TestJoinUnknownLobby(t *testing.T) {
	e := newEnv(t)
	_, _, err := e.join(t, "NAOEXIST", newDev())
	wantErr(t, err, protocol.ErrLobbyNotFound)
}

func TestJoinGloballyBanned(t *testing.T) {
	e := newEnv(t)
	d := newDev()
	e.store.AddLobby("SALA0001", newDev(), 15, "")
	e.store.globalBans[d] = true
	_, _, err := e.join(t, "SALA0001", d)
	wantErr(t, err, protocol.ErrBanned)
}

func TestJoinHardBlockedIP(t *testing.T) {
	e := newEnv(t)
	e.store.AddLobby("SALA0001", newDev(), 15, "")
	e.store.hardBlocked[netip.MustParseAddr("203.0.113.9")] = true
	_, _, err := e.join(t, "SALA0001", newDev(), withIP("203.0.113.9"))
	wantErr(t, err, protocol.ErrBanned)
}

func TestJoinLobbyBanned(t *testing.T) {
	e := newEnv(t)
	d := newDev()
	l := e.store.AddLobby("SALA0001", newDev(), 15, "")
	_ = e.store.AddLobbyBan(context.Background(), l.ID, d, netip.Addr{}, newDev())
	_, _, err := e.join(t, "SALA0001", d)
	wantErr(t, err, protocol.ErrBanned)
}

func TestJoinFlaggedIPEntersAsSuspect(t *testing.T) {
	e := newEnv(t)
	owner, other, suspect := newDev(), newDev(), newDev()
	e.store.AddLobby("SALA0001", owner, 15, "")
	e.store.globalIPs[netip.MustParseAddr("203.0.113.50")] = true

	_, co := e.mustJoin(t, "SALA0001", owner)
	_, cx := e.mustJoin(t, "SALA0001", other, withIP("198.51.100.2"))
	e.mustJoin(t, "SALA0001", suspect, withIP("203.0.113.50"))

	var seenByOwner, seenByOther protocol.Member
	co.Last(t, protocol.TypeMemberJoined, &seenByOwner)
	cx.Last(t, protocol.TypeMemberJoined, &seenByOther)
	if !seenByOwner.SuspectedEvader {
		t.Error("dono não viu suspectedEvader")
	}
	if seenByOther.SuspectedEvader {
		t.Error("não-dono viu suspectedEvader")
	}
}

func TestPasswordRequiredAndWrong(t *testing.T) {
	e := newEnv(t)
	e.store.AddLobby("SALA0001", newDev(), 15, "segredo")
	_, _, err := e.join(t, "SALA0001", newDev())
	wantErr(t, err, protocol.ErrPasswordRequired)
	_, _, err = e.join(t, "SALA0001", newDev(), withPassword("errada"))
	wantErr(t, err, protocol.ErrWrongPassword)
	e.mustJoin(t, "SALA0001", newDev(), withPassword("segredo"))
}

func TestPasswordRateLimit(t *testing.T) {
	e := newEnv(t)
	owner := newDev()
	e.store.AddLobby("SALA0001", owner, 15, "segredo")
	// Alguém dentro mantém a sala viva durante os 5 minutos de espera.
	e.mustJoin(t, "SALA0001", owner, withPassword("segredo"))
	d := newDev()
	for i := 0; i < 5; i++ {
		_, _, err := e.join(t, "SALA0001", d, withPassword("errada"))
		wantErr(t, err, protocol.ErrWrongPassword)
	}
	_, _, err := e.join(t, "SALA0001", d, withPassword("segredo"))
	wantErr(t, err, protocol.ErrRateLimited)

	e.clock.Advance(5*time.Minute + time.Second)
	e.mustJoin(t, "SALA0001", d, withPassword("segredo"))
}

func TestLobbyFull(t *testing.T) {
	e := newEnv(t)
	a, b := newDev(), newDev()
	e.store.AddLobby("SALA0001", a, 2, "")
	e.mustJoin(t, "SALA0001", a)
	e.mustJoin(t, "SALA0001", b)
	_, _, err := e.join(t, "SALA0001", newDev())
	wantErr(t, err, protocol.ErrLobbyFull)
	e.mustJoin(t, "SALA0001", b) // mesmo device reentra
}

func TestNicknameRules(t *testing.T) {
	e := newEnv(t)
	e.store.AddLobby("SALA0001", newDev(), 15, "")
	_, _, err := e.join(t, "SALA0001", newDev(), withNick("   "))
	wantErr(t, err, protocol.ErrInvalidRequest)

	_, c1 := e.mustJoin(t, "SALA0001", newDev(), withNick("ana"))
	_, c2 := e.mustJoin(t, "SALA0001", newDev(), withNick(" ana "))
	var st protocol.RoomState
	c2.Last(t, protocol.TypeRoomState, &st)
	var joined protocol.Member
	c1.Last(t, protocol.TypeMemberJoined, &joined)
	if joined.Nickname != "ana (2)" {
		t.Fatalf("nickname duplicado virou %q", joined.Nickname)
	}
}

func TestSameDeviceReplacesSession(t *testing.T) {
	e := newEnv(t)
	a, b := newDev(), newDev()
	e.store.AddLobby("SALA0001", a, 15, "")
	_, ca := e.mustJoin(t, "SALA0001", a)
	old, cOld := e.mustJoin(t, "SALA0001", b)
	_, cNew := e.mustJoin(t, "SALA0001", b)

	var rm protocol.Removed
	if !cOld.Last(t, protocol.TypeRemoved, &rm) || rm.Reason != protocol.ReasonReplaced || !cOld.IsClosed() {
		t.Fatalf("conexão antiga: removed=%+v closed=%v", rm, cOld.IsClosed())
	}
	var st protocol.RoomState
	cNew.Last(t, protocol.TypeRoomState, &st)
	if len(st.Members) != 2 {
		t.Fatalf("membros = %d, want 2", len(st.Members))
	}
	if ca.Count(protocol.TypeMemberJoined) != 1 {
		t.Fatalf("A recebeu %d member_joined, want 1", ca.Count(protocol.TypeMemberJoined))
	}
	// A sessão antiga saindo não pode derrubar a nova.
	old.Leave()
	if ca.Count(protocol.TypeMemberLeft) != 0 {
		t.Fatal("Leave da sessão substituída gerou member_left")
	}
}

func TestOwnerLeavesTransfersToOldest(t *testing.T) {
	e := newEnv(t)
	a, b, c := newDev(), newDev(), newDev()
	e.store.AddLobby("SALA0001", a, 15, "")
	sa, _ := e.mustJoin(t, "SALA0001", a)
	e.clock.Advance(time.Second)
	_, cb := e.mustJoin(t, "SALA0001", b)
	e.clock.Advance(time.Second)
	_, cc := e.mustJoin(t, "SALA0001", c)

	sa.Leave()
	for name, conn := range map[string]*FakeConn{"B": cb, "C": cc} {
		var oc protocol.OwnerChanged
		if !conn.Last(t, protocol.TypeOwnerChanged, &oc) || oc.MemberID != b.String() {
			t.Fatalf("%s: owner_changed = %+v", name, oc)
		}
		var left protocol.MemberLeft
		if !conn.Last(t, protocol.TypeMemberLeft, &left) || left.Reason != protocol.ReasonLeft {
			t.Fatalf("%s: member_left = %+v", name, left)
		}
	}
	if e.store.Owner("SALA0001") != b {
		t.Fatal("dono não foi gravado no store")
	}
}

func TestEmptyLobbyDeletedAfterGrace(t *testing.T) {
	e := newEnv(t)
	a := newDev()
	e.store.AddLobby("SALA0001", a, 15, "")
	s, _ := e.mustJoin(t, "SALA0001", a)
	s.Leave()

	e.clock.Advance(59 * time.Second)
	never(t, func() bool { return e.store.IsDeleted("SALA0001") })
	e.clock.Advance(2 * time.Second)
	eventually(t, func() bool { return e.store.IsDeleted("SALA0001") })

	_, _, err := e.join(t, "SALA0001", a)
	wantErr(t, err, protocol.ErrLobbyNotFound)
}

func TestRejoinWithinGraceKeepsLobby(t *testing.T) {
	e := newEnv(t)
	a := newDev()
	e.store.AddLobby("SALA0001", a, 15, "")
	s, _ := e.mustJoin(t, "SALA0001", a)
	s.Leave()
	e.clock.Advance(30 * time.Second)
	e.mustJoin(t, "SALA0001", a)
	e.clock.Advance(60 * time.Second)
	never(t, func() bool { return e.store.IsDeleted("SALA0001") })
}

func TestCreatedButNeverJoinedIsDeleted(t *testing.T) {
	e := newEnv(t)
	l := e.store.AddLobby("SALA0001", newDev(), 15, "")
	e.mgr.LobbyCreated(l)
	e.clock.Advance(61 * time.Second)
	eventually(t, func() bool { return e.store.IsDeleted("SALA0001") })
}

func TestShutdownStopsTimers(t *testing.T) {
	e := newEnv(t)
	l := e.store.AddLobby("SALA0001", newDev(), 15, "")
	e.mgr.LobbyCreated(l)
	e.mgr.Shutdown()
	e.clock.Advance(61 * time.Second)
	never(t, func() bool { return e.store.IsDeleted("SALA0001") })
}

func TestPasswordChangeSparesReconnectWithinGrace(t *testing.T) {
	e := newEnv(t)
	owner, b, c := newDev(), newDev(), newDev()
	e.store.AddLobby("SALA0001", owner, 15, "")
	so, _ := e.mustJoin(t, "SALA0001", owner)
	sb, _ := e.mustJoin(t, "SALA0001", b)
	sc, _ := e.mustJoin(t, "SALA0001", c)
	pw := "nova"
	if err := so.Handle(context.Background(), protocol.Make(protocol.TypeSetPassword, protocol.SetPasswordRequest{Password: &pw})); err != nil {
		t.Fatal(err)
	}

	// B cai e volta dentro da tolerância: entra sem a senha nova.
	sb.Leave()
	e.clock.Advance(30 * time.Second)
	e.mustJoin(t, "SALA0001", b)

	// C cai e só volta depois da tolerância: precisa da senha.
	sc.Leave()
	e.clock.Advance(61 * time.Second)
	_, _, err := e.join(t, "SALA0001", c)
	wantErr(t, err, protocol.ErrPasswordRequired)
}

func TestPasswordRateLimitPerIPAcrossDevices(t *testing.T) {
	e := newEnv(t)
	owner := newDev()
	e.store.AddLobby("SALA0001", owner, 15, "segredo")
	e.mustJoin(t, "SALA0001", owner, withPassword("segredo"))
	// Trocar de token a cada tentativa não escapa do limite por IP.
	for i := 0; i < 20; i++ {
		_, _, err := e.join(t, "SALA0001", newDev(), withIP("203.0.113.77"), withPassword("errada"))
		wantErr(t, err, protocol.ErrWrongPassword)
	}
	_, _, err := e.join(t, "SALA0001", newDev(), withIP("203.0.113.77"), withPassword("segredo"))
	wantErr(t, err, protocol.ErrRateLimited)
	// Outro IP continua entrando.
	e.mustJoin(t, "SALA0001", newDev(), withIP("203.0.113.78"), withPassword("segredo"))
}

func TestPasswordFailuresPruned(t *testing.T) {
	e := newEnv(t)
	owner := newDev()
	e.store.AddLobby("SALA0001", owner, 15, "segredo")
	e.mustJoin(t, "SALA0001", owner, withPassword("segredo"))
	for i := 0; i < 3; i++ {
		e.join(t, "SALA0001", newDev(), withIP("203.0.113.90"), withPassword("errada"))
	}
	e.clock.Advance(6 * time.Minute)
	e.join(t, "SALA0001", newDev(), withIP("203.0.113.91"), withPassword("errada"))
	e.mgr.pwMu.Lock()
	defer e.mgr.pwMu.Unlock()
	if n := len(e.mgr.pwFails) + len(e.mgr.ipFails); n != 2 {
		t.Fatalf("entradas de falha = %d, want 2 (só as do último IP)", n)
	}
}

func TestRecoverSchedulesLiveLobbiesForDeletion(t *testing.T) {
	e := newEnv(t)
	owner := newDev()
	e.store.AddLobby("SALA0001", owner, 15, "")
	e.store.AddLobby("SALA0002", owner, 15, "")
	if err := e.mgr.Recover(context.Background()); err != nil {
		t.Fatal(err)
	}
	// Quem estava na SALA0001 reconecta dentro da tolerância: ela sobrevive.
	e.mustJoin(t, "SALA0001", owner)
	e.clock.Advance(61 * time.Second)
	eventually(t, func() bool { return e.store.IsDeleted("SALA0002") })
	never(t, func() bool { return e.store.IsDeleted("SALA0001") })
}
