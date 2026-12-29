package room

import (
	"strings"
	"testing"
	"time"

	"github.com/Team-Odysseia/telinha/apps/server/internal/protocol"
)

func jpeg(body string) protocol.StreamPreviewSend {
	return protocol.StreamPreviewSend{Image: protocol.PreviewPrefix + body}
}

func previewOf(t *testing.T, c *FakeConn) protocol.StreamPreview {
	t.Helper()
	var p protocol.StreamPreview
	if !c.Last(t, protocol.TypeStreamPreview, &p) {
		t.Fatal("stream_preview não recebido")
	}
	return p
}

func TestPreviewGoesToEveryoneIncludingOwner(t *testing.T) {
	x := newTrio(t)
	startStream(t, x.sb, false)
	id := streamOf(t, x.cc).ID
	before := x.e.media.CallCount()
	if err := handle(x.sb, protocol.TypeStreamPreviewSend, jpeg("QUJD")); err != nil {
		t.Fatal(err)
	}
	for _, c := range []*FakeConn{x.ca, x.cb, x.cc} {
		if p := previewOf(t, c); p.StreamID != id || p.Image != protocol.PreviewPrefix+"QUJD" {
			t.Fatalf("stream_preview = %+v", p)
		}
	}
	if n := x.e.media.CallCount(); n != before {
		t.Fatalf("a prévia não fala com a Cloudflare (%d chamadas)", n-before)
	}
}

func TestPreviewRejectsNonOwnerAndBadImages(t *testing.T) {
	x := newTrio(t)
	startStream(t, x.sb, false)
	// Quem não transmite.
	wantErr(t, handle(x.sc, protocol.TypeStreamPreviewSend, jpeg("QUJD")), protocol.ErrStreamNotFound)
	// Formato errado, base64 inválido, grande demais, vazio.
	for _, img := range []string{
		"data:image/png;base64,QUJD",
		protocol.PreviewPrefix + "<script>",
		protocol.PreviewPrefix + strings.Repeat("A", protocol.PreviewMaxBytes),
		protocol.PreviewPrefix,
		"",
	} {
		if err := handle(x.sb, protocol.TypeStreamPreviewSend, protocol.StreamPreviewSend{Image: img}); err == nil || err.Code != protocol.ErrInvalidRequest || err.Ref != "" {
			t.Fatalf("imagem %.40q: %v", img, err)
		}
	}
	// No limite exato passa.
	max := protocol.PreviewPrefix + strings.Repeat("A", protocol.PreviewMaxBytes-len(protocol.PreviewPrefix))
	if err := handle(x.sb, protocol.TypeStreamPreviewSend, protocol.StreamPreviewSend{Image: max}); err != nil {
		t.Fatalf("no limite: %v", err)
	}
	if n := x.cc.Count(protocol.TypeStreamPreview); n != 1 {
		t.Fatalf("stream_preview enviados = %d", n)
	}
}

func TestPreviewBeforeReadyIsHeldUntilReady(t *testing.T) {
	x := newTrio(t)
	// Antes de a Cloudflare responder (sem sessão) não há transmissão para guardar.
	wantErr(t, handle(x.sb, protocol.TypeStreamPreviewSend, jpeg("QUJD")), protocol.ErrStreamNotFound)
	if err := handle(x.sb, protocol.TypeStreamStart, protocol.StreamStart{Offer: "O", VideoMid: "0"}); err != nil {
		t.Fatal(err)
	}
	// A foto pode chegar antes do stream_ready (no app, a prévia não passa pela
	// fila de mídia): fica guardada, sem repassar a ninguém.
	if err := handle(x.sb, protocol.TypeStreamPreviewSend, jpeg("QUJD")); err != nil {
		t.Fatal(err)
	}
	if x.cc.Count(protocol.TypeStreamPreview) != 0 {
		t.Fatal("não deveria repassar antes de pronta")
	}
	// Ao ficar pronta, a sala recebe a foto logo depois do stream_started.
	if err := handle(x.sb, protocol.TypeStreamReady, struct{}{}); err != nil {
		t.Fatal(err)
	}
	id := streamOf(t, x.cc).ID
	if p := previewOf(t, x.cc); p.StreamID != id || p.Image != protocol.PreviewPrefix+"QUJD" {
		t.Fatalf("stream_preview = %+v", p)
	}
}

