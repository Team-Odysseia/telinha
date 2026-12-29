package room

import (
	"context"
	"encoding/json"
	"log/slog"
	"time"

	"github.com/Team-Odysseia/telinha/apps/server/internal/protocol"
)

// lowOffDelay: quanto o 360p continua ligado depois que ninguém mais o quer
// (evita liga-desliga quando alguém alterna a qualidade).
const lowOffDelay = 15 * time.Second

var ridLow = layerRid[protocol.LayerLow]

// targetRidLocked é a camada que w deve receber agora: a desejada (com o teto
// do admin), ou o 720p enquanto o publicador não confirmou o 360p.
func (r *Room) targetRidLocked(st *stream, w *watch) string {
	rid := r.mgr.effectiveRid(w.layer)
	if rid == ridLow && !st.lowOn {
		return layerRid[protocol.LayerHigh]
	}
	return rid
}

// lowDemandLocked conta quem deseja o 360p na transmissão.
func (r *Room) lowDemandLocked(st *stream) int {
	n := 0
	for _, w := range st.watchers {
		if !w.gone && r.mgr.effectiveRid(w.layer) == ridLow {
			n++
		}
	}
	return n
}

// toPublisherLocked envia ao publicador: o app que transmite ou o navegador do dono.
func (r *Room) toPublisherLocked(st *stream, env protocol.Envelope) {
	if st.pub != nil {
		st.pub.Send(env)
		return
	}
	if m := r.members[st.owner]; m != nil {
		m.conn.Send(env)
	}
}

// updateLowLocked liga o 360p na primeira demanda e agenda o desligamento
// quando ela some. Chamado sempre que a demanda pode ter mudado.
func (r *Room) updateLowLocked(st *stream) {
	if st.ended || !st.lowOnDemand {
		return
	}
	if r.lowDemandLocked(st) > 0 {
		r.stopLowOffLocked(st)
		if !st.lowAsked {
			st.lowAsked = true
			r.toPublisherLocked(st, protocol.Make(protocol.TypeLowLayer, protocol.LowLayer{Enabled: true}))
		}
		return
	}
	if !st.lowAsked || st.lowOffTimer != nil {
		return
	}
	gen := st.lowGen
	st.lowOffTimer = r.mgr.clock.AfterFunc(lowOffDelay, func() {
		r.mu.Lock()
		defer r.mu.Unlock()
		if st.ended || st.lowGen != gen {
			return
		}
		st.lowOffTimer = nil
		if r.lowDemandLocked(st) > 0 || !st.lowAsked {
			return
		}
		st.lowAsked, st.lowOn = false, false
		r.toPublisherLocked(st, protocol.Make(protocol.TypeLowLayer, protocol.LowLayer{Enabled: false}))
	})
}

func (r *Room) stopLowOffLocked(st *stream) {
	st.lowGen++
	if st.lowOffTimer != nil {
		st.lowOffTimer.Stop()
		st.lowOffTimer = nil
	}
}

// lowLayerAck: o publicador confirmou que ligou (ou desligou) o 360p. Ao ligar,
// quem deseja o 360p passa para ele. out != nil: veio do app pareado.
func (s *Session) lowLayerAck(ctx context.Context, payload json.RawMessage, out Conn) *protocol.Error {
	r := s.room
	var req protocol.LowLayer
	if json.Unmarshal(payload, &req) != nil {
		return errInvalid
	}
	r.mu.Lock()
	st := r.byOwner[s.id]
	if r.activeLocked(s) == nil || st == nil || st.pub != out || st.session == "" {
		r.mu.Unlock()
		return errStreamNotFound
	}
	// Só vale a confirmação do que pedimos por último: um "ligado" atrasado,
	// depois de já termos mandado desligar, não liga nada.
	if !req.Enabled || !st.lowOnDemand || !st.lowAsked || st.lowOn {
		r.mu.Unlock()
		return nil
	}
	st.lowOn = true
	jobs := r.layerJobsLocked(st, nil)
	r.mu.Unlock()
	r.mgr.applyLayerJobs(ctx, jobs)
	return nil
}

// layerJob é uma troca de camada a fazer na Cloudflare, fora do lock.
type layerJob struct {
	r       *Room
	w       *watch
	session string
	mid     string
	rid     string
}

// layerJobsLocked lista as assinaturas prontas (todas, ou só only) cuja
// camada real difere da que deveriam receber.
func (r *Room) layerJobsLocked(st *stream, only *watch) []layerJob {
	var jobs []layerJob
	for _, w := range st.watchers {
		if only != nil && w != only {
			continue
		}
		if !w.ready || w.gone || w.session == "" {
			continue
		}
		if rid := r.targetRidLocked(st, w); rid != w.rid {
			jobs = append(jobs, layerJob{r, w, w.session, w.videoMid, rid})
		}
	}
	return jobs
}

// applyLayerJobs troca as camadas na Cloudflare, sem segurar lock nenhum.
func (m *Manager) applyLayerJobs(ctx context.Context, jobs []layerJob) {
	for _, j := range jobs {
		if err := m.opts.Media.SetLayer(ctx, j.session, j.mid, j.rid); err != nil {
			slog.Warn("falha ao trocar camada na Cloudflare", "err", err)
			continue
		}
		j.r.mu.Lock()
		if !j.w.gone {
			j.w.rid = j.rid
		}
		j.r.mu.Unlock()
	}
}
