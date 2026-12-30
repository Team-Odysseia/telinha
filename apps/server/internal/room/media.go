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
	pub        Conn // conexão do app que publica (nil: o próprio navegador)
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

	// Corte por ociosidade (sem espectadores).
	idleWarnTimer, idleStopTimer clockwork.Timer
	idleGen                      int

	// Prévia: a última foto enviada pelo publicador.
	preview   string
	previewAt time.Time

	// Camada 360p sob demanda. lowAsked: pedimos ao publicador que a ligue
	// (ou ela está sempre ligada, em publicadores antigos); lowOn: ele
	// confirmou que está saindo. lowOffTimer desliga quando ninguém a quer.
	lowOnDemand bool
	lowAsked    bool
	lowOn       bool
	lowOffTimer clockwork.Timer
	lowGen      int
}

// watch é a assinatura de um membro a uma transmissão.
type watch struct {
	// Medição: bytes estimados, reportados pelo site e já somados ao orçamento.
	estimated, reported, counted int64
	readyAt, meteredAt           time.Time
	rid                          string // camada que a Cloudflare está enviando (a real)

	session  string
	videoMid string
	mids     []string
	layer    string // camada pedida pelo cliente (a desejada é effectiveRid(layer))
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
	protocol.TypeUsageReport: true,
	protocol.TypeLowLayerAck: true,
}

// IsMediaType diz se a mensagem é de mídia: essas falam com a Cloudflare e
// podem demorar, então o WebSocket as trata fora do laço de leitura. A prévia
// (stream_preview_send) não é: só passa pela memória.
func IsMediaType(typ string) bool { return mediaTypes[typ] }

// activeLocked diz se a sessão ainda é a presença atual do membro.
// activeLocked devolve o membro da sessão, se ela ainda vale. Na tolerância de
// reconexão (away) a sessão caída continua valendo: é por ela que o app pareado
// segue mandando na transmissão (parar, prévia, 360p) até o navegador voltar.
func (r *Room) activeLocked(s *Session) *member {
	m := r.members[s.id]
	if m == nil || m.session != s || (s.left && !m.away) {
		return nil
	}
	return m
}

func (s *Session) handleMedia(ctx context.Context, env protocol.Envelope) *protocol.Error {
	switch env.Type {
	case protocol.TypeICERequest:
		return s.iceRequest(ctx, nil)
	case protocol.TypeStreamStart:
		return s.streamStart(ctx, env.Payload, nil)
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
	case protocol.TypeUsageReport:
		return s.usageReport(env.Payload)
	case protocol.TypeLowLayerAck:
		return s.lowLayerAck(ctx, env.Payload, nil)
	case protocol.TypeStreamPreviewSend:
		return s.streamPreview(env.Payload, nil)
	}
	return errInvalid
}

func (s *Session) iceRequest(ctx context.Context, out Conn) *protocol.Error {
	r := s.room
	r.mu.Lock()
	m := r.activeLocked(s)
	r.mu.Unlock()
	if m == nil {
		return errInvalid
	}
	if r.mgr.opts.Media == nil {
		return errMediaUnavailable.WithRef(protocol.RefICE)
	}
	servers, err := r.mgr.opts.Media.ICEServers(ctx)
	if err != nil {
		slog.Warn("ICE servers indisponíveis", "err", err)
		return errMediaUnavailable.WithRef(protocol.RefICE)
	}
	list := make([]protocol.ICEServer, len(servers))
	for i, sv := range servers {
		list[i] = protocol.ICEServer{URLs: sv.URLs, Username: sv.Username, Credential: sv.Credential}
	}
	replyTo(out, m).Send(protocol.Make(protocol.TypeICEServers, protocol.ICEServers{ICEServers: list}))
	return nil
}

