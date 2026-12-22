package room

import (
	"context"
	"encoding/json"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jonboulle/clockwork"

	"github.com/Team-Odysseia/telinha/apps/server/internal/cloudflare"
	"github.com/Team-Odysseia/telinha/apps/server/internal/protocol"
)

// Media é o que a sala usa da Cloudflare (implementado por *cloudflare.Client).
type Media interface {
	NewSession(ctx context.Context) (string, error)
	Publish(ctx context.Context, sessionID, offerSDP string, tracks []cloudflare.LocalTrack) (string, error)
	Subscribe(ctx context.Context, sessionID string, tracks []cloudflare.RemoteTrack) (cloudflare.Subscription, error)
	Renegotiate(ctx context.Context, sessionID, answerSDP string) error
	SetLayer(ctx context.Context, sessionID, mid, rid string) error
	CloseTracks(ctx context.Context, sessionID string, mids []string) error
	ICEServers(ctx context.Context) ([]cloudflare.ICEServer, error)
}

const (
	trackVideo = "video"
	trackAudio = "audio"
)

var (
	errMediaUnavailable = protocol.NewError(protocol.ErrMediaUnavailable, "A transmissão não está disponível agora. Tente de novo.")
	errStreamNotFound   = protocol.NewError(protocol.ErrStreamNotFound, "Essa transmissão não existe mais.")
)

// stream é uma transmissão na sala. Fica reservada (session vazia) enquanto a
// Cloudflare responde, e só é anunciada depois de stream_ready.
type stream struct {
	id         string
	owner      uuid.UUID
	session    string
	videoMid   string
	audioMid   string
	hasAudio   bool
	ready      bool
	ended      bool
	startedAt  time.Time
	readyTimer clockwork.Timer
	watchers   map[uuid.UUID]*watch
}

// watch é a assinatura de um membro a uma transmissão.
type watch struct {
	session  string
	videoMid string
	mids     []string
	layer    string
	ready    bool
	gone     bool
}

type closeJob struct {
	session string
	mids    []string
}

func (st *stream) info() protocol.StreamInfo {
	return protocol.StreamInfo{ID: st.id, MemberID: st.owner.String(), HasAudio: st.hasAudio, Viewers: st.viewers(), StartedAt: st.startedAt}
}

func (st *stream) viewers() int {
	n := 0
	for _, w := range st.watchers {
		if w.ready {
			n++
		}
	}
	return n
}

func (st *stream) publisherMids() []string {
	mids := []string{st.videoMid}
	if st.audioMid != "" {
		mids = append(mids, st.audioMid)
	}
	return mids
}

var mediaTypes = map[string]bool{
	protocol.TypeICERequest:  true,
	protocol.TypeStreamStart: true,
	protocol.TypeStreamReady: true,
	protocol.TypeStreamStop:  true,
	protocol.TypeWatch:       true,
	protocol.TypeWatchAnswer: true,
	protocol.TypeSetLayer:    true,
	protocol.TypeUnwatch:     true,
}

// activeLocked diz se a sessão ainda é a presença atual do membro.
func (r *Room) activeLocked(s *Session) *member {
	m := r.members[s.id]
	if s.left || m == nil || m.session != s {
		return nil
	}
	return m
}

func (s *Session) handleMedia(ctx context.Context, env protocol.Envelope) *protocol.Error {
	switch env.Type {
	case protocol.TypeICERequest:
		return s.iceRequest(ctx)
	case protocol.TypeStreamStart:
		return s.streamStart(ctx, env.Payload)
	case protocol.TypeStreamReady:
		return s.streamReady()
	case protocol.TypeStreamStop:
		return s.streamStop()
	case protocol.TypeWatch:
		return s.watch(ctx, env.Payload)
	case protocol.TypeWatchAnswer:
		return s.watchAnswer(ctx, env.Payload)
	case protocol.TypeSetLayer:
		return s.setLayer(ctx, env.Payload)
	case protocol.TypeUnwatch:
		return s.unwatch(env.Payload)
	}
	return errInvalid
}

