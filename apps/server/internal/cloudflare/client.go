// Package cloudflare é um cliente pequeno da API do Cloudflare Realtime
// (SFU e TURN). Só o backend fala com ela: os segredos nunca vão ao cliente.
package cloudflare

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/jonboulle/clockwork"
)

// ErrNotConfigured indica que faltam as credenciais da Cloudflare.
var ErrNotConfigured = errors.New("cloudflare: não configurado")

// APIError é uma resposta HTTP fora de 2xx da API.
type APIError struct {
	Status      int
	Code        string
	Description string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("cloudflare: HTTP %d: %s %s", e.Status, e.Code, e.Description)
}

const (
	defaultBaseURL = "https://rtc.live.cloudflare.com/v1"
	iceTTL         = 6 * time.Hour
	iceRenewBefore = time.Hour
)

// Ordem de preferência dos servidores ICE entregues aos clientes. O Firefox
// fica lento com 5 ou mais URLs; entregamos no máximo 4.
var icePreference = []string{
	"stun:stun.cloudflare.com:3478",
	"turn:turn.cloudflare.com:3478?transport=udp",
	"turns:turn.cloudflare.com:443?transport=tcp",
	"turns:turn.cloudflare.com:5349?transport=tcp",
}

const maxICEURLs = 4

// Config configura o cliente.
type Config struct {
	BaseURL   string
	AppID     string
	AppToken  string
	TurnKeyID string
	TurnToken string
	HTTP      *http.Client
	Clock     clockwork.Clock
}

// Client fala com a API do Cloudflare Realtime.
type Client struct {
	cfg            Config
	requestTimeout time.Duration

	iceMu      sync.Mutex
	ice        []ICEServer
	iceExpires time.Time
}

// New cria um cliente. Campos vazios recebem padrões.
func New(cfg Config) *Client {
	if cfg.BaseURL == "" {
		cfg.BaseURL = defaultBaseURL
	}
	cfg.BaseURL = strings.TrimRight(cfg.BaseURL, "/")
	if cfg.HTTP == nil {
		cfg.HTTP = http.DefaultClient
	}
	if cfg.Clock == nil {
		cfg.Clock = clockwork.NewRealClock()
	}
	return &Client{cfg: cfg, requestTimeout: 10 * time.Second}
}

// LocalTrack é uma track publicada pela sessão.
type LocalTrack struct{ Mid, TrackName string }

// RemoteTrack é uma track de outra sessão a assinar. PreferredRid vazio
// significa sem simulcast (áudio).
type RemoteTrack struct{ SessionID, TrackName, PreferredRid string }

// Subscription é o resultado de assinar tracks.
type Subscription struct {
	OfferSDP           string
	NeedsRenegotiation bool
	Mids               map[string]string // trackName → mid
}

// ICEServer segue o formato de RTCIceServer.
type ICEServer struct {
	URLs       []string `json:"urls"`
	Username   string   `json:"username,omitempty"`
	Credential string   `json:"credential,omitempty"`
}

type sessionDescription struct {
	Type string `json:"type"`
	SDP  string `json:"sdp"`
}

type simulcast struct {
	PreferredRid     string `json:"preferredRid"`
	PriorityOrdering string `json:"priorityOrdering,omitempty"`
	RidNotAvailable  string `json:"ridNotAvailable,omitempty"`
}

type trackObject struct {
	Location         string     `json:"location,omitempty"`
	Mid              string     `json:"mid,omitempty"`
	SessionID        string     `json:"sessionId,omitempty"`
	TrackName        string     `json:"trackName,omitempty"`
	Simulcast        *simulcast `json:"simulcast,omitempty"`
	ErrorCode        string     `json:"errorCode,omitempty"`
	ErrorDescription string     `json:"errorDescription,omitempty"`
}

type tracksResponse struct {
	RequiresImmediateRenegotiation bool                `json:"requiresImmediateRenegotiation"`
	Tracks                         []trackObject       `json:"tracks"`
	SessionDescription             *sessionDescription `json:"sessionDescription"`
	ErrorCode                      string              `json:"errorCode"`
	ErrorDescription               string              `json:"errorDescription"`
}

func (c *Client) sfuConfigured() bool { return c.cfg.AppID != "" && c.cfg.AppToken != "" }

