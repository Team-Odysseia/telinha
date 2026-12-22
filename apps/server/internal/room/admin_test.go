package room

import (
	"context"
	"errors"
	"net/netip"
	"testing"

	"github.com/Team-Odysseia/telinha/apps/server/internal/protocol"
)

func TestSnapshotListsRoomsMembersAndStreams(t *testing.T) {
	x := newTrio(t)
	startStream(t, x.sb, false)
	snaps := x.e.mgr.Snapshot()
	if len(snaps) != 1 || snaps[0].Code != "SALA0001" || snaps[0].Streams != 1 || len(snaps[0].Members) != 3 {
		t.Fatalf("Snapshot = %+v", snaps)
	}
	m := snaps[0].Members
	if m[0].ID != x.a || !m[0].IsOwner || m[1].ID != x.b || !m[1].Streaming || m[0].IP != defaultIP {
		t.Fatalf("membros = %+v", m)
	}
}

func TestDeleteRoomEjectsAndDeletes(t *testing.T) {
	x := newTrio(t)
	startStream(t, x.sb, false)
	if err := x.e.mgr.DeleteRoom(context.Background(), "SALA0001"); err != nil {
		t.Fatal(err)
	}
	for _, c := range []*FakeConn{x.ca, x.cb, x.cc} {
		var rm protocol.Removed
		if !c.Last(t, protocol.TypeRemoved, &rm) || rm.Reason != protocol.ReasonDeleted || !c.IsClosed() {
			t.Fatalf("removed = %+v closed=%v", rm, c.IsClosed())
		}
	}
	if !x.e.store.IsDeleted("SALA0001") {
		t.Fatal("deveria apagar no banco")
	}
	if _, _, err := x.e.join(t, "SALA0001", newDev()); err == nil || err.Code != protocol.ErrLobbyNotFound {
		t.Fatalf("entrar depois = %v", err)
	}
	if err := x.e.mgr.DeleteRoom(context.Background(), "SALA0001"); !errors.Is(err, ErrRoomNotFound) {
		t.Fatalf("apagar de novo = %v", err)
	}
}

func TestDeleteRoomNotInMemory(t *testing.T) {
	e := newMediaEnv(t, false)
	e.store.AddLobby("SALA0002", newDev(), 15, "")
	if err := e.mgr.DeleteRoom(context.Background(), "SALA0002"); err != nil {
		t.Fatal(err)
	}
	if !e.store.IsDeleted("SALA0002") {
		t.Fatal("deveria apagar no banco")
	}
}

func TestEjectDeviceAcrossRooms(t *testing.T) {
	x := newTrio(t)
	x.e.store.AddLobby("SALA0002", x.a, 15, "")
	_, cb2 := x.e.mustJoin(t, "SALA0002", x.b)
	x.e.mgr.EjectDevice(x.b)
	for _, c := range []*FakeConn{x.cb, cb2} {
		var rm protocol.Removed
		if !c.Last(t, protocol.TypeRemoved, &rm) || rm.Reason != protocol.ReasonBanned {
			t.Fatalf("removed = %+v", rm)
		}
	}
	if x.cc.IsClosed() {
		t.Fatal("c não deveria sair")
	}
}

func TestEjectIP(t *testing.T) {
	e := newMediaEnv(t, false)
	a, b, c := newDev(), newDev(), newDev()
	e.store.AddLobby("SALA0001", a, 15, "")
	_, ca := e.mustJoin(t, "SALA0001", a)
	_, cb := e.mustJoin(t, "SALA0001", b, withIP("203.0.113.9"))
	_, cc := e.mustJoin(t, "SALA0001", c, withIP("203.0.113.9"))
	e.mgr.EjectIP(netip.MustParseAddr("203.0.113.9"))
	if !cb.IsClosed() || !cc.IsClosed() || ca.IsClosed() {
		t.Fatalf("fechados: a=%v b=%v c=%v", ca.IsClosed(), cb.IsClosed(), cc.IsClosed())
	}
}
