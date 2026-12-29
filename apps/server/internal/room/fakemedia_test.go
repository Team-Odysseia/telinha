package room

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/Team-Odysseia/telinha/apps/server/internal/cloudflare"
)

type mediaCall struct {
	Method  string
	Session string
	Arg     string
	Tracks  []cloudflare.LocalTrack
	Remote  []cloudflare.RemoteTrack
	Mids    []string
}

// FakeMedia imita a Cloudflare: sessões S1, S2…, SDPs previsíveis.
type FakeMedia struct {
	mu    sync.Mutex
	n     int
	calls []mediaCall
	fail  map[string]error
	block map[string]chan struct{}
}

func NewFakeMedia() *FakeMedia {
	return &FakeMedia{fail: map[string]error{}, block: map[string]chan struct{}{}}
}

func (f *FakeMedia) Fail(method string) {
	f.mu.Lock()
	f.fail[method] = errors.New("falha simulada")
	f.mu.Unlock()
}

func (f *FakeMedia) Unfail(method string) {
	f.mu.Lock()
	delete(f.fail, method)
	f.mu.Unlock()
}

// Block faz method esperar até o canal devolvido ser fechado.
func (f *FakeMedia) Block(method string) chan struct{} {
	f.mu.Lock()
	defer f.mu.Unlock()
	ch := make(chan struct{})
	f.block[method] = ch
	return ch
}

func (f *FakeMedia) enter(c mediaCall) error {
	f.mu.Lock()
	f.calls = append(f.calls, c)
	err := f.fail[c.Method]
	ch := f.block[c.Method]
	f.mu.Unlock()
	if ch != nil {
		<-ch
	}
	return err
}

func (f *FakeMedia) Calls(method string) []mediaCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []mediaCall
	for _, c := range f.calls {
		if c.Method == method {
			out = append(out, c)
		}
	}
	return out
}

// CallCount conta todas as chamadas feitas até agora.
func (f *FakeMedia) CallCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.calls)
}

// Closed diz se CloseTracks foi chamado na sessão.
func (f *FakeMedia) Closed(session string) bool {
	for _, c := range f.Calls("CloseTracks") {
		if c.Session == session {
			return true
		}
	}
	return false
}

func (f *FakeMedia) NewSession(context.Context) (string, error) {
	f.mu.Lock()
	f.n++
	id := fmt.Sprintf("S%d", f.n)
	f.mu.Unlock()
	if err := f.enter(mediaCall{Method: "NewSession", Session: id}); err != nil {
		return "", err
	}
	return id, nil
}

func (f *FakeMedia) Publish(_ context.Context, s, offer string, tr []cloudflare.LocalTrack) (string, error) {
	if err := f.enter(mediaCall{Method: "Publish", Session: s, Arg: offer, Tracks: tr}); err != nil {
		return "", err
	}
	return "ANSWER:" + offer, nil
}

func (f *FakeMedia) Subscribe(_ context.Context, s string, tr []cloudflare.RemoteTrack) (cloudflare.Subscription, error) {
	if err := f.enter(mediaCall{Method: "Subscribe", Session: s, Remote: tr}); err != nil {
		return cloudflare.Subscription{}, err
	}
	mids := map[string]string{}
	for _, t := range tr {
		mids[t.TrackName] = t.TrackName + "-" + s
	}
	return cloudflare.Subscription{OfferSDP: "OFFER:" + s, NeedsRenegotiation: true, Mids: mids}, nil
}

func (f *FakeMedia) Renegotiate(_ context.Context, s, answer string) error {
	return f.enter(mediaCall{Method: "Renegotiate", Session: s, Arg: answer})
}

func (f *FakeMedia) SetLayer(_ context.Context, s, mid, rid string) error {
	return f.enter(mediaCall{Method: "SetLayer", Session: s, Arg: rid, Mids: []string{mid}})
}

func (f *FakeMedia) CloseTracks(_ context.Context, s string, mids []string) error {
	return f.enter(mediaCall{Method: "CloseTracks", Session: s, Mids: mids})
}

func (f *FakeMedia) ICEServers(context.Context) ([]cloudflare.ICEServer, error) {
	if err := f.enter(mediaCall{Method: "ICEServers"}); err != nil {
		return nil, err
	}
	return []cloudflare.ICEServer{{URLs: []string{"stun:x"}}, {URLs: []string{"turn:y"}, Username: "u", Credential: "c"}}, nil
}
