package room

import (
	"context"
	"strings"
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
	startStream(t, x.sb, false)
	if err := handle(x.sa, protocol.TypeSetSharePolicy, protocol.SetSharePolicyRequest{Policy: lobby.PolicyPermitted}); err != nil {
		t.Fatal(err)
	}
	if se := endedFor(t, x.cc); se.Reason != protocol.ReasonPermissionRevoked {
		t.Fatalf("stream_ended = %+v", se)
	}
	// Com a sala livre, o dono transmite.
	startStream(t, x.sa, false)
}

func TestOwnerStreamSurvivesPolicyPermitted(t *testing.T) {
	x := newTrio(t)
	startStream(t, x.sa, false)
	if err := handle(x.sa, protocol.TypeSetSharePolicy, protocol.SetSharePolicyRequest{Policy: lobby.PolicyPermitted}); err != nil {
		t.Fatal(err)
	}
	if x.cc.Count(protocol.TypeStreamEnded) != 0 {
		t.Fatal("a transmissão do dono não deveria acabar")
	}
}

func TestOnlyOneStreamPerRoom(t *testing.T) {
	x := newTrio(t)
	// Reservada (ainda sem stream_ready) já ocupa a sala.
	if err := handle(x.sb, protocol.TypeStreamStart, protocol.StreamStart{Offer: "O", VideoMid: "0"}); err != nil {
		t.Fatal(err)
	}
	err := handle(x.sc, protocol.TypeStreamStart, protocol.StreamStart{Offer: "O", VideoMid: "0"})
	wantRef(t, err, protocol.ErrRoomBusy, protocol.RefPublish)
	if !strings.Contains(err.Message, "já está transmitindo") {
		t.Fatalf("mensagem = %q", err.Message)
	}
	// Nem o dono toma a vez: ele encerra e depois começa.
	wantRef(t, handle(x.sa, protocol.TypeStreamStart, protocol.StreamStart{Offer: "O", VideoMid: "0"}), protocol.ErrRoomBusy, protocol.RefPublish)
	if err := handle(x.sb, protocol.TypeStreamStop, struct{}{}); err != nil {
		t.Fatal(err)
	}
	startStream(t, x.sc, false)
}

func TestBlockShareInEveryoneMode(t *testing.T) {
	x := newTrio(t)
	startStream(t, x.sb, false)
	wantErr(t, handle(x.sc, protocol.TypeBlockShare, target(x.b)), protocol.ErrForbidden)
	wantErr(t, handle(x.sa, protocol.TypeBlockShare, target(x.a)), protocol.ErrInvalidRequest)
	if err := handle(x.sa, protocol.TypeBlockShare, target(x.b)); err != nil {
		t.Fatal(err)
	}
	if se := endedFor(t, x.cc); se.Reason != protocol.ReasonPermissionRevoked {
		t.Fatalf("bloquear deveria encerrar: %+v", se)
	}
	var mu protocol.Member
	if !x.cc.Last(t, protocol.TypeMemberUpdated, &mu) || mu.ID != x.b.String() || mu.CanShare {
		t.Fatalf("member_updated = %+v", mu)
	}
	wantRef(t, handle(x.sb, protocol.TypeStreamStart, protocol.StreamStart{Offer: "O", VideoMid: "0"}), protocol.ErrShareForbidden, protocol.RefPublish)
	if err := handle(x.sa, protocol.TypeUnblockShare, target(x.b)); err != nil {
		t.Fatal(err)
	}
	startStream(t, x.sb, false)
}

