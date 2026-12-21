// Spike descartável: proxy mínimo para a API do Cloudflare Realtime SFU.
package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strings"
	"sync"
)

var (
	appID, appToken, turnID, turnToken string
	mu                                 sync.Mutex
	current                            map[string]string // sessionId, trackName
)

func loadEnv(path string) {
	f, err := os.Open(path)
	if err != nil {
		log.Fatal(err)
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		l := strings.TrimSpace(sc.Text())
		if l == "" || strings.HasPrefix(l, "#") || !strings.Contains(l, "=") {
			continue
		}
		k, v, _ := strings.Cut(l, "=")
		if os.Getenv(k) == "" {
			os.Setenv(k, v)
		}
	}
}

func cf(method, path string, body any) (int, []byte) {
	var r io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		r = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, "https://rtc.live.cloudflare.com/v1/apps/"+appID+path, r)
	req.Header.Set("Authorization", "Bearer "+appToken)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return 502, []byte(fmt.Sprintf(`{"error":%q}`, err.Error()))
	}
	defer res.Body.Close()
	out, _ := io.ReadAll(res.Body)
	if res.StatusCode >= 300 {
		log.Printf("CF %s %s → %d %s", method, path, res.StatusCode, out)
	}
	return res.StatusCode, out
}

func relay(w http.ResponseWriter, code int, b []byte) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	w.Write(b)
}

func decode(r *http.Request, v any) { json.NewDecoder(r.Body).Decode(v) }

func main() {
	loadEnv("../../apps/server/.env")
	appID, appToken = os.Getenv("CLOUDFLARE_REALTIME_APP_ID"), os.Getenv("CLOUDFLARE_REALTIME_APP_TOKEN")
	turnID, turnToken = os.Getenv("CLOUDFLARE_TURN_KEY_ID"), os.Getenv("CLOUDFLARE_TURN_KEY_API_TOKEN")

	http.Handle("/", http.FileServer(http.Dir("static")))

	http.HandleFunc("POST /api/session", func(w http.ResponseWriter, r *http.Request) {
		relay(w, 200, must(cf("POST", "/sessions/new", nil)))
	})
	http.HandleFunc("POST /api/publish", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			SessionID string `json:"sessionId"`
			SDP       string `json:"sdp"`
			Tracks    []any  `json:"tracks"`
		}
		decode(r, &in)
		code, b := cf("POST", "/sessions/"+in.SessionID+"/tracks/new", map[string]any{
			"sessionDescription": map[string]string{"type": "offer", "sdp": in.SDP},
			"tracks":             in.Tracks,
		})
		relay(w, code, b)
	})
	http.HandleFunc("POST /api/announce", func(w http.ResponseWriter, r *http.Request) {
		var in map[string]string
		decode(r, &in)
		mu.Lock()
		current = in
		mu.Unlock()
		relay(w, 200, []byte("{}"))
	})
	http.HandleFunc("GET /api/current", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		b, _ := json.Marshal(current)
		mu.Unlock()
		relay(w, 200, b)
	})
	http.HandleFunc("POST /api/subscribe", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			SessionID string           `json:"sessionId"`
			Tracks    []map[string]any `json:"tracks"`
		}
		decode(r, &in)
		code, b := cf("POST", "/sessions/"+in.SessionID+"/tracks/new", map[string]any{"tracks": in.Tracks})
		relay(w, code, b)
	})
	http.HandleFunc("POST /api/renegotiate", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			SessionID string `json:"sessionId"`
			SDP       string `json:"sdp"`
		}
		decode(r, &in)
		code, b := cf("PUT", "/sessions/"+in.SessionID+"/renegotiate", map[string]any{
			"sessionDescription": map[string]string{"type": "answer", "sdp": in.SDP},
		})
		relay(w, code, b)
	})
	http.HandleFunc("POST /api/layer", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			SessionID string `json:"sessionId"`
			Mid       string `json:"mid"`
			Rid       string `json:"rid"`
		}
		decode(r, &in)
		code, b := cf("PUT", "/sessions/"+in.SessionID+"/tracks/update", map[string]any{
			"tracks": []any{map[string]any{"mid": in.Mid, "simulcast": map[string]string{"preferredRid": in.Rid}}},
		})
		relay(w, code, b)
	})
	http.HandleFunc("GET /api/ice", func(w http.ResponseWriter, r *http.Request) {
		req, _ := http.NewRequest("POST", "https://rtc.live.cloudflare.com/v1/turn/keys/"+turnID+"/credentials/generate-ice-servers",
			strings.NewReader(`{"ttl":3600}`))
		req.Header.Set("Authorization", "Bearer "+turnToken)
		req.Header.Set("Content-Type", "application/json")
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			relay(w, 502, []byte("{}"))
			return
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		relay(w, 200, b)
	})

	log.Println("spike em http://localhost:8099")
	log.Fatal(http.ListenAndServe(":8099", nil))
}

func must(code int, b []byte) []byte { return b }
