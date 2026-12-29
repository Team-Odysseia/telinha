package cloudflare

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jonboulle/clockwork"
)

type recorded struct {
	Method, Path, Auth string
	Body               string
}

type fakeCF struct {
	mu    sync.Mutex
	reqs  []recorded
	reply func(r recorded) (int, string)
}

func (f *fakeCF) handler(w http.ResponseWriter, r *http.Request) {
	b, _ := io.ReadAll(r.Body)
	rec := recorded{Method: r.Method, Path: r.URL.Path, Auth: r.Header.Get("Authorization"), Body: string(b)}
	f.mu.Lock()
	f.reqs = append(f.reqs, rec)
	f.mu.Unlock()
	code, body := 200, "{}"
	if f.reply != nil {
		code, body = f.reply(rec)
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	io.WriteString(w, body)
}

func (f *fakeCF) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.reqs)
}

func (f *fakeCF) last(t *testing.T) recorded {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.reqs) == 0 {
		t.Fatal("nenhuma requisição")
	}
	return f.reqs[len(f.reqs)-1]
}

func newTestClient(t *testing.T, reply func(recorded) (int, string)) (*Client, *fakeCF, *clockwork.FakeClock) {
	t.Helper()
	f := &fakeCF{reply: reply}
	srv := httptest.NewServer(http.HandlerFunc(f.handler))
	t.Cleanup(srv.Close)
	clk := clockwork.NewFakeClock()
	c := New(Config{BaseURL: srv.URL, AppID: "APP", AppToken: "TOK", TurnKeyID: "KEY", TurnToken: "TTOK", HTTP: srv.Client(), Clock: clk})
	return c, f, clk
}

func jsonEq(t *testing.T, got, want string) {
	t.Helper()
	var g, w any
	if err := json.Unmarshal([]byte(got), &g); err != nil {
		t.Fatalf("corpo não é JSON: %q", got)
	}
	if err := json.Unmarshal([]byte(want), &w); err != nil {
		t.Fatal(err)
	}
	gb, _ := json.Marshal(g)
	wb, _ := json.Marshal(w)
	if string(gb) != string(wb) {
		t.Fatalf("corpo\n got  %s\n want %s", gb, wb)
	}
}

func TestNewSessionSendsNoBody(t *testing.T) {
	c, f, _ := newTestClient(t, func(recorded) (int, string) { return 201, `{"sessionId":"S1"}` })
	id, err := c.NewSession(context.Background())
	if err != nil || id != "S1" {
		t.Fatalf("NewSession = %q, %v", id, err)
	}
	r := f.last(t)
	if r.Method != "POST" || r.Path != "/apps/APP/sessions/new" || r.Auth != "Bearer TOK" || r.Body != "" {
		t.Fatalf("requisição = %+v", r)
	}
}

func TestPublishSendsOfferAndTracks(t *testing.T) {
	c, f, _ := newTestClient(t, func(recorded) (int, string) {
		return 200, `{"tracks":[{"mid":"0","trackName":"video"},{"mid":"1","trackName":"audio"}],"sessionDescription":{"type":"answer","sdp":"ANS"}}`
	})
	ans, err := c.Publish(context.Background(), "S1", "O", []LocalTrack{{Mid: "0", TrackName: "video"}, {Mid: "1", TrackName: "audio"}})
	if err != nil || ans != "ANS" {
		t.Fatalf("Publish = %q, %v", ans, err)
	}
	r := f.last(t)
	if r.Method != "POST" || r.Path != "/apps/APP/sessions/S1/tracks/new" {
		t.Fatalf("requisição = %+v", r)
	}
	jsonEq(t, r.Body, `{"sessionDescription":{"type":"offer","sdp":"O"},"tracks":[{"location":"local","mid":"0","trackName":"video"},{"location":"local","mid":"1","trackName":"audio"}]}`)
}

func TestSubscribeVideoUsesSimulcastNone(t *testing.T) {
	c, f, _ := newTestClient(t, func(recorded) (int, string) {
		return 200, `{"requiresImmediateRenegotiation":true,"tracks":[{"sessionId":"P","trackName":"video","mid":"2"},{"sessionId":"P","trackName":"audio","mid":"3"}],"sessionDescription":{"type":"offer","sdp":"OFF"}}`
	})
	sub, err := c.Subscribe(context.Background(), "V1", []RemoteTrack{{SessionID: "P", TrackName: "video", PreferredRid: "a"}, {SessionID: "P", TrackName: "audio"}})
	if err != nil {
		t.Fatal(err)
	}
	if sub.OfferSDP != "OFF" || !sub.NeedsRenegotiation || sub.Mids["video"] != "2" || sub.Mids["audio"] != "3" {
		t.Fatalf("Subscription = %+v", sub)
	}
	r := f.last(t)
	if r.Path != "/apps/APP/sessions/V1/tracks/new" {
		t.Fatalf("path = %s", r.Path)
	}
	jsonEq(t, r.Body, `{"tracks":[{"location":"remote","sessionId":"P","trackName":"video","simulcast":{"preferredRid":"a","priorityOrdering":"none","ridNotAvailable":"asciibetical"}},{"location":"remote","sessionId":"P","trackName":"audio"}]}`)
}