func (s *Session) iceRequest(ctx context.Context) *protocol.Error {
	r := s.room
	r.mu.Lock()
	m := r.activeLocked(s)
	r.mu.Unlock()
	if m == nil {
		return errInvalid
	}
	if r.mgr.opts.Media == nil {
		return errMediaUnavailable
	}
	servers, err := r.mgr.opts.Media.ICEServers(ctx)
	if err != nil {
		slog.Warn("ICE servers indisponíveis", "err", err)
		return errMediaUnavailable
	}
	out := make([]protocol.ICEServer, len(servers))
	for i, sv := range servers {
		out[i] = protocol.ICEServer{URLs: sv.URLs, Username: sv.Username, Credential: sv.Credential}
	}
	m.conn.Send(protocol.Make(protocol.TypeICEServers, protocol.ICEServers{ICEServers: out}))
	return nil
}

func (s *Session) streamStart(ctx context.Context, payload json.RawMessage) *protocol.Error {
	r := s.room
	if !r.mgr.opts.DevBrowserPublish {
		return protocol.NewError(protocol.ErrPublishDisabled, "Transmitir pelo navegador não está disponível.").WithRef(protocol.RefPublish)
	}
	media := r.mgr.opts.Media
	if media == nil {
		return errMediaUnavailable.WithRef(protocol.RefPublish)
	}
	var req protocol.StreamStart
	if json.Unmarshal(payload, &req) != nil || req.Offer == "" || req.VideoMid == "" {
		return errInvalid.WithRef(protocol.RefPublish)
	}

	// 1. Reserva, sob o lock.
	r.mu.Lock()
	if r.activeLocked(s) == nil {
		r.mu.Unlock()
		return errInvalid.WithRef(protocol.RefPublish)
	}
	if !r.canShare(s.id) {
		r.mu.Unlock()
		return protocol.NewError(protocol.ErrShareForbidden, "Você não tem permissão para transmitir nesta sala.").WithRef(protocol.RefPublish)
	}
	if r.byOwner[s.id] != nil {
		r.mu.Unlock()
		return protocol.NewError(protocol.ErrAlreadyStreaming, "Você já está transmitindo.").WithRef(protocol.RefPublish)
	}
	st := &stream{id: uuid.NewString(), owner: s.id, videoMid: req.VideoMid, audioMid: req.AudioMid,
		hasAudio: req.AudioMid != "", watchers: map[uuid.UUID]*watch{}}
	r.streams[st.id] = st
	r.byOwner[s.id] = st
	r.mu.Unlock()

	// 2. Cloudflare, fora do lock.
	tracks := []cloudflare.LocalTrack{{Mid: req.VideoMid, TrackName: trackVideo}}
	if req.AudioMid != "" {
		tracks = append(tracks, cloudflare.LocalTrack{Mid: req.AudioMid, TrackName: trackAudio})
	}
	session, err := media.NewSession(ctx)
	var answer string
	if err == nil {
		answer, err = media.Publish(ctx, session, req.Offer, tracks)
	}

	// 3. Confirma, sob o lock.
	r.mu.Lock()
	defer r.mu.Unlock()
	if st.ended {
		if session != "" && err == nil {
			r.closeAsync([]closeJob{{session, st.publisherMids()}})
		}
		return errStreamNotFound.WithRef(protocol.RefPublish)
	}
	if err != nil {
		slog.Warn("falha ao publicar na Cloudflare", "err", err)
		r.dropStreamLocked(st)
		return errMediaUnavailable.WithRef(protocol.RefPublish)
	}
	st.session = session
	st.readyTimer = r.mgr.clock.AfterFunc(r.mgr.readyTimeout(), func() {
		r.mu.Lock()
		defer r.mu.Unlock()
		if !st.ended && !st.ready {
			r.endStreamLocked(st, protocol.ReasonFailed)
		}
	})
	if m := r.activeLocked(s); m != nil {
		m.conn.Send(protocol.Make(protocol.TypeStreamAnswer, protocol.StreamAnswer{Answer: answer}))
	}
	return nil
}

