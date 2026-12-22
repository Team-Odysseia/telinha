package apps

import (
	"crypto/rand"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jonboulle/clockwork"
)

const (
	codeAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789" // sem O/0/I/1
	codeTTL      = 10 * time.Minute
	codesPerMin  = 5
)

var (
	// ErrBadCode: código inexistente, expirado ou já usado.
	ErrBadCode = errors.New("código de pareamento inválido ou expirado")
	// ErrTooMany: códigos demais pedidos em pouco tempo.
	ErrTooMany = errors.New("códigos demais")
)

type pending struct {
	device  uuid.UUID
	expires time.Time
}

// Pairing guarda os códigos de pareamento em memória (uso único, 10 min).
type Pairing struct {
	clock clockwork.Clock

	mu     sync.Mutex
	codes  map[string]pending
	issued map[uuid.UUID][]time.Time
}

// NewPairing cria o guardião de códigos.
func NewPairing(clock clockwork.Clock) *Pairing {
	return &Pairing{clock: clock, codes: map[string]pending{}, issued: map[uuid.UUID][]time.Time{}}
}

func normalize(code string) string {
	c := strings.ToUpper(strings.TrimSpace(code))
	return strings.ReplaceAll(c, "-", "")
}

// Code gera um código novo para o dispositivo.
func (p *Pairing) Code(device uuid.UUID) (string, time.Time, error) {
	now := p.clock.Now()
	p.mu.Lock()
	defer p.mu.Unlock()
	p.sweepLocked(now)
	recent := p.issued[device][:0]
	for _, t := range p.issued[device] {
		if now.Sub(t) < time.Minute {
			recent = append(recent, t)
		}
	}
	if len(recent) >= codesPerMin {
		p.issued[device] = recent
		return "", time.Time{}, ErrTooMany
	}
	p.issued[device] = append(recent, now)
	for {
		var b [8]byte
		if _, err := rand.Read(b[:]); err != nil {
			return "", time.Time{}, err
		}
		for i := range b {
			b[i] = codeAlphabet[int(b[i])%len(codeAlphabet)]
		}
		raw := string(b[:])
		if _, taken := p.codes[raw]; taken {
			continue
		}
		exp := now.Add(codeTTL)
		p.codes[raw] = pending{device: device, expires: exp}
		return raw[:4] + "-" + raw[4:], exp, nil
	}
}

// Redeem consome o código e devolve o dispositivo que o pediu.
func (p *Pairing) Redeem(code string) (uuid.UUID, error) {
	raw := normalize(code)
	now := p.clock.Now()
	p.mu.Lock()
	defer p.mu.Unlock()
	pd, ok := p.codes[raw]
	if !ok || now.After(pd.expires) {
		return uuid.Nil, ErrBadCode
	}
	delete(p.codes, raw)
	return pd.device, nil
}

func (p *Pairing) sweepLocked(now time.Time) {
	for c, pd := range p.codes {
		if now.After(pd.expires) {
			delete(p.codes, c)
		}
	}
	for d, ts := range p.issued {
		if len(ts) == 0 || now.Sub(ts[len(ts)-1]) >= time.Minute {
			delete(p.issued, d)
		}
	}
}
