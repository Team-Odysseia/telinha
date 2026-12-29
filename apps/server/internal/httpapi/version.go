package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/jonboulle/clockwork"

	"github.com/Team-Odysseia/telinha/apps/server/internal/protocol"
)

// DefaultLatestAppURL é o latest.json da última release do app (o mesmo que o
// atualizador do app lê).
const DefaultLatestAppURL = "https://github.com/Team-Odysseia/telinha/releases/latest/download/latest.json"

// VersionDeps alimentam GET /api/version.
type VersionDeps struct {
	Server    string                           // commit do servidor ("dev" fora do Railway)
	LatestApp func(ctx context.Context) string // última versão publicada do app ("" se desconhecida)
}

// ShortCommit encurta o commit do deploy para 7 caracteres ("dev" se vazio).
func ShortCommit(sha string) string {
	if sha == "" {
		return "dev"
	}
	if len(sha) > 7 {
		return sha[:7]
	}
	return sha
}

func versionHandler(d *VersionDeps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		latest := ""
		if d.LatestApp != nil {
			latest = d.LatestApp(r.Context())
		}
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, http.StatusOK, protocol.VersionInfo{Protocol: protocol.ProtocolVersion, Server: d.Server, LatestApp: latest})
	}
}

// LatestApp descobre a versão da última release do app, com cache. Uma falha
// devolve o último valor conhecido (ou "") e tenta de novo pouco depois.
type LatestApp struct {
	url   string
	http  *http.Client
	clock clockwork.Clock

	ttl, retry, timeout time.Duration

	mu    sync.Mutex // segurado durante a busca: pedidos simultâneos esperam a mesma
	value string
	next  time.Time
}

// NewLatestApp cria o buscador (cache de 5 min, até 3 s por busca).
func NewLatestApp(url string, client *http.Client, clock clockwork.Clock) *LatestApp {
	if client == nil {
		client = http.DefaultClient
	}
	return &LatestApp{url: url, http: client, clock: clock, ttl: 5 * time.Minute, retry: 30 * time.Second, timeout: 3 * time.Second}
}

// Get devolve a última versão publicada do app ("" se nunca foi possível saber).
func (l *LatestApp) Get(ctx context.Context) string {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.clock.Now()
	if now.Before(l.next) {
		return l.value
	}
	// Um cliente que desiste não estraga o cache dos outros.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), l.timeout)
	defer cancel()
	v, err := l.fetch(ctx)
	if err != nil {
		slog.Warn("versão do app indisponível", "err", err)
		l.next = now.Add(l.retry)
		return l.value
	}
	l.value, l.next = v, now.Add(l.ttl)
	return v
}

func (l *LatestApp) fetch(ctx context.Context) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, l.url, nil)
	if err != nil {
		return "", err
	}
	res, err := l.http.Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return "", fmt.Errorf("latest.json: HTTP %d", res.StatusCode)
	}
	var body struct {
		Version string `json:"version"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 256*1024)).Decode(&body); err != nil {
		return "", fmt.Errorf("latest.json inválido: %w", err)
	}
	v := strings.TrimPrefix(strings.TrimSpace(body.Version), "v")
	if v == "" {
		return "", fmt.Errorf("latest.json sem versão")
	}
	return v, nil
}
