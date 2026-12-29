package room

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/Team-Odysseia/telinha/apps/server/internal/protocol"
)

func handle(s *Session, typ string, payload any) *protocol.Error {
	return s.Handle(context.Background(), protocol.Make(typ, payload))
}

func target(id uuid.UUID) protocol.TargetRequest {
	return protocol.TargetRequest{MemberID: id.String()}
}

func setup3(t *testing.T) (*env, uuid.UUID, uuid.UUID, uuid.UUID, *Session, *Session, *FakeConn, *FakeConn) {
	t.Helper()
	e := newEnv(t)
	a, b, c := newDev(), newDev(), newDev()
	e.store.AddLobby("SALA0001", a, 15, "")
	sa, ca := e.mustJoin(t, "SALA0001", a)
	sb, cb := e.mustJoin(t, "SALA0001", b, withIP("198.51.100.20"))
	e.mustJoin(t, "SALA0001", c)
	return e, a, b, c, sa, sb, ca, cb
}

func TestNonOwnerCannotModerate(t *testing.T) {
	_, a, _, c, _, sb, _, _ := setup3(t)
	pw := "x"
	msgs := map[string]any{
		protocol.TypeKick:           target(c),
		protocol.TypeBan:            target(c),
		protocol.TypeTransferOwner:  target(c),
		protocol.TypeSetSharePolicy: protocol.SetSharePolicyRequest{Policy: "permitted"},
		protocol.TypeGrantShare:     target(a),
		protocol.TypeRevokeShare:    target(a),
		protocol.TypeBlockShare:     target(c),
		protocol.TypeUnblockShare:   target(c),
		protocol.TypeSetPassword:    protocol.SetPasswordRequest{Password: &pw},
	}
	for typ, payload := range msgs {
		wantErr(t, handle(sb, typ, payload), protocol.ErrForbidden)
	}
}

func TestKickThenRejoin(t *testing.T) {
	e, _, b, _, sa, _, ca, cb := setup3(t)
	if err := handle(sa, protocol.TypeKick, target(b)); err != nil {
		t.Fatal(err)
	}
	var rm protocol.Removed
	if !cb.Last(t, protocol.TypeRemoved, &rm) || rm.Reason != protocol.ReasonKicked || !cb.IsClosed() {
		t.Fatalf("alvo: removed=%+v closed=%v", rm, cb.IsClosed())
	}
	var left protocol.MemberLeft
	if !ca.Last(t, protocol.TypeMemberLeft, &left) || left.Reason != protocol.ReasonKicked || left.MemberID != b.String() {
		t.Fatalf("member_left = %+v", left)
	}
	e.mustJoin(t, "SALA0001", b)
}

func TestBanBlocksRejoinAndFlagsIP(t *testing.T) {
	e, _, b, _, sa, _, ca, cb := setup3(t)
	if err := handle(sa, protocol.TypeBan, target(b)); err != nil {
		t.Fatal(err)
	}
	var rm protocol.Removed
	if !cb.Last(t, protocol.TypeRemoved, &rm) || rm.Reason != protocol.ReasonBanned {
		t.Fatalf("removed = %+v", rm)
	}
	var left protocol.MemberLeft
	if !ca.Last(t, protocol.TypeMemberLeft, &left) || left.Reason != protocol.ReasonBanned {
		t.Fatalf("member_left = %+v", left)
	}
	_, _, err := e.join(t, "SALA0001", b, withIP("198.51.100.20"))
	wantErr(t, err, protocol.ErrBanned)

	e.mustJoin(t, "SALA0001", newDev(), withIP("198.51.100.20"))
	var m protocol.Member
	if !ca.Last(t, protocol.TypeMemberJoined, &m) || !m.SuspectedEvader {
		t.Fatalf("dono não viu o suspeito: %+v", m)
	}
}

func TestTransferOwner(t *testing.T) {
	e, a, b, c, sa, sb, _, cb := setup3(t)
	if err := handle(sa, protocol.TypeTransferOwner, target(b)); err != nil {
		t.Fatal(err)
	}
	var oc protocol.OwnerChanged
	if !cb.Last(t, protocol.TypeOwnerChanged, &oc) || oc.MemberID != b.String() {
		t.Fatalf("owner_changed = %+v", oc)
	}
	if e.store.Owner("SALA0001") != b {
		t.Fatal("dono não gravado")
	}
	wantErr(t, handle(sa, protocol.TypeKick, target(c)), protocol.ErrForbidden)
	if err := handle(sb, protocol.TypeKick, target(a)); err != nil {
		t.Fatalf("novo dono não conseguiu expulsar: %v", err)
	}
}