func TestShareListsSurvivePolicySwitch(t *testing.T) {
	x := newTrio(t)
	if err := handle(x.sa, protocol.TypeBlockShare, target(x.b)); err != nil {
		t.Fatal(err)
	}
	if err := handle(x.sa, protocol.TypeSetSharePolicy, protocol.SetSharePolicyRequest{Policy: lobby.PolicyPermitted}); err != nil {
		t.Fatal(err)
	}
	if err := handle(x.sa, protocol.TypeGrantShare, target(x.c)); err != nil {
		t.Fatal(err)
	}
	// Liberação: só c (e o dono).
	wantRef(t, handle(x.sb, protocol.TypeStreamStart, protocol.StreamStart{Offer: "O", VideoMid: "0"}), protocol.ErrShareForbidden, protocol.RefPublish)
	if err := handle(x.sa, protocol.TypeSetSharePolicy, protocol.SetSharePolicyRequest{Policy: lobby.PolicyEveryone}); err != nil {
		t.Fatal(err)
	}
	// De volta ao bloqueio: b continua bloqueado; c pode.
	wantRef(t, handle(x.sb, protocol.TypeStreamStart, protocol.StreamStart{Offer: "O", VideoMid: "0"}), protocol.ErrShareForbidden, protocol.RefPublish)
	startStream(t, x.sc, false)
}

func TestShareBlocksLoadedWithRoom(t *testing.T) {
	e := newMediaEnv(t, true)
	a, b := newDev(), newDev()
	l := e.store.AddLobby("SALA0001", a, 15, "")
	if err := e.store.BlockShare(context.Background(), l.ID, b, a); err != nil {
		t.Fatal(err)
	}
	sb, _ := e.mustJoin(t, "SALA0001", b)
	wantRef(t, handle(sb, protocol.TypeStreamStart, protocol.StreamStart{Offer: "O", VideoMid: "0"}), protocol.ErrShareForbidden, protocol.RefPublish)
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
	wantRef(t, handle(x.sb, protocol.TypeICERequest, struct{}{}), protocol.ErrMediaUnavailable, protocol.RefICE)
}

// watchReady faz c assistir à transmissão de b até watch_ready.
func watchReady(t *testing.T, x *trio, s *Session, conn *FakeConn, streamID, layer string) {
	t.Helper()
	if err := handle(s, protocol.TypeWatch, protocol.WatchRequest{StreamID: streamID, Layer: layer}); err != nil {
		t.Fatalf("watch: %v", err)
	}
	var off protocol.WatchOffer
	if !conn.Last(t, protocol.TypeWatchOffer, &off) || off.StreamID != streamID {
		t.Fatalf("watch_offer = %+v", off)
	}
	if err := handle(s, protocol.TypeWatchAnswer, protocol.WatchAnswer{StreamID: streamID, Answer: "ANS"}); err != nil {
		t.Fatalf("watch_answer: %v", err)
	}
}

func viewersOf(t *testing.T, c *FakeConn) protocol.StreamViewers {
	t.Helper()
	var v protocol.StreamViewers
	if !c.Last(t, protocol.TypeStreamViewers, &v) {
		t.Fatal("stream_viewers não recebido")
	}
	return v
}