// do faz uma chamada à API e decodifica a resposta em out (pode ser nil).
func (c *Client) do(ctx context.Context, method, url, token string, body, out any) error {
	ctx, cancel := context.WithTimeout(ctx, c.requestTimeout)
	defer cancel()
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, url, rd)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := c.cfg.HTTP.Do(req)
	if err != nil {
		return fmt.Errorf("cloudflare: %s %s: %w", method, url, err)
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return fmt.Errorf("cloudflare: lendo resposta: %w", err)
	}
	if res.StatusCode < 200 || res.StatusCode > 299 {
		var e struct {
			ErrorCode        string `json:"errorCode"`
			ErrorDescription string `json:"errorDescription"`
		}
		_ = json.Unmarshal(raw, &e)
		return &APIError{Status: res.StatusCode, Code: e.ErrorCode, Description: e.ErrorDescription}
	}
	if out == nil || len(raw) == 0 {
		return nil
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("cloudflare: resposta inválida: %w", err)
	}
	return nil
}

func (c *Client) sfu(ctx context.Context, method, path string, body any) (tracksResponse, error) {
	var out tracksResponse
	if !c.sfuConfigured() {
		return out, ErrNotConfigured
	}
	url := c.cfg.BaseURL + "/apps/" + c.cfg.AppID + path
	if err := c.do(ctx, method, url, c.cfg.AppToken, body, &out); err != nil {
		return out, err
	}
	if out.ErrorCode != "" {
		return out, fmt.Errorf("cloudflare: %s %s", out.ErrorCode, out.ErrorDescription)
	}
	for _, t := range out.Tracks {
		if t.ErrorCode != "" {
			return out, fmt.Errorf("cloudflare: track %s%s: %s %s", t.TrackName, t.Mid, t.ErrorCode, t.ErrorDescription)
		}
	}
	return out, nil
}

// NewSession cria uma sessão (uma PeerConnection) no SFU.
func (c *Client) NewSession(ctx context.Context) (string, error) {
	if !c.sfuConfigured() {
		return "", ErrNotConfigured
	}
	var out struct {
		SessionID string `json:"sessionId"`
	}
	url := c.cfg.BaseURL + "/apps/" + c.cfg.AppID + "/sessions/new"
	if err := c.do(ctx, http.MethodPost, url, c.cfg.AppToken, nil, &out); err != nil {
		return "", err
	}
	if out.SessionID == "" {
		return "", errors.New("cloudflare: sessão sem id")
	}
	return out.SessionID, nil
}

// Publish publica as tracks locais da oferta e devolve a resposta SDP.
func (c *Client) Publish(ctx context.Context, sessionID, offerSDP string, tracks []LocalTrack) (string, error) {
	objs := make([]trackObject, len(tracks))
	for i, t := range tracks {
		objs[i] = trackObject{Location: "local", Mid: t.Mid, TrackName: t.TrackName}
	}
	out, err := c.sfu(ctx, http.MethodPost, "/sessions/"+sessionID+"/tracks/new", map[string]any{
		"sessionDescription": sessionDescription{Type: "offer", SDP: offerSDP},
		"tracks":             objs,
	})
	if err != nil {
		return "", err
	}
	if out.SessionDescription == nil || out.SessionDescription.Type != "answer" {
		return "", errors.New("cloudflare: publicação sem resposta SDP")
	}
	return out.SessionDescription.SDP, nil
}

// Subscribe assina tracks de outras sessões. O vídeo usa simulcast com a
// camada escolhida pelo cliente (priorityOrdering "none").
func (c *Client) Subscribe(ctx context.Context, sessionID string, tracks []RemoteTrack) (Subscription, error) {
	objs := make([]trackObject, len(tracks))
	for i, t := range tracks {
		objs[i] = trackObject{Location: "remote", SessionID: t.SessionID, TrackName: t.TrackName}
		if t.PreferredRid != "" {
			objs[i].Simulcast = &simulcast{PreferredRid: t.PreferredRid, PriorityOrdering: "none", RidNotAvailable: "asciibetical"}
		}
	}
	out, err := c.sfu(ctx, http.MethodPost, "/sessions/"+sessionID+"/tracks/new", map[string]any{"tracks": objs})
	if err != nil {
		return Subscription{}, err
	}
	sub := Subscription{NeedsRenegotiation: out.RequiresImmediateRenegotiation, Mids: map[string]string{}}
	if out.SessionDescription != nil {
		sub.OfferSDP = out.SessionDescription.SDP
	}
	for _, t := range out.Tracks {
		sub.Mids[t.TrackName] = t.Mid
	}
	return sub, nil
}