// streamStart publica. out != nil: pedido do app pareado (respostas vão para
// ele e a trava de publicação pelo navegador não vale).
func (s *Session) streamStart(ctx context.Context, payload json.RawMessage, out Conn) *protocol.Error {
	r := s.room
	if out == nil && !r.mgr.opts.DevBrowserPublish {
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
	if r.mgr.budgetLocked() {
		return errBudgetLocked.WithRef(protocol.RefPublish)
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
	if other := r.busyLocked(s.id, false); other != nil {
		r.mu.Unlock()
		return roomBusyErr(other)
	}
	st := &stream{pub: out, id: uuid.NewString(), owner: s.id, videoMid: req.VideoMid, audioMid: req.AudioMid,
		hasAudio: req.AudioMid != "", watchers: map[uuid.UUID]*watch{},
		// Publicador antigo: as duas camadas sempre ligadas.
		lowOnDemand: req.LowOnDemand, lowAsked: !req.LowOnDemand, lowOn: !req.LowOnDemand}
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
		replyTo(out, m).Send(protocol.Make(protocol.TypeStreamAnswer, protocol.StreamAnswer{Answer: answer}))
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
	if st.preview != "" {
		r.broadcast(protocol.Make(protocol.TypeStreamPreview, protocol.StreamPreview{StreamID: st.id, Image: st.preview}), uuid.Nil)
	}
	r.updateIdleLocked(st)
	r.changedAllLocked() // os apps dos outros passam a mostrar "Fulano está transmitindo"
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
	r.stopIdleLocked(st)
	r.stopLowOffLocked(st)
	ended := protocol.Make(protocol.TypeStreamEnded, protocol.StreamEnded{StreamID: st.id, Reason: reason})
	if st.ready {
		r.broadcast(ended, uuid.Nil)
	} else if m := r.members[st.owner]; m != nil {
		m.conn.Send(ended)
	}
	if st.pub != nil {
		st.pub.Send(ended)
	}
	if st.ready {
		r.changedAllLocked()
	} else {
		r.changedLocked(st.owner)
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

var layerRid = map[string]string{protocol.LayerHigh: "a", protocol.LayerLow: "b"}

func (s *Session) watch(ctx context.Context, payload json.RawMessage) *protocol.Error {
	r := s.room
	var req protocol.WatchRequest
	if json.Unmarshal(payload, &req) != nil || req.StreamID == "" {
		return errInvalid
	}
	ref := req.StreamID
	if _, ok := layerRid[req.Layer]; !ok {
		return errInvalid.WithRef(ref)
	}
	media := r.mgr.opts.Media
	if media == nil {
		return errMediaUnavailable.WithRef(ref)
	}
	if r.mgr.budgetLocked() {
		return errBudgetLocked.WithRef(ref)
	}

	r.mu.Lock()
	if r.activeLocked(s) == nil {
		r.mu.Unlock()
		return errInvalid.WithRef(ref)
	}
	st := r.streams[req.StreamID]
	if st == nil || !st.ready {
		r.mu.Unlock()
		return errStreamNotFound.WithRef(ref)
	}
	if st.owner == s.id || st.watchers[s.id] != nil {
		r.mu.Unlock()
		return errInvalid.WithRef(ref)
	}
	w := &watch{layer: req.Layer}
	w.rid = r.targetRidLocked(st, w)
	st.watchers[s.id] = w
	r.updateLowLocked(st)
	pubSession, hasAudio, rid := st.session, st.hasAudio, w.rid
	r.mu.Unlock()

	tracks := []cloudflare.RemoteTrack{{SessionID: pubSession, TrackName: trackVideo, PreferredRid: rid}}
	if hasAudio {
		tracks = append(tracks, cloudflare.RemoteTrack{SessionID: pubSession, TrackName: trackAudio})
	}
	session, err := media.NewSession(ctx)
	var sub cloudflare.Subscription
	if err == nil {
		sub, err = media.Subscribe(ctx, session, tracks)
	}
	if err == nil && sub.OfferSDP == "" {
		err = errNoOffer
	}
	var mids []string
	for _, m := range sub.Mids {
		mids = append(mids, m)
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	if w.gone {
		r.closeAsync([]closeJob{{session, mids}})
		return errStreamNotFound.WithRef(ref)
	}
	if err != nil {
		slog.Warn("falha ao assinar na Cloudflare", "err", err)
		delete(st.watchers, s.id)
		r.updateLowLocked(st)
		r.closeAsync([]closeJob{{session, mids}})
		return errMediaUnavailable.WithRef(ref)
	}
	w.session, w.videoMid, w.mids = session, sub.Mids[trackVideo], mids
	if m := r.activeLocked(s); m != nil {
		m.conn.Send(protocol.Make(protocol.TypeWatchOffer, protocol.WatchOffer{StreamID: st.id, Offer: sub.OfferSDP}))
	}
	return nil
}

var errNoOffer = errorString("cloudflare: assinatura sem oferta SDP")

type errorString string

func (e errorString) Error() string { return string(e) }

// watchLocked devolve a transmissão e a assinatura negociada de s, se existirem.
func (r *Room) watchLocked(s *Session, streamID string) (*stream, *watch) {
	if r.activeLocked(s) == nil {
		return nil, nil
	}
	st := r.streams[streamID]
	if st == nil {
		return nil, nil
	}
	w := st.watchers[s.id]
	if w == nil || w.gone || w.session == "" {
		return nil, nil
	}
	return st, w
}

func (s *Session) watchAnswer(ctx context.Context, payload json.RawMessage) *protocol.Error {
	r := s.room
	var req protocol.WatchAnswer
	if json.Unmarshal(payload, &req) != nil || req.StreamID == "" || req.Answer == "" {
		return errInvalid
	}
	ref := req.StreamID
	r.mu.Lock()
	st, w := r.watchLocked(s, req.StreamID)
	if w == nil {
		r.mu.Unlock()
		return errStreamNotFound.WithRef(ref)
	}
	if w.ready {
		r.mu.Unlock()
		return errInvalid.WithRef(ref)
	}
	session := w.session
	r.mu.Unlock()

	err := r.mgr.opts.Media.Renegotiate(ctx, session, req.Answer)

	r.mu.Lock()
	if w.gone {
		r.mu.Unlock()
		return errStreamNotFound.WithRef(ref)
	}
	if err != nil {
		slog.Warn("falha ao renegociar na Cloudflare", "err", err)
		r.removeWatchLocked(st, s.id, w)
		r.mu.Unlock()
		return errMediaUnavailable.WithRef(ref)
	}
	w.ready = true
	w.readyAt = r.mgr.clock.Now()
	w.meteredAt = w.readyAt
	if m := r.activeLocked(s); m != nil {
		m.conn.Send(protocol.Make(protocol.TypeWatchReady, protocol.StreamRef{StreamID: st.id}))
	}
	r.broadcastViewersLocked(st)
	// A camada pode ter mudado durante a negociação (360p ligado, teto do admin).
	jobs := r.layerJobsLocked(st, w)
	r.mu.Unlock()
	r.mgr.applyLayerJobs(ctx, jobs)
	return nil
}

func (s *Session) setLayer(ctx context.Context, payload json.RawMessage) *protocol.Error {
	r := s.room
	var req protocol.WatchRequest
	if json.Unmarshal(payload, &req) != nil || req.StreamID == "" {
		return errInvalid
	}
	ref := req.StreamID
	if _, ok := layerRid[req.Layer]; !ok {
		return errInvalid.WithRef(ref)
	}
	r.mu.Lock()
	st, w := r.watchLocked(s, req.StreamID)
	if w == nil {
		r.mu.Unlock()
		return errStreamNotFound.WithRef(ref)
	}
	w.layer = req.Layer
	r.updateLowLocked(st)
	rid := r.targetRidLocked(st, w)
	if w.rid == rid {
		r.mu.Unlock()
		return nil
	}
	job := layerJob{r, st, w, w.session, w.videoMid, rid}
	r.mu.Unlock()

	if err := r.mgr.applyLayerJobs(ctx, []layerJob{job}); err != nil {
		return errMediaUnavailable.WithRef(ref)
	}
	return nil
}

func (s *Session) unwatch(payload json.RawMessage) *protocol.Error {
	r := s.room
	var req protocol.StreamRef
	if json.Unmarshal(payload, &req) != nil || req.StreamID == "" {
		return errInvalid
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.activeLocked(s) == nil {
		return errInvalid.WithRef(req.StreamID)
	}
	st := r.streams[req.StreamID]
	if st == nil || st.watchers[s.id] == nil {
		return errStreamNotFound.WithRef(req.StreamID)
	}
	r.removeWatchLocked(st, s.id, st.watchers[s.id])
	return nil
}

// removeWatchLocked encerra a assinatura de id e atualiza a contagem.
func (r *Room) removeWatchLocked(st *stream, id uuid.UUID, w *watch) {
	w.gone = true
	delete(st.watchers, id)
	if w.session != "" {
		r.closeAsync([]closeJob{{w.session, w.mids}})
	}
	if w.ready && st.ready && !st.ended {
		r.broadcastViewersLocked(st)
	}
	r.updateLowLocked(st)
}

// removeWatchesOfLocked encerra todas as assinaturas de um membro que saiu.
func (r *Room) removeWatchesOfLocked(id uuid.UUID) {
	for _, st := range r.streams {
		if w := st.watchers[id]; w != nil {
			r.removeWatchLocked(st, id, w)
		}
	}
}

func (r *Room) broadcastViewersLocked(st *stream) {
	sv := protocol.Make(protocol.TypeStreamViewers, protocol.StreamViewers{StreamID: st.id, Viewers: st.viewers()})
	r.broadcast(sv, uuid.Nil)
	if st.pub != nil {
		st.pub.Send(sv)
	}
	r.updateIdleLocked(st)
}

// updateIdleLocked liga a contagem de ociosidade quando a transmissão fica
// sem espectadores e desliga quando alguém assiste.
func (r *Room) updateIdleLocked(st *stream) {
	if st.ended || !st.ready {
		return
	}
	if st.viewers() > 0 {
		r.stopIdleLocked(st)
		return
	}
	if st.idleStopTimer != nil {
		return // já contando
	}
	warn, stop := r.mgr.idleDurations()
	gen := st.idleGen
	st.idleWarnTimer = r.mgr.clock.AfterFunc(warn, func() {
		r.mu.Lock()
		defer r.mu.Unlock()
		if st.ended || st.idleGen != gen {
			return
		}
		if m := r.members[st.owner]; m != nil {
			left := int((stop - warn) / time.Second)
			w := protocol.Make(protocol.TypeStreamIdleWarning, protocol.StreamIdleWarning{StreamID: st.id, SecondsLeft: left})
			m.conn.Send(w)
			if st.pub != nil {
				st.pub.Send(w)
			}
		}
	})
	st.idleStopTimer = r.mgr.clock.AfterFunc(stop, func() {
		r.mu.Lock()
		defer r.mu.Unlock()
		if st.ended || st.idleGen != gen {
			return
		}
		r.endStreamLocked(st, protocol.ReasonIdle)
	})
}

func (r *Room) stopIdleLocked(st *stream) {
	st.idleGen++
	if st.idleWarnTimer != nil {
		st.idleWarnTimer.Stop()
		st.idleWarnTimer = nil
	}
	if st.idleStopTimer != nil {
		st.idleStopTimer.Stop()
		st.idleStopTimer = nil
	}
}

func (m *Manager) idleDurations() (warn, stop time.Duration) {
	warn, stop = m.opts.IdleWarn, m.opts.IdleStop
	if warn <= 0 {
		warn = 4 * time.Minute
	}
	if stop <= warn {
		stop = warn + time.Minute
	}
	return warn, stop
}

// ── Orçamento ──────────────────────────────────────────────

// Taxas usadas na estimativa de consumo (bytes por segundo).
const (
	rateHigh  = 250_000
	rateLow   = 75_000
	rateAudio = 16_000
)

var errBudgetLocked = protocol.NewError(protocol.ErrBudgetLocked, "A cota de transmissão do mês acabou. Volta no dia 1.")

func (m *Manager) budgetLocked() bool {
	return m.opts.Budget != nil && m.opts.Budget.Locked()
}

// effectiveRid aplica o teto de qualidade do admin.
func (m *Manager) effectiveRid(layer string) string {
	if m.opts.QualityCap != nil && m.opts.QualityCap() == "360p" {
		return layerRid[protocol.LayerLow]
	}
	return layerRid[layer]
}

func (m *Manager) meterLoop(t clockwork.Ticker) {
	defer t.Stop()
	for {
		select {
		case <-m.stopMeter:
			return
		case <-t.Chan():
			m.meterTick(m.clock.Now())
		}
	}
}

// meterTick soma o consumo estimado (ou reportado, se maior) de cada
// assinatura pronta desde a última medição e trava tudo se a cota acabar.
// A estimativa usa o tempo real decorrido e a camada que está sendo enviada.
func (m *Manager) meterTick(now time.Time) {
	m.mu.Lock()
	rooms := make([]*Room, 0, len(m.rooms))
	for _, r := range m.rooms {
		rooms = append(rooms, r)
	}
	m.mu.Unlock()

	var delta int64
	for _, r := range rooms {
		r.mu.Lock()
		for _, st := range r.streams {
			for _, w := range st.watchers {
				if !w.ready || w.gone {
					continue
				}
				rate := int64(rateHigh)
				if w.rid == layerRid[protocol.LayerLow] {
					rate = rateLow
				}
				if st.hasAudio {
					rate += rateAudio
				}
				if ms := now.Sub(w.meteredAt).Milliseconds(); ms > 0 {
					w.estimated += rate * ms / 1000
					w.meteredAt = now
				}
				c := max(w.estimated, w.reported)
				delta += c - w.counted
				w.counted = c
			}
		}
		r.mu.Unlock()
	}
	m.addUsage(delta)
}

// meterAddTimeout limita a gravação do consumo, para o medidor nunca travar.
const meterAddTimeout = 5 * time.Second

func (m *Manager) addUsage(delta int64) {
	if delta <= 0 || m.opts.Budget == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), meterAddTimeout)
	defer cancel()
	if m.opts.Budget.Add(ctx, delta) {
		m.lockAll()
	}
}

// ApplyQualityCap leva as assinaturas atuais para a camada que o teto de
// qualidade permite (chamado quando o admin muda o teto).
func (m *Manager) ApplyQualityCap(ctx context.Context) {
	var jobs []layerJob
	m.mu.Lock()
	rooms := make([]*Room, 0, len(m.rooms))
	for _, r := range m.rooms {
		rooms = append(rooms, r)
	}
	m.mu.Unlock()
	for _, r := range rooms {
		r.mu.Lock()
		for _, st := range r.streams {
			// O teto muda quem quer o 360p: liga ou agenda o desligamento.
			r.updateLowLocked(st)
			jobs = append(jobs, r.layerJobsLocked(st, nil)...)
		}
		r.mu.Unlock()
	}
	m.applyLayerJobs(ctx, jobs)
}

// LockAll encerra todas as transmissões porque a cota acabou (ou o admin travou).
func (m *Manager) LockAll() { m.lockAll() }

// lockAll encerra todas as transmissões porque a cota acabou.
func (m *Manager) lockAll() {
	m.mu.Lock()
	rooms := make([]*Room, 0, len(m.rooms))
	for _, r := range m.rooms {
		rooms = append(rooms, r)
	}
	m.mu.Unlock()
	for _, r := range rooms {
		r.mu.Lock()
		for _, st := range r.streams {
			r.endStreamLocked(st, protocol.ReasonBudgetLocked)
		}
		r.mu.Unlock()
	}
}

func (s *Session) usageReport(payload json.RawMessage) *protocol.Error {
	r := s.room
	var req protocol.UsageReport
	if json.Unmarshal(payload, &req) != nil || req.StreamID == "" || req.Bytes < 0 {
		return errInvalid
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	_, w := r.watchLocked(s, req.StreamID)
	if w == nil || !w.ready {
		return nil
	}
	// Teto plausível: o dobro da camada alta com áudio desde que ficou pronta,
	// mais 30 s de folga. Um relatório acima disso é mentira ou erro.
	secs := int64(r.mgr.clock.Since(w.readyAt)/time.Second) + 30
	ceiling := secs * 2 * (rateHigh + rateAudio)
	bytes := req.Bytes
	if bytes > ceiling {
		slog.Warn("relatório de consumo acima do plausível", "bytes", req.Bytes, "teto", ceiling)
		bytes = ceiling
	}
	if bytes > w.reported {
		w.reported = bytes
	}
	return nil
}