func TestWatchFlow(t *testing.T) {
	x := newTrio(t)
	startStream(t, x.sb, true)
	id := streamOf(t, x.cc).ID
	pubSession := x.e.media.Calls("Publish")[0].Session
	if err := handle(x.sc, protocol.TypeWatch, protocol.WatchRequest{StreamID: id, Layer: protocol.LayerHigh}); err != nil {
		t.Fatal(err)
	}
	subs := x.e.media.Calls("Subscribe")
	if len(subs) != 1 || len(subs[0].Remote) != 2 {
		t.Fatalf("Subscribe = %+v", subs)
	}
	v, a := subs[0].Remote[0], subs[0].Remote[1]
	if v.SessionID != pubSession || v.TrackName != "video" || v.PreferredRid != "a" || a.TrackName != "audio" || a.PreferredRid != "" {
		t.Fatalf("tracks = %+v", subs[0].Remote)
	}
	var off protocol.WatchOffer
	if !x.cc.Last(t, protocol.TypeWatchOffer, &off) || off.StreamID != id || off.Offer != "OFFER:"+subs[0].Session {
		t.Fatalf("watch_offer = %+v", off)
	}
	if x.ca.Count(protocol.TypeStreamViewers) != 0 {
		t.Fatal("ainda não deveria contar como espectador")
	}
	if err := handle(x.sc, protocol.TypeWatchAnswer, protocol.WatchAnswer{StreamID: id, Answer: "ANS"}); err != nil {
		t.Fatal(err)
	}
	rn := x.e.media.Calls("Renegotiate")
	if len(rn) != 1 || rn[0].Session != subs[0].Session || rn[0].Arg != "ANS" {
		t.Fatalf("Renegotiate = %+v", rn)
	}
	var ready protocol.StreamRef
	if !x.cc.Last(t, protocol.TypeWatchReady, &ready) || ready.StreamID != id {
		t.Fatalf("watch_ready = %+v", ready)
	}
	for _, c := range []*FakeConn{x.ca, x.cb, x.cc} {
		if v := viewersOf(t, c); v.StreamID != id || v.Viewers != 1 {
			t.Fatalf("stream_viewers = %+v", v)
		}
	}
	_, nd := x.e.mustJoin(t, "SALA0001", newDev())
	var rs protocol.RoomState
	nd.Last(t, protocol.TypeRoomState, &rs)
	if len(rs.Streams) != 1 || rs.Streams[0].Viewers != 1 {
		t.Fatalf("room_state.streams = %+v", rs.Streams)
	}
}

func TestWatchLowUsesRidBAndNoAudioWhenAbsent(t *testing.T) {
	x := newTrio(t)
	startStream(t, x.sb, false)
	id := streamOf(t, x.cc).ID
	if err := handle(x.sc, protocol.TypeWatch, protocol.WatchRequest{StreamID: id, Layer: protocol.LayerLow}); err != nil {
		t.Fatal(err)
	}
	r := x.e.media.Calls("Subscribe")[0].Remote
	if len(r) != 1 || r[0].PreferredRid != "b" {
		t.Fatalf("tracks = %+v", r)
	}
}

func TestWatchInvalidLayerRejected(t *testing.T) {
	x := newTrio(t)
	startStream(t, x.sb, false)
	id := streamOf(t, x.cc).ID
	wantRef(t, handle(x.sc, protocol.TypeWatch, protocol.WatchRequest{StreamID: id, Layer: "4k"}), protocol.ErrInvalidRequest, id)
}

func TestWatchOwnStreamRejected(t *testing.T) {
	x := newTrio(t)
	startStream(t, x.sb, false)
	id := streamOf(t, x.cb).ID
	wantRef(t, handle(x.sb, protocol.TypeWatch, protocol.WatchRequest{StreamID: id, Layer: protocol.LayerHigh}), protocol.ErrInvalidRequest, id)
}

func TestWatchUnknownStream(t *testing.T) {
	x := newTrio(t)
	wantRef(t, handle(x.sc, protocol.TypeWatch, protocol.WatchRequest{StreamID: "nope", Layer: protocol.LayerHigh}), protocol.ErrStreamNotFound, "nope")
	// Transmissão ainda não pronta também não pode ser assistida.
	if err := handle(x.sb, protocol.TypeStreamStart, protocol.StreamStart{Offer: "O", VideoMid: "0"}); err != nil {
		t.Fatal(err)
	}
	x.e.env.mgr.rooms["SALA0001"].mu.Lock()
	id := x.e.env.mgr.rooms["SALA0001"].byOwner[x.b].id
	x.e.env.mgr.rooms["SALA0001"].mu.Unlock()
	wantRef(t, handle(x.sc, protocol.TypeWatch, protocol.WatchRequest{StreamID: id, Layer: protocol.LayerHigh}), protocol.ErrStreamNotFound, id)
}

