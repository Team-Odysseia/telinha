package room

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jonboulle/clockwork"

	"github.com/Team-Odysseia/telinha/apps/server/internal/lobby"
	"github.com/Team-Odysseia/telinha/apps/server/internal/protocol"
)

type mediaEnv struct {
	*env
	media *FakeMedia
}

func newMediaEnv(t *testing.T, devPublish bool) *mediaEnv {
	t.Helper()
	s := NewFakeStore()
	c := clockwork.NewFakeClock()
	fm := NewFakeMedia()
	m := NewManager(s, c, Options{
		EmptyGrace: 60 * time.Second, PasswordAttempts: 5, IPPasswordAttempts: 20, PasswordWindow: 5 * time.Minute,
		Media: fm, DevBrowserPublish: devPublish, ReadyTimeout: 15 * time.Second,
	})
	t.Cleanup(m.Shutdown)
	return &mediaEnv{env: &env{store: s, clock: c, mgr: m}, media: fm}
}

type trio struct {
	e          *mediaEnv
	a, b, c    uuid.UUID
	sa, sb, sc *Session
	ca, cb, cc *FakeConn
}

// newTrio: a (dono), b e c numa sala com publicação de teste ligada.
func newTrio(t *testing.T) *trio {
	t.Helper()
	e := newMediaEnv(t, true)
	x := &trio{e: e, a: newDev(), b: newDev(), c: newDev()}
	e.store.AddLobby("SALA0001", x.a, 15, "")
	x.sa, x.ca = e.mustJoin(t, "SALA0001", x.a)
	x.sb, x.cb = e.mustJoin(t, "SALA0001", x.b)
	x.sc, x.cc = e.mustJoin(t, "SALA0001", x.c)
	return x
}

func startStream(t *testing.T, s *Session, withAudio bool) {
	t.Helper()
	req := protocol.StreamStart{Offer: "O-" + s.MemberID(), VideoMid: "0"}
	if withAudio {
		req.AudioMid = "1"
	}
	if err := handle(s, protocol.TypeStreamStart, req); err != nil {
		t.Fatalf("stream_start: %v", err)
	}
	if err := handle(s, protocol.TypeStreamReady, struct{}{}); err != nil {
		t.Fatalf("stream_ready: %v", err)
	}
}

func streamOf(t *testing.T, c *FakeConn) protocol.StreamInfo {
	t.Helper()
	var st protocol.StreamInfo
	if !c.Last(t, protocol.TypeStreamStarted, &st) {
		t.Fatal("stream_started não recebido")
	}
	return st
}

func wantRef(t *testing.T, err *protocol.Error, code, ref string) {
	t.Helper()
	wantErr(t, err, code)
	if err.Ref != ref {
		t.Fatalf("ref = %q, want %q", err.Ref, ref)
	}
}

func TestStreamStartPublishesAndAnnouncesOnReady(t *testing.T) {
	x := newTrio(t)
	if err := handle(x.sb, protocol.TypeStreamStart, protocol.StreamStart{Offer: "OFF", VideoMid: "0", AudioMid: "1"}); err != nil {
		t.Fatal(err)
	}
	pubs := x.e.media.Calls("Publish")
	if len(pubs) != 1 || pubs[0].Arg != "OFF" || len(pubs[0].Tracks) != 2 ||
		pubs[0].Tracks[0].Mid != "0" || pubs[0].Tracks[0].TrackName != "video" ||
		pubs[0].Tracks[1].Mid != "1" || pubs[0].Tracks[1].TrackName != "audio" {
		t.Fatalf("Publish = %+v", pubs)
	}
	var ans protocol.StreamAnswer
	if !x.cb.Last(t, protocol.TypeStreamAnswer, &ans) || ans.Answer != "ANSWER:OFF" {
		t.Fatalf("stream_answer = %+v", ans)
	}
	if x.ca.Count(protocol.TypeStreamStarted) != 0 {
		t.Fatal("anunciou antes de stream_ready")
	}
	if err := handle(x.sb, protocol.TypeStreamReady, struct{}{}); err != nil {
		t.Fatal(err)
	}
	for _, c := range []*FakeConn{x.ca, x.cb, x.cc} {
		st := streamOf(t, c)
		if st.MemberID != x.b.String() || !st.HasAudio || st.Viewers != 0 || st.ID == "" {
			t.Fatalf("stream_started = %+v", st)
		}
	}
}

func TestStreamStartDisabledWithoutDevFlag(t *testing.T) {
	e := newMediaEnv(t, false)
	a := newDev()
	e.store.AddLobby("SALA0001", a, 15, "")
	sa, _ := e.mustJoin(t, "SALA0001", a)
	wantRef(t, handle(sa, protocol.TypeStreamStart, protocol.StreamStart{Offer: "O", VideoMid: "0"}), protocol.ErrPublishDisabled, protocol.RefPublish)
	if n := len(e.media.Calls("NewSession")); n != 0 {
		t.Fatalf("chamou a mídia %d vezes", n)
	}
}