func TestSharePolicyPermitted(t *testing.T) {
	_, a, b, _, sa, _, ca, _ := setup3(t)
	if err := handle(sa, protocol.TypeSetSharePolicy, protocol.SetSharePolicyRequest{Policy: "permitted"}); err != nil {
		t.Fatal(err)
	}
	var li protocol.LobbyInfo
	if !ca.Last(t, protocol.TypeLobbyUpdated, &li) || li.SharePolicy != "permitted" {
		t.Fatalf("lobby_updated = %+v", li)
	}
	lastFor := func(id uuid.UUID) protocol.Member {
		ca.mu.Lock()
		defer ca.mu.Unlock()
		for i := len(ca.got) - 1; i >= 0; i-- {
			if ca.got[i].Type == protocol.TypeMemberUpdated {
				var m protocol.Member
				_ = jsonUnmarshal(ca.got[i].Payload, &m)
				if m.ID == id.String() {
					return m
				}
			}
		}
		t.Fatalf("sem member_updated de %s", id)
		return protocol.Member{}
	}
	if lastFor(b).CanShare {
		t.Fatal("B ainda pode transmitir")
	}
	wantErr(t, handle(sa, protocol.TypeSetSharePolicy, protocol.SetSharePolicyRequest{Policy: "qualquer"}), protocol.ErrInvalidRequest)

	if err := handle(sa, protocol.TypeGrantShare, target(b)); err != nil {
		t.Fatal(err)
	}
	if !lastFor(b).CanShare {
		t.Fatal("grant não liberou B")
	}
	if err := handle(sa, protocol.TypeRevokeShare, target(b)); err != nil {
		t.Fatal(err)
	}
	if lastFor(b).CanShare {
		t.Fatal("revoke não bloqueou B")
	}
	_ = a
}

func TestSetPasswordKeepsMembers(t *testing.T) {
	e, _, _, _, sa, _, ca, cb := setup3(t)
	pw := "nova"
	if err := handle(sa, protocol.TypeSetPassword, protocol.SetPasswordRequest{Password: &pw}); err != nil {
		t.Fatal(err)
	}
	var li protocol.LobbyInfo
	if !cb.Last(t, protocol.TypeLobbyUpdated, &li) || !li.HasPassword {
		t.Fatalf("lobby_updated = %+v", li)
	}
	if cb.IsClosed() || ca.Count(protocol.TypeMemberLeft) != 0 {
		t.Fatal("alguém foi expulso ao trocar a senha")
	}
	_, _, err := e.join(t, "SALA0001", newDev())
	wantErr(t, err, protocol.ErrPasswordRequired)
	e.mustJoin(t, "SALA0001", newDev(), withPassword("nova"))

	if err := handle(sa, protocol.TypeSetPassword, protocol.SetPasswordRequest{Password: nil}); err != nil {
		t.Fatal(err)
	}
	e.mustJoin(t, "SALA0001", newDev())

	empty := ""
	wantErr(t, handle(sa, protocol.TypeSetPassword, protocol.SetPasswordRequest{Password: &empty}), protocol.ErrInvalidRequest)
}

func TestSelfTargetInvalid(t *testing.T) {
	_, a, _, _, sa, _, _, _ := setup3(t)
	for _, typ := range []string{protocol.TypeKick, protocol.TypeBan, protocol.TypeTransferOwner} {
		wantErr(t, handle(sa, typ, target(a)), protocol.ErrInvalidRequest)
	}
	wantErr(t, handle(sa, protocol.TypeKick, target(newDev())), protocol.ErrInvalidRequest)
	wantErr(t, handle(sa, protocol.TypeKick, protocol.TargetRequest{MemberID: "lixo"}), protocol.ErrInvalidRequest)
}

func TestNonOwnerSetPasswordDoesNotHash(t *testing.T) {
	_, _, _, _, _, sb, _, _ := setup3(t)
	calls := 0
	orig := hashPassword
	hashPassword = func(pw string) (string, error) { calls++; return orig(pw) }
	t.Cleanup(func() { hashPassword = orig })

	pw := "x"
	wantErr(t, handle(sb, protocol.TypeSetPassword, protocol.SetPasswordRequest{Password: &pw}), protocol.ErrForbidden)
	if calls != 0 {
		t.Fatalf("não-dono gerou %d hashes argon2", calls)
	}
}
