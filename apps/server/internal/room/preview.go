package room

import (
	"encoding/json"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/Team-Odysseia/telinha/apps/server/internal/protocol"
)

// previewMinInterval: fotos que chegam antes disso são ignoradas (o
// publicador manda uma por minuto; isso só segura quem manda demais).
const previewMinInterval = 2 * time.Second

// validPreview confere o formato da foto: data URL JPEG em base64, no limite.
func validPreview(img string) bool {
	if len(img) > protocol.PreviewMaxBytes || !strings.HasPrefix(img, protocol.PreviewPrefix) {
		return false
	}
	body := img[len(protocol.PreviewPrefix):]
	if body == "" {
		return false
	}
	for i := 0; i < len(body); i++ {
		c := body[i]
		if !(c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '+' || c == '/' || c == '=') {
			return false
		}
	}
	return true
}

// streamPreview guarda a foto da transmissão e a repassa à sala, inclusive ao
// dono. Só o publicador manda (out != nil: o app
// pareado). Não fala com a Cloudflare.
func (s *Session) streamPreview(payload json.RawMessage, out Conn) *protocol.Error {
	r := s.room
	var req protocol.StreamPreviewSend
	if json.Unmarshal(payload, &req) != nil {
		return errInvalid
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	st := r.byOwner[s.id]
	// Antes do stream_ready a foto fica guardada (no app ela pode passar à frente
	// do stream_ready, que vai pela fila de mídia) e sai junto com o stream_started.
	if r.activeLocked(s) == nil || st == nil || st.pub != out || st.ended || st.session == "" {
		return errStreamNotFound
	}
	if !validPreview(req.Image) {
		return errInvalid
	}
	now := r.mgr.clock.Now()
	if !st.previewAt.IsZero() && now.Sub(st.previewAt) < previewMinInterval {
		return nil
	}
	st.preview, st.previewAt = req.Image, now
	if !st.ready {
		return nil
	}
	r.broadcast(protocol.Make(protocol.TypeStreamPreview, protocol.StreamPreview{StreamID: st.id, Image: st.preview}), uuid.Nil)
	return nil
}

// sendPreviewsLocked manda a quem acabou de entrar a última foto de cada transmissão.
func (r *Room) sendPreviewsLocked(to Conn) {
	for _, st := range r.streams {
		if st.ready && !st.ended && st.preview != "" {
			to.Send(protocol.Make(protocol.TypeStreamPreview, protocol.StreamPreview{StreamID: st.id, Image: st.preview}))
		}
	}
}
