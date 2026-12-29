package httpapi

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jonboulle/clockwork"

	"github.com/Team-Odysseia/telinha/apps/server/internal/config"
	"github.com/Team-Odysseia/telinha/apps/server/internal/protocol"
)

// fakeGitHub serve o latest.json da release; status e corpo trocam no meio do teste.
type fakeGitHub struct {
	mu     sync.Mutex
	status int
	body   string
	delay  time.Duration
	hits   atomic.Int32
}

func (f *fakeGitHub) set(status int, body string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.status, f.body = status, body
}

func (f *fakeGitHub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.hits.Add(1)
	f.mu.Lock()
	status, body, delay := f.status, f.body, f.delay
	f.mu.Unlock()
	if delay > 0 {
		select {
		case <-time.After(delay):
		case <-r.Context().Done():
			return
		}
	}
	w.WriteHeader(status)
	_, _ = io.WriteString(w, body)
}

func newLatest(t *testing.T, gh *fakeGitHub) (*LatestApp, *clockwork.FakeClock) {
	t.Helper()
	srv := httptest.NewServer(gh)
	t.Cleanup(srv.Close)
	clk := clockwork.NewFakeClock()
	return NewLatestApp(srv.URL+"/latest.json", srv.Client(), clk), clk
}

func TestLatestAppCachesFor5Minutes(t *testing.T) {
	gh := &fakeGitHub{status: 200, body: `{"version":"0.1.4","platforms":{}}`}
	l, clk := newLatest(t, gh)
	ctx := context.Background()
	if v := l.Get(ctx); v != "0.1.4" {
		t.Fatalf("Get = %q", v)
	}
	gh.set(200, `{"version":"v0.1.5"}`)
	clk.Advance(4*time.Minute + 59*time.Second)
	if v := l.Get(ctx); v != "0.1.4" || gh.hits.Load() != 1 {
		t.Fatalf("Get = %q (hits=%d): deveria usar o cache", v, gh.hits.Load())
	}
	clk.Advance(time.Second)
	if v := l.Get(ctx); v != "0.1.5" || gh.hits.Load() != 2 {
		t.Fatalf("Get = %q (hits=%d)", v, gh.hits.Load())
	}
}

func TestLatestAppFailureKeepsLastKnown(t *testing.T) {
	gh := &fakeGitHub{status: 404, body: "Not Found"}
	l, clk := newLatest(t, gh)
	ctx := context.Background()
	if v := l.Get(ctx); v != "" {
		t.Fatalf("sem release: Get = %q", v)
	}
	// Falha não martela o GitHub a cada pedido, mas tenta de novo logo.
	l.Get(ctx)
	if gh.hits.Load() != 1 {
		t.Fatalf("hits = %d", gh.hits.Load())
	}
	gh.set(200, `{"version":"0.1.4"}`)
	clk.Advance(time.Minute)
	if v := l.Get(ctx); v != "0.1.4" {
		t.Fatalf("Get = %q", v)
	}
	for _, bad := range []string{"{", `{"version":""}`, `{"versão":"1"}`} {
		gh.set(200, bad)
		clk.Advance(5 * time.Minute)
		if v := l.Get(ctx); v != "0.1.4" {
			t.Fatalf("resposta %q: Get = %q, want o último conhecido", bad, v)
		}
	}
	gh.set(500, "")
	clk.Advance(5 * time.Minute)
	if v := l.Get(ctx); v != "0.1.4" {
		t.Fatalf("HTTP 500: Get = %q", v)
	}
}

func TestLatestAppTimeout(t *testing.T) {
	gh := &fakeGitHub{status: 200, body: `{"version":"0.1.4"}`, delay: 2 * time.Second}
	l, _ := newLatest(t, gh)
	l.timeout = 50 * time.Millisecond
	start := time.Now()
	if v := l.Get(context.Background()); v != "" {
		t.Fatalf("Get = %q", v)
	}
	if d := time.Since(start); d > time.Second {
		t.Fatalf("demorou %v", d)
	}
}

func TestShortCommit(t *testing.T) {
	for in, want := range map[string]string{"": "dev", "abc": "abc", "0123456789abcdef": "0123456"} {
		if got := ShortCommit(in); got != want {
			t.Fatalf("ShortCommit(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestVersionEndpoint(t *testing.T) {
	cfg := config.Config{AllowedOrigins: []string{"https://telinha.example"}}
	h := NewRouter(Deps{Config: cfg, Version: &VersionDeps{
		Server:    "abc1234",
		LatestApp: func(context.Context) string { return "0.1.9" },
	}})
	req := httptest.NewRequest(http.MethodGet, "/api/version", nil)
	req.Header.Set("Origin", "https://telinha.example")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("status = %d", rec.Code)
	}
	if rec.Header().Get("Access-Control-Allow-Origin") != "https://telinha.example" {
		t.Fatalf("CORS = %q", rec.Header().Get("Access-Control-Allow-Origin"))
	}
	if cc := rec.Header().Get("Cache-Control"); cc != "no-store" {
		t.Fatalf("Cache-Control = %q", cc)
	}
	var v protocol.VersionInfo
	if err := json.NewDecoder(rec.Body).Decode(&v); err != nil {
		t.Fatal(err)
	}
	if v.Protocol != protocol.ProtocolVersion || v.Server != "abc1234" || v.LatestApp != "0.1.9" {
		t.Fatalf("version = %+v", v)
	}
}