func TestPerTrackErrorIsError(t *testing.T) {
	c, _, _ := newTestClient(t, func(recorded) (int, string) {
		return 200, `{"tracks":[{"trackName":"video","errorCode":"x","errorDescription":"falhou"}]}`
	})
	_, err := c.Subscribe(context.Background(), "V1", []RemoteTrack{{SessionID: "P", TrackName: "video", PreferredRid: "a"}})
	if err == nil || !strings.Contains(err.Error(), "x") {
		t.Fatalf("err = %v", err)
	}
}

func TestNon2xxIsError(t *testing.T) {
	c, _, _ := newTestClient(t, func(recorded) (int, string) {
		return 400, `{"errorCode":"decoding_error","errorDescription":"ruim"}`
	})
	_, err := c.NewSession(context.Background())
	if err == nil || !strings.Contains(err.Error(), "decoding_error") {
		t.Fatalf("err = %v", err)
	}
}

func TestNon2xxIsAPIError(t *testing.T) {
	c, _, _ := newTestClient(t, func(recorded) (int, string) {
		return 410, `{"errorCode":"session_error","errorDescription":"Session appears to be disconnected."}`
	})
	err := c.SetLayer(context.Background(), "V1", "2", "b")
	var ae *APIError
	if !errors.As(err, &ae) || ae.Status != 410 || ae.Code != "session_error" || ae.Description != "Session appears to be disconnected." {
		t.Fatalf("err = %#v", err)
	}
	if want := "cloudflare: HTTP 410: session_error Session appears to be disconnected."; err.Error() != want {
		t.Fatalf("Error() = %q, want %q", err.Error(), want)
	}
}

// A sessão já desconectada (o cliente fechou a PeerConnection) não tem mais
// tracks: fechar não é erro.
func TestCloseTracksGoneIsNotError(t *testing.T) {
	c, f, _ := newTestClient(t, func(recorded) (int, string) {
		return 410, `{"errorCode":"session_error","errorDescription":"Session appears to be disconnected. Please check if the PeerConnection is connected."}`
	})
	if err := c.CloseTracks(context.Background(), "V1", []string{"2"}); err != nil {
		t.Fatalf("410 ao fechar = %v", err)
	}
	if f.count() != 1 {
		t.Fatalf("requisições = %d", f.count())
	}
}

func TestCloseTracksOtherErrorsStillFail(t *testing.T) {
	c, _, _ := newTestClient(t, func(recorded) (int, string) { return 500, `{"errorCode":"internal"}` })
	err := c.CloseTracks(context.Background(), "V1", []string{"2"})
	var ae *APIError
	if !errors.As(err, &ae) || ae.Status != 500 {
		t.Fatalf("err = %v", err)
	}
}

func TestRenegotiateSendsAnswer(t *testing.T) {
	c, f, _ := newTestClient(t, nil)
	if err := c.Renegotiate(context.Background(), "V1", "A"); err != nil {
		t.Fatal(err)
	}
	r := f.last(t)
	if r.Method != "PUT" || r.Path != "/apps/APP/sessions/V1/renegotiate" {
		t.Fatalf("requisição = %+v", r)
	}
	jsonEq(t, r.Body, `{"sessionDescription":{"type":"answer","sdp":"A"}}`)
}

func TestSetLayer(t *testing.T) {
	c, f, _ := newTestClient(t, func(recorded) (int, string) { return 200, `{"tracks":[{"mid":"2"}]}` })
	if err := c.SetLayer(context.Background(), "V1", "2", "b"); err != nil {
		t.Fatal(err)
	}
	r := f.last(t)
	if r.Method != "PUT" || r.Path != "/apps/APP/sessions/V1/tracks/update" {
		t.Fatalf("requisição = %+v", r)
	}
	jsonEq(t, r.Body, `{"tracks":[{"mid":"2","simulcast":{"preferredRid":"b"}}]}`)
}