func (s *Session) streamReady() *protocol.Error {
	r := s.room
	r.mu.Lock()
	defer r.mu.Unlock()
	st := r.byOwner[s.id]
	if r.activeLocked(s) == nil || st == nil || st.session == "" {
		return errStreamNotFound.WithRef(protocol.RefPublish)
	}
	if st.ready {
		return nil
	}
	st.ready = true
	if st.readyTimer != nil {
		st.readyTimer.Stop()
	}
	st.startedAt = r.mgr.clock.Now()
	r.broadcast(protocol.Make(protocol.TypeStreamStarted, st.info()), uuid.Nil)
	return nil
}

func (s *Session) streamStop() *protocol.Error {
	r := s.room
	r.mu.Lock()
	defer r.mu.Unlock()
	st := r.byOwner[s.id]
	if r.activeLocked(s) == nil || st == nil {
		return errStreamNotFound.WithRef(protocol.RefPublish)
	}
	r.endStreamLocked(st, protocol.ReasonStopped)
	return nil
}

// dropStreamLocked desfaz uma reserva que nunca chegou à Cloudflare.
func (r *Room) dropStreamLocked(st *stream) {
	st.ended = true
	delete(r.streams, st.id)
	if r.byOwner[st.owner] == st {
		delete(r.byOwner, st.owner)
	}
}

// endStreamLocked encerra a transmissão para todos e fecha as tracks na
// Cloudflare (em segundo plano, para não segurar o lock).
func (r *Room) endStreamLocked(st *stream, reason string) {
	if st.ended {
		return
	}
	r.dropStreamLocked(st)
	if st.readyTimer != nil {
		st.readyTimer.Stop()
	}
	ended := protocol.Make(protocol.TypeStreamEnded, protocol.StreamEnded{StreamID: st.id, Reason: reason})
	if st.ready {
		r.broadcast(ended, uuid.Nil)
	} else if m := r.members[st.owner]; m != nil {
		m.conn.Send(ended)
	}
	var jobs []closeJob
	if st.session != "" {
		jobs = append(jobs, closeJob{st.session, st.publisherMids()})
	}
	for id, w := range st.watchers {
		w.gone = true
		if m := r.members[id]; m != nil {
			m.conn.Send(protocol.Make(protocol.TypeWatchEnded, protocol.WatchEnded{StreamID: st.id, Reason: reason}))
		}
		if w.session != "" {
			jobs = append(jobs, closeJob{w.session, w.mids})
		}
	}
	r.closeAsync(jobs)
}

// enforceShareLocked encerra transmissões de quem perdeu a permissão.
func (r *Room) enforceShareLocked() {
	for id, st := range r.byOwner {
		if !r.canShare(id) {
			r.endStreamLocked(st, protocol.ReasonPermissionRevoked)
		}
	}
}

func (r *Room) closeAsync(jobs []closeJob) {
	media := r.mgr.opts.Media
	if media == nil || len(jobs) == 0 {
		return
	}
	go func() {
		for _, j := range jobs {
			if len(j.mids) == 0 {
				continue
			}
			if err := media.CloseTracks(context.Background(), j.session, j.mids); err != nil {
				slog.Warn("falha ao fechar tracks na Cloudflare", "session", j.session, "err", err)
			}
		}
	}()
}

func (r *Room) streamsInfoLocked() []protocol.StreamInfo {
	out := []protocol.StreamInfo{}
	for _, st := range r.streams {
		if st.ready {
			out = append(out, st.info())
		}
	}
	return out
}

// Assistir (implementado na Task 4).
func (s *Session) watch(context.Context, json.RawMessage) *protocol.Error       { return errInvalid }
func (s *Session) watchAnswer(context.Context, json.RawMessage) *protocol.Error { return errInvalid }
func (s *Session) setLayer(context.Context, json.RawMessage) *protocol.Error    { return errInvalid }
func (s *Session) unwatch(json.RawMessage) *protocol.Error                      { return errInvalid }