func TestStreamStartRequiresSharePermission(t *testing.T) {
	x := newTrio(t)
	if err := handle(x.sa, protocol.TypeSetSharePolicy, protocol.SetSharePolicyRequest{Policy: lobby.PolicyPermitted}); err != nil {
		t.Fatal(err)
	}
	wantRef(t, handle(x.sb, protocol.TypeStreamStart, protocol.StreamStart{Offer: "O", VideoMid: "0"}), protocol.ErrShareForbidden, protocol.RefPublish)
	startStream(t, x.sa, false)
}

func TestSecondStreamStartIsRejected(t *testing.T) {
	x := newTrio(t)
	startStream(t, x.sb, false)
	wantRef(t, handle(x.sb, protocol.TypeStreamStart, protocol.StreamStart{Offer: "O", VideoMid: "0"}), protocol.ErrAlreadyStreaming, protocol.RefPublish)
}

func TestReadyTimeoutDiscardsStream(t *testing.T) {
	x := newTrio(t)
	if err := handle(x.sb, protocol.TypeStreamStart, protocol.StreamStart{Offer: "O", VideoMid: "0"}); err != nil {
		t.Fatal(err)
	}
	sess := x.e.media.Calls("Publish")[0].Session
	x.e.clock.Advance(15 * time.Second)
	eventually(t, func() bool { return x.e.media.Closed(sess) })
	if x.ca.Count(protocol.TypeStreamStarted) != 0 {
		t.Fatal("não deveria anunciar")
	}
	// Pode tentar de novo.
	if err := handle(x.sb, protocol.TypeStreamStart, protocol.StreamStart{Offer: "O", VideoMid: "0"}); err != nil {
		t.Fatalf("nova tentativa: %v", err)
	}
	// stream_ready atrasado da tentativa antiga não vale para nada: a nova ainda não foi anunciada.
}

func endedFor(t *testing.T, c *FakeConn) protocol.StreamEnded {
	t.Helper()
	var se protocol.StreamEnded
	if !c.Last(t, protocol.TypeStreamEnded, &se) {
		t.Fatal("stream_ended não recebido")
	}
	return se
}

func TestStreamStopEndsForEveryone(t *testing.T) {
	x := newTrio(t)
	startStream(t, x.sb, true)
	id := streamOf(t, x.ca).ID
	sess := x.e.media.Calls("Publish")[0].Session
	if err := handle(x.sb, protocol.TypeStreamStop, struct{}{}); err != nil {
		t.Fatal(err)
	}
	for _, c := range []*FakeConn{x.ca, x.cb, x.cc} {
		if se := endedFor(t, c); se.StreamID != id || se.Reason != protocol.ReasonStopped {
			t.Fatalf("stream_ended = %+v", se)
		}
	}
	eventually(t, func() bool { return x.e.media.Closed(sess) })
	if err := handle(x.sb, protocol.TypeStreamStop, struct{}{}); err == nil || err.Code != protocol.ErrStreamNotFound {
		t.Fatalf("parar de novo: %v", err)
	}
}

func TestLeaveEndsStream(t *testing.T) {
	x := newTrio(t)
	startStream(t, x.sb, false)
	x.sb.Leave()
	if se := endedFor(t, x.ca); se.Reason != protocol.ReasonLeft {
		t.Fatalf("stream_ended = %+v", se)
	}
}

func TestKickEndsStream(t *testing.T) {
	x := newTrio(t)
	startStream(t, x.sb, false)
	if err := handle(x.sa, protocol.TypeKick, target(x.b)); err != nil {
		t.Fatal(err)
	}
	if se := endedFor(t, x.cc); se.Reason != protocol.ReasonKicked {
		t.Fatalf("stream_ended = %+v", se)
	}
}

func TestReplacedTabEndsStream(t *testing.T) {
	x := newTrio(t)
	startStream(t, x.sb, false)
	_, nb := x.e.mustJoin(t, "SALA0001", x.b)
	if se := endedFor(t, x.ca); se.Reason != protocol.ReasonReplaced {
		t.Fatalf("stream_ended = %+v", se)
	}
	var rs protocol.RoomState
	if !nb.Last(t, protocol.TypeRoomState, &rs) || len(rs.Streams) != 0 {
		t.Fatalf("nova aba não deveria ver a transmissão antiga: %+v", rs.Streams)
	}
}