func TestWatchTwiceRejected(t *testing.T) {
	x := newTrio(t)
	startStream(t, x.sb, false)
	id := streamOf(t, x.cc).ID
	watchReady(t, x, x.sc, x.cc, id, protocol.LayerHigh)
	wantRef(t, handle(x.sc, protocol.TypeWatch, protocol.WatchRequest{StreamID: id, Layer: protocol.LayerHigh}), protocol.ErrInvalidRequest, id)
}

func TestSetLayerCallsUpdate(t *testing.T) {
	x := newTrio(t)
	startStream(t, x.sb, false)
	id := streamOf(t, x.cc).ID
	watchReady(t, x, x.sc, x.cc, id, protocol.LayerHigh)
	sess := x.e.media.Calls("Subscribe")[0].Session
	if err := handle(x.sc, protocol.TypeSetLayer, protocol.WatchRequest{StreamID: id, Layer: protocol.LayerLow}); err != nil {
		t.Fatal(err)
	}
	sl := x.e.media.Calls("SetLayer")
	if len(sl) != 1 || sl[0].Session != sess || sl[0].Mids[0] != "video-"+sess || sl[0].Arg != "b" {
		t.Fatalf("SetLayer = %+v", sl)
	}
	// Mesma camada: não chama de novo.
	if err := handle(x.sc, protocol.TypeSetLayer, protocol.WatchRequest{StreamID: id, Layer: protocol.LayerLow}); err != nil {
		t.Fatal(err)
	}
	if n := len(x.e.media.Calls("SetLayer")); n != 1 {
		t.Fatalf("SetLayer chamado %d vezes", n)
	}
	wantRef(t, handle(x.sb, protocol.TypeSetLayer, protocol.WatchRequest{StreamID: id, Layer: protocol.LayerHigh}), protocol.ErrStreamNotFound, id)
}

func TestUnwatchClosesAndCounts(t *testing.T) {
	x := newTrio(t)
	startStream(t, x.sb, true)
	id := streamOf(t, x.cc).ID
	watchReady(t, x, x.sc, x.cc, id, protocol.LayerHigh)
	sess := x.e.media.Calls("Subscribe")[0].Session
	if err := handle(x.sc, protocol.TypeUnwatch, protocol.StreamRef{StreamID: id}); err != nil {
		t.Fatal(err)
	}
	eventually(t, func() bool { return x.e.media.Closed(sess) })
	for _, c := range x.e.media.Calls("CloseTracks") {
		if c.Session == sess && len(c.Mids) != 2 {
			t.Fatalf("mids fechados = %v", c.Mids)
		}
	}
	if v := viewersOf(t, x.cb); v.Viewers != 0 {
		t.Fatalf("stream_viewers = %+v", v)
	}
	// Pode voltar a assistir.
	watchReady(t, x, x.sc, x.cc, id, protocol.LayerHigh)
}

func TestStreamEndsDuringNegotiation(t *testing.T) {
	x := newTrio(t)
	startStream(t, x.sb, false)
	id := streamOf(t, x.cc).ID
	if err := handle(x.sc, protocol.TypeWatch, protocol.WatchRequest{StreamID: id, Layer: protocol.LayerHigh}); err != nil {
		t.Fatal(err)
	}
	sess := x.e.media.Calls("Subscribe")[0].Session
	if err := handle(x.sb, protocol.TypeStreamStop, struct{}{}); err != nil {
		t.Fatal(err)
	}
	var we protocol.WatchEnded
	if !x.cc.Last(t, protocol.TypeWatchEnded, &we) || we.StreamID != id || we.Reason != protocol.ReasonStopped {
		t.Fatalf("watch_ended = %+v", we)
	}
	eventually(t, func() bool { return x.e.media.Closed(sess) })
	wantRef(t, handle(x.sc, protocol.TypeWatchAnswer, protocol.WatchAnswer{StreamID: id, Answer: "A"}), protocol.ErrStreamNotFound, id)
	if n := len(x.e.media.Calls("Renegotiate")); n != 0 {
		t.Fatalf("Renegotiate chamado %d vezes", n)
	}
}