// Renegotiate envia a resposta SDP do cliente a uma oferta do SFU.
func (c *Client) Renegotiate(ctx context.Context, sessionID, answerSDP string) error {
	_, err := c.sfu(ctx, http.MethodPut, "/sessions/"+sessionID+"/renegotiate", map[string]any{
		"sessionDescription": sessionDescription{Type: "answer", SDP: answerSDP},
	})
	return err
}

// SetLayer troca a camada de simulcast recebida numa track assinada.
func (c *Client) SetLayer(ctx context.Context, sessionID, mid, rid string) error {
	_, err := c.sfu(ctx, http.MethodPut, "/sessions/"+sessionID+"/tracks/update", map[string]any{
		"tracks": []trackObject{{Mid: mid, Simulcast: &simulcast{PreferredRid: rid}}},
	})
	return err
}

// CloseTracks fecha tracks sem renegociar (force), parando o tráfego na hora.
// HTTP 410 não é erro: o cliente já fechou a PeerConnection, a Cloudflare
// derrubou a sessão junto e as tracks não existem mais.
func (c *Client) CloseTracks(ctx context.Context, sessionID string, mids []string) error {
	objs := make([]trackObject, len(mids))
	for i, m := range mids {
		objs[i] = trackObject{Mid: m}
	}
	_, err := c.sfu(ctx, http.MethodPut, "/sessions/"+sessionID+"/tracks/close", map[string]any{
		"tracks": objs,
		"force":  true,
	})
	var ae *APIError
	if errors.As(err, &ae) && ae.Status == http.StatusGone {
		return nil
	}
	return err
}

// ICEServers devolve servidores STUN/TURN com credenciais temporárias,
// filtrados e em cache.
func (c *Client) ICEServers(ctx context.Context) ([]ICEServer, error) {
	if c.cfg.TurnKeyID == "" || c.cfg.TurnToken == "" {
		return nil, ErrNotConfigured
	}
	c.iceMu.Lock()
	defer c.iceMu.Unlock()
	now := c.cfg.Clock.Now()
	if c.ice != nil && !now.After(c.iceExpires.Add(-iceRenewBefore)) { // renova só quando faltar menos de 1h
		return c.ice, nil
	}
	var out struct {
		ICEServers []ICEServer `json:"iceServers"`
	}
	url := c.cfg.BaseURL + "/turn/keys/" + c.cfg.TurnKeyID + "/credentials/generate-ice-servers"
	if err := c.do(ctx, http.MethodPost, url, c.cfg.TurnToken, map[string]int{"ttl": int(iceTTL.Seconds())}, &out); err != nil {
		return nil, err
	}
	filtered := filterICE(out.ICEServers)
	if len(filtered) == 0 {
		return nil, errors.New("cloudflare: nenhum servidor ICE utilizável")
	}
	c.ice, c.iceExpires = filtered, now.Add(iceTTL)
	return filtered, nil
}

// filterICE mantém só as URLs preferidas (no máximo 4), na ordem de
// preferência; uma TURNS em 5349 só entra se faltar a de 443.
func filterICE(in []ICEServer) []ICEServer {
	type src struct {
		user, cred string
	}
	have := map[string]src{}
	for _, s := range in {
		for _, u := range s.URLs {
			have[u] = src{s.Username, s.Credential}
		}
	}
	var picked []string
	for _, u := range icePreference {
		if _, ok := have[u]; !ok {
			continue
		}
		if u == icePreference[3] && contains(picked, icePreference[2]) {
			continue
		}
		picked = append(picked, u)
		if len(picked) == maxICEURLs {
			break
		}
	}
	var outList []ICEServer
	for _, u := range picked {
		s := have[u]
		if n := len(outList); n > 0 && outList[n-1].Username == s.user && outList[n-1].Credential == s.cred {
			outList[n-1].URLs = append(outList[n-1].URLs, u)
			continue
		}
		outList = append(outList, ICEServer{URLs: []string{u}, Username: s.user, Credential: s.cred})
	}
	return outList
}

func contains(xs []string, x string) bool {
	for _, v := range xs {
		if v == x {
			return true
		}
	}
	return false
}