func TestRevokeShareEndsStream(t *testing.T) {
	x := newTrio(t)
	if err := handle(x.sa, protocol.TypeSetSharePolicy, protocol.SetSharePolicyRequest{Policy: lobby.PolicyPermitted}); err != nil {
		t.Fatal(err)
	}
	if err := handle(x.sa, protocol.TypeGrantShare, target(x.b)); err != nil {
		t.Fatal(err)
	}
	startStream(t, x.sb, false)
	if err := handle(x.sa, protocol.TypeRevokeShare, target(x.b)); err != nil {
		t.Fatal(err)
	}
	if se := endedFor(t, x.cc); se.Reason != protocol.ReasonPermissionRevoked {
		t.Fatalf("stream_ended = %+v", se)
	}
}

func TestPolicyPermittedEndsUngrantedStreams(t *testing.T) {
	x := newTrio(t)
	startStream(t, x.sa, false)
	startStream(t, x.sb, false)
	if err := handle(x.sa, protocol.TypeSetSharePolicy, protocol.SetSharePolicyRequest{Policy: lobby.PolicyPermitted}); err != nil {
		t.Fatal(err)
	}
	if x.cc.Count(protocol.TypeStreamEnded) != 1 {
		t.Fatalf("só a de b deveria acabar; stream_ended = %d", x.cc.Count(protocol.TypeStreamEnded))
	}
	if se := endedFor(t, x.cc); se.Reason != protocol.ReasonPermissionRevoked {
		t.Fatalf("stream_ended = %+v", se)
	}
	_, nd := x.e.mustJoin(t, "SALA0001", newDev())
	var rs protocol.RoomState
	nd.Last(t, protocol.TypeRoomState, &rs)
	if len(rs.Streams) != 1 || rs.Streams[0].MemberID != x.a.String() {
		t.Fatalf("a transmissão do dono deveria sobreviver: %+v", rs.Streams)
	}
}

func TestOwnerEndStream(t *testing.T) {
	x := newTrio(t)
	startStream(t, x.sb, false)
	wantErr(t, handle(x.sc, protocol.TypeEndStream, target(x.b)), protocol.ErrForbidden)
	if err := handle(x.sa, protocol.TypeEndStream, target(x.b)); err != nil {
		t.Fatal(err)
	}
	if se := endedFor(t, x.cb); se.Reason != protocol.ReasonEndedByOwner {
		t.Fatalf("stream_ended = %+v", se)
	}
	wantErr(t, handle(x.sa, protocol.TypeEndStream, target(x.b)), protocol.ErrStreamNotFound)
}

func TestPublishFailureReleasesReservation(t *testing.T) {
	x := newTrio(t)
	x.e.media.Fail("Publish")
	wantRef(t, handle(x.sb, protocol.TypeStreamStart, protocol.StreamStart{Offer: "O", VideoMid: "0"}), protocol.ErrMediaUnavailable, protocol.RefPublish)
	x.e.media.mu.Lock()
	delete(x.e.media.fail, "Publish")
	x.e.media.mu.Unlock()
	startStream(t, x.sb, false)
}

func TestRoomStateIncludesReadyStreams(t *testing.T) {
	x := newTrio(t)
	startStream(t, x.sb, true)
	if err := handle(x.sc, protocol.TypeStreamStart, protocol.StreamStart{Offer: "O", VideoMid: "0"}); err != nil {
		t.Fatal(err)
	}
	_, nd := x.e.mustJoin(t, "SALA0001", newDev())
	var rs protocol.RoomState
	nd.Last(t, protocol.TypeRoomState, &rs)
	if len(rs.Streams) != 1 || rs.Streams[0].MemberID != x.b.String() || !rs.Streams[0].HasAudio {
		t.Fatalf("streams = %+v", rs.Streams)
	}
}

func TestRoomStateStreamsIsEmptyArray(t *testing.T) {
	x := newTrio(t)
	_, nd := x.e.mustJoin(t, "SALA0001", newDev())
	nd.mu.Lock()
	defer nd.mu.Unlock()
	for _, e := range nd.got {
		if e.Type == protocol.TypeRoomState {
			var raw map[string]any
			if err := jsonUnmarshal(e.Payload, &raw); err != nil {
				t.Fatal(err)
			}
			if s, ok := raw["streams"].([]any); !ok || len(s) != 0 {
				t.Fatalf("streams = %#v, want []", raw["streams"])
			}
			return
		}
	}
	t.Fatal("sem room_state")
}

func TestIceRequest(t *testing.T) {
	x := newTrio(t)
	if err := handle(x.sb, protocol.TypeICERequest, struct{}{}); err != nil {
		t.Fatal(err)
	}
	var ice protocol.ICEServers
	if !x.cb.Last(t, protocol.TypeICEServers, &ice) || len(ice.ICEServers) != 2 || ice.ICEServers[1].Username != "u" {
		t.Fatalf("ice_servers = %+v", ice)
	}
	x.e.media.Fail("ICEServers")
	wantErr(t, handle(x.sb, protocol.TypeICERequest, struct{}{}), protocol.ErrMediaUnavailable)
}