func TestStreamEndsWhileSubscribeBlocks(t *testing.T) {
	x := newTrio(t)
	startStream(t, x.sb, false)
	id := streamOf(t, x.cc).ID
	release := x.e.media.Block("Subscribe")
	done := make(chan *protocol.Error, 1)
	go func() {
		done <- handle(x.sc, protocol.TypeWatch, protocol.WatchRequest{StreamID: id, Layer: protocol.LayerHigh})
	}()
	eventually(t, func() bool { return len(x.e.media.Calls("Subscribe")) == 1 })
	if err := handle(x.sb, protocol.TypeStreamStop, struct{}{}); err != nil {
		t.Fatal(err)
	}
	close(release)
	wantRef(t, <-done, protocol.ErrStreamNotFound, id)
	sess := x.e.media.Calls("Subscribe")[0].Session
	eventually(t, func() bool { return x.e.media.Closed(sess) })
	if x.cc.Count(protocol.TypeWatchOffer) != 0 {
		t.Fatal("não deveria mandar watch_offer")
	}
}

func TestWatcherLeaveClosesWatches(t *testing.T) {
	x := newTrio(t)
	startStream(t, x.sb, false)
	id := streamOf(t, x.cc).ID
	watchReady(t, x, x.sc, x.cc, id, protocol.LayerHigh)
	sess := x.e.media.Calls("Subscribe")[0].Session
	x.sc.Leave()
	eventually(t, func() bool { return x.e.media.Closed(sess) })
	if v := viewersOf(t, x.cb); v.Viewers != 0 {
		t.Fatalf("stream_viewers = %+v", v)
	}
}

func TestWatcherReplacedTabClosesWatches(t *testing.T) {
	x := newTrio(t)
	startStream(t, x.sb, false)
	id := streamOf(t, x.cc).ID
	watchReady(t, x, x.sc, x.cc, id, protocol.LayerHigh)
	sess := x.e.media.Calls("Subscribe")[0].Session
	x.e.mustJoin(t, "SALA0001", x.c)
	eventually(t, func() bool { return x.e.media.Closed(sess) })
	if v := viewersOf(t, x.cb); v.Viewers != 0 {
		t.Fatalf("stream_viewers = %+v", v)
	}
}

func TestRenegotiateFailure(t *testing.T) {
	x := newTrio(t)
	startStream(t, x.sb, false)
	id := streamOf(t, x.cc).ID
	if err := handle(x.sc, protocol.TypeWatch, protocol.WatchRequest{StreamID: id, Layer: protocol.LayerHigh}); err != nil {
		t.Fatal(err)
	}
	sess := x.e.media.Calls("Subscribe")[0].Session
	x.e.media.Fail("Renegotiate")
	wantRef(t, handle(x.sc, protocol.TypeWatchAnswer, protocol.WatchAnswer{StreamID: id, Answer: "A"}), protocol.ErrMediaUnavailable, id)
	eventually(t, func() bool { return x.e.media.Closed(sess) })
	x.e.media.mu.Lock()
	delete(x.e.media.fail, "Renegotiate")
	x.e.media.mu.Unlock()
	watchReady(t, x, x.sc, x.cc, id, protocol.LayerHigh)
}

func TestSubscribeFailureReleasesWatch(t *testing.T) {
	x := newTrio(t)
	startStream(t, x.sb, false)
	id := streamOf(t, x.cc).ID
	x.e.media.Fail("Subscribe")
	wantRef(t, handle(x.sc, protocol.TypeWatch, protocol.WatchRequest{StreamID: id, Layer: protocol.LayerHigh}), protocol.ErrMediaUnavailable, id)
	x.e.media.mu.Lock()
	delete(x.e.media.fail, "Subscribe")
	x.e.media.mu.Unlock()
	watchReady(t, x, x.sc, x.cc, id, protocol.LayerHigh)
}