func TestCloseTracksForce(t *testing.T) {
	c, f, _ := newTestClient(t, func(recorded) (int, string) { return 200, `{"tracks":[{"mid":"2"},{"mid":"3"}]}` })
	if err := c.CloseTracks(context.Background(), "V1", []string{"2", "3"}); err != nil {
		t.Fatal(err)
	}
	r := f.last(t)
	if r.Method != "PUT" || r.Path != "/apps/APP/sessions/V1/tracks/close" {
		t.Fatalf("requisição = %+v", r)
	}
	jsonEq(t, r.Body, `{"tracks":[{"mid":"2"},{"mid":"3"}],"force":true}`)
}

const turnReply = `{"iceServers":[{"urls":["stun:stun.cloudflare.com:3478","stun:stun.cloudflare.com:443"]},{"urls":["turn:turn.cloudflare.com:3478?transport=udp","turn:turn.cloudflare.com:3478?transport=tcp","turns:turn.cloudflare.com:5349?transport=tcp","turn:turn.cloudflare.com:443?transport=udp","turns:turn.cloudflare.com:443?transport=tcp"],"username":"U","credential":"C"}]}`

func TestICEServersFilteredAndCached(t *testing.T) {
	c, f, clk := newTestClient(t, func(r recorded) (int, string) { return 201, turnReply })
	got, err := c.ICEServers(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var urls []string
	for _, s := range got {
		urls = append(urls, s.URLs...)
		if strings.HasPrefix(s.URLs[0], "turn") && (s.Username != "U" || s.Credential != "C") {
			t.Fatalf("credenciais ausentes: %+v", s)
		}
	}
	want := "stun:stun.cloudflare.com:3478 turn:turn.cloudflare.com:3478?transport=udp turns:turn.cloudflare.com:443?transport=tcp"
	if strings.Join(urls, " ") != want {
		t.Fatalf("urls = %v", urls)
	}
	r := f.last(t)
	if r.Method != "POST" || r.Path != "/turn/keys/KEY/credentials/generate-ice-servers" || r.Auth != "Bearer TTOK" {
		t.Fatalf("requisição = %+v", r)
	}
	jsonEq(t, r.Body, `{"ttl":21600}`)

	clk.Advance(5 * time.Hour)
	if _, err := c.ICEServers(context.Background()); err != nil {
		t.Fatal(err)
	}
	if f.count() != 1 {
		t.Fatalf("antes de 5h não deveria renovar; requisições = %d", f.count())
	}
	clk.Advance(time.Minute + time.Second)
	if _, err := c.ICEServers(context.Background()); err != nil {
		t.Fatal(err)
	}
	if f.count() != 2 {
		t.Fatalf("depois de 5h01 deveria renovar; requisições = %d", f.count())
	}
}

func TestICEServersFallsBackTo5349(t *testing.T) {
	c, _, _ := newTestClient(t, func(recorded) (int, string) {
		return 201, `{"iceServers":[{"urls":["stun:stun.cloudflare.com:3478"]},{"urls":["turn:turn.cloudflare.com:3478?transport=udp","turns:turn.cloudflare.com:5349?transport=tcp"],"username":"U","credential":"C"}]}`
	})
	got, err := c.ICEServers(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var urls []string
	for _, s := range got {
		urls = append(urls, s.URLs...)
	}
	if len(urls) != 3 || urls[2] != "turns:turn.cloudflare.com:5349?transport=tcp" {
		t.Fatalf("urls = %v", urls)
	}
}

func TestRequestTimeout(t *testing.T) {
	c, _, _ := newTestClient(t, func(recorded) (int, string) {
		time.Sleep(200 * time.Millisecond)
		return 201, `{"sessionId":"S"}`
	})
	c.requestTimeout = 50 * time.Millisecond
	if _, err := c.NewSession(context.Background()); err == nil {
		t.Fatal("deveria estourar o tempo")
	}
}

func TestNotConfigured(t *testing.T) {
	f := &fakeCF{}
	srv := httptest.NewServer(http.HandlerFunc(f.handler))
	defer srv.Close()
	c := New(Config{BaseURL: srv.URL, HTTP: srv.Client()})
	ctx := context.Background()
	checks := []error{}
	_, err := c.NewSession(ctx)
	checks = append(checks, err)
	_, err = c.Publish(ctx, "s", "o", nil)
	checks = append(checks, err)
	_, err = c.Subscribe(ctx, "s", nil)
	checks = append(checks, err)
	checks = append(checks, c.Renegotiate(ctx, "s", "a"), c.SetLayer(ctx, "s", "m", "a"), c.CloseTracks(ctx, "s", []string{"m"}))
	_, err = c.ICEServers(ctx)
	checks = append(checks, err)
	for i, e := range checks {
		if !errors.Is(e, ErrNotConfigured) {
			t.Errorf("chamada %d: err = %v, want ErrNotConfigured", i, e)
		}
	}
	if f.count() != 0 {
		t.Fatalf("não deveria chamar a API; requisições = %d", f.count())
	}
}