func TestPreviewRateLimitIgnoresSilently(t *testing.T) {
	x := newTrio(t)
	startStream(t, x.sb, false)
	if err := handle(x.sb, protocol.TypeStreamPreviewSend, jpeg("AAAA")); err != nil {
		t.Fatal(err)
	}
	x.e.clock.Advance(1999 * time.Millisecond)
	if err := handle(x.sb, protocol.TypeStreamPreviewSend, jpeg("BBBB")); err != nil {
		t.Fatalf("cedo demais deveria ser ignorada sem erro: %v", err)
	}
	if n := x.cc.Count(protocol.TypeStreamPreview); n != 1 {
		t.Fatalf("stream_preview enviados = %d", n)
	}
	x.e.clock.Advance(time.Millisecond)
	if err := handle(x.sb, protocol.TypeStreamPreviewSend, jpeg("CCCC")); err != nil {
		t.Fatal(err)
	}
	if p := previewOf(t, x.cc); p.Image != protocol.PreviewPrefix+"CCCC" || x.cc.Count(protocol.TypeStreamPreview) != 2 {
		t.Fatalf("stream_preview = %+v (n=%d)", p, x.cc.Count(protocol.TypeStreamPreview))
	}
}

func TestPreviewDeliveredToLateJoinerAfterRoomState(t *testing.T) {
	x := newTrio(t)
	startStream(t, x.sb, false)
	id := streamOf(t, x.cc).ID
	if err := handle(x.sb, protocol.TypeStreamPreviewSend, jpeg("QUJD")); err != nil {
		t.Fatal(err)
	}
	_, nd := x.e.mustJoin(t, "SALA0001", newDev())
	if p := previewOf(t, nd); p.StreamID != id || p.Image != protocol.PreviewPrefix+"QUJD" {
		t.Fatalf("stream_preview = %+v", p)
	}
	nd.mu.Lock()
	defer nd.mu.Unlock()
	state, preview := -1, -1
	for i, e := range nd.got {
		switch e.Type {
		case protocol.TypeRoomState:
			state = i
		case protocol.TypeStreamPreview:
			preview = i
		}
	}
	if state < 0 || preview < state {
		t.Fatalf("room_state em %d, stream_preview em %d", state, preview)
	}
}

func TestNoPreviewWithoutImageForLateJoiner(t *testing.T) {
	x := newTrio(t)
	startStream(t, x.sb, false)
	_, nd := x.e.mustJoin(t, "SALA0001", newDev())
	if nd.Count(protocol.TypeStreamPreview) != 0 {
		t.Fatal("sem foto ainda, nada a mandar")
	}
}

func TestNoPreviewAfterStreamEnds(t *testing.T) {
	x := newTrio(t)
	startStream(t, x.sb, false)
	if err := handle(x.sb, protocol.TypeStreamPreviewSend, jpeg("QUJD")); err != nil {
		t.Fatal(err)
	}
	if err := handle(x.sb, protocol.TypeStreamStop, struct{}{}); err != nil {
		t.Fatal(err)
	}
	x.e.clock.Advance(3 * time.Second)
	wantErr(t, handle(x.sb, protocol.TypeStreamPreviewSend, jpeg("QUJD")), protocol.ErrStreamNotFound)
	if n := x.cc.Count(protocol.TypeStreamPreview); n != 1 {
		t.Fatalf("stream_preview enviados = %d", n)
	}
	_, nd := x.e.mustJoin(t, "SALA0001", newDev())
	if nd.Count(protocol.TypeStreamPreview) != 0 {
		t.Fatal("quem entra depois do fim não recebe a foto antiga")
	}
}

func TestPreviewFromApp(t *testing.T) {
	x, _ := newAppTrio(t)
	app := &FakeConn{}
	if err := appMedia(x.e.mgr, x.b, app, protocol.TypeStreamStart, protocol.StreamStart{Offer: "O", VideoMid: "0"}); err != nil {
		t.Fatal(err)
	}
	if err := appMedia(x.e.mgr, x.b, app, protocol.TypeStreamReady, nil); err != nil {
		t.Fatal(err)
	}
	// O navegador do dono não manda pela transmissão do app.
	wantErr(t, handle(x.sb, protocol.TypeStreamPreviewSend, jpeg("QUJD")), protocol.ErrStreamNotFound)
	// Outra conexão de app do mesmo dispositivo também não.
	wantErr(t, appMedia(x.e.mgr, x.b, &FakeConn{}, protocol.TypeStreamPreviewSend, jpeg("QUJD")), protocol.ErrStreamNotFound)
	if err := appMedia(x.e.mgr, x.b, app, protocol.TypeStreamPreviewSend, jpeg("QUJD")); err != nil {
		t.Fatal(err)
	}
	for _, c := range []*FakeConn{x.ca, x.cb, x.cc} {
		if p := previewOf(t, c); p.Image != protocol.PreviewPrefix+"QUJD" {
			t.Fatalf("stream_preview = %+v", p)
		}
	}
	if app.Count(protocol.TypeStreamPreview) != 0 {
		t.Fatal("o app tem a própria prévia local")
	}
}

func TestPreviewIsNotSlowMedia(t *testing.T) {
	if IsMediaType(protocol.TypeStreamPreviewSend) {
		t.Fatal("a prévia não fala com a Cloudflare: não precisa da fila de mídia")
	}
	if !IsMediaType(protocol.TypeLowLayerAck) {
		t.Fatal("low_layer_ack troca camadas na Cloudflare: vai pela fila de mídia")
	}
}
