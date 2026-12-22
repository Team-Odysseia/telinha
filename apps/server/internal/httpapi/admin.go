package httpapi

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jonboulle/clockwork"

	"github.com/Team-Odysseia/telinha/apps/server/internal/lobby"
	"github.com/Team-Odysseia/telinha/apps/server/internal/room"
	"github.com/Team-Odysseia/telinha/apps/server/internal/usage"
)

// AdminRooms é o que o painel usa das salas (implementado por *room.Manager).
type AdminRooms interface {
	Snapshot() []room.RoomSnapshot
	DeleteRoom(ctx context.Context, code string) error
	EjectDevice(id uuid.UUID)
	EjectIP(ip netip.Addr)
	LockAll()
	ApplyQualityCap(ctx context.Context)
}

// AdminBudget é o que o painel usa do orçamento (implementado por *usage.Budget).
type AdminBudget interface {
	Snapshot() usage.Usage
	SetLock(ctx context.Context, locked bool) error
	Reevaluate(ctx context.Context) bool
}

// AdminBans é o que o painel usa dos bans globais (implementado por *lobby.PgStore).
type AdminBans interface {
	AddGlobalBan(ctx context.Context, deviceID *uuid.UUID, ip *netip.Addr, blockIP bool, reason string) error
	ListGlobalBans(ctx context.Context) ([]lobby.GlobalBan, error)
	DeleteGlobalBan(ctx context.Context, id uuid.UUID) error
}

// AdminDeps são as dependências do painel admin. Sem Secret, o painel não existe.
type AdminDeps struct {
	Secret       string
	Rooms        AdminRooms
	Budget       AdminBudget
	Bans         AdminBans
	Live         *usage.Live
	SaveSettings func(ctx context.Context, s usage.Settings) error
	FreeGB       int
	Clock        clockwork.Clock
}

const (
	adminMaxFailures = 10
	adminFailWindow  = 10 * time.Minute
)

type adminAPI struct {
	d          *AdminDeps
	secretHash [32]byte
	clientIP   func(*http.Request) netip.Addr

	mu     sync.Mutex
	fails  map[netip.Addr][]time.Time
	lastGC time.Time
}

func newAdminAPI(d *AdminDeps, clientIP func(*http.Request) netip.Addr) *adminAPI {
	if d.Clock == nil {
		d.Clock = clockwork.NewRealClock()
	}
	return &adminAPI{d: d, secretHash: sha256.Sum256([]byte(d.Secret)), clientIP: clientIP, fails: map[netip.Addr][]time.Time{}}
}

func mountAdmin(r chi.Router, d *AdminDeps, clientIP func(*http.Request) netip.Addr) {
	a := newAdminAPI(d, clientIP)
	r.Route("/api/admin", func(r chi.Router) {
		r.Use(a.auth)
		r.Get("/overview", a.overview)
		r.Put("/settings", a.putSettings)
		r.Post("/budget/lock", a.lock(true))
		r.Post("/budget/unlock", a.lock(false))
		r.Delete("/rooms/{code}", a.deleteRoom)
		r.Get("/bans", a.listBans)
		r.Post("/bans", a.addBan)
		r.Delete("/bans/{id}", a.deleteBan)
	})
}

// recentFailures devolve as falhas do IP na janela (e poda as antigas).
func (a *adminAPI) recentFailures(ip netip.Addr, now time.Time) []time.Time {
	kept := a.fails[ip][:0]
	for _, t := range a.fails[ip] {
		if now.Sub(t) < adminFailWindow {
			kept = append(kept, t)
		}
	}
	if len(kept) == 0 {
		delete(a.fails, ip)
		return nil
	}
	a.fails[ip] = kept
	return kept
}

func (a *adminAPI) auth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ip := a.clientIP(r)
		now := a.d.Clock.Now()
		a.mu.Lock()
		if now.Sub(a.lastGC) >= adminFailWindow {
			for k := range a.fails {
				a.recentFailures(k, now)
			}
			a.lastGC = now
		}
		blocked := len(a.recentFailures(ip, now)) >= adminMaxFailures
		a.mu.Unlock()
		if blocked {
			writeErr(w, http.StatusTooManyRequests, "rate_limited")
			return
		}
		tok, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		h := sha256.Sum256([]byte(tok))
		if subtle.ConstantTimeCompare(h[:], a.secretHash[:]) != 1 {
			a.mu.Lock()
			a.fails[ip] = append(a.recentFailures(ip, now), now)
			a.mu.Unlock()
			writeErr(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		next.ServeHTTP(w, r)
	})
}

type adminUsage struct {
	PeriodStart string  `json:"periodStart"`
	EgressGB    float64 `json:"egressGB"`
	FreeGB      int     `json:"freeGB"`
	LockGB      int     `json:"lockGB"`
	WarnPercent int     `json:"warnPercent"`
	Locked      bool    `json:"locked"`
	Override    bool    `json:"override"`
	ProjectedGB float64 `json:"projectedGB"`
}

type adminMember struct {
	ID        string `json:"id"`
	Nickname  string `json:"nickname"`
	IP        string `json:"ip"`
	IsOwner   bool   `json:"isOwner"`
	Streaming bool   `json:"streaming"`
}

type adminRoom struct {
	Code    string        `json:"code"`
	Name    string        `json:"name"`
	Members []adminMember `json:"members"`
	Streams int           `json:"streams"`
}

func round1(x float64) float64 { return math.Round(x*10) / 10 }

func (a *adminAPI) overview(w http.ResponseWriter, _ *http.Request) {
	u := a.d.Budget.Snapshot()
	st := a.d.Live.Get()
	now := a.d.Clock.Now()
	egressGB := float64(u.EgressBytes) / float64(usage.GB)
	next := u.PeriodStart.AddDate(0, 1, 0)
	frac := float64(now.Sub(u.PeriodStart)) / float64(next.Sub(u.PeriodStart))
	projected := egressGB
	if frac > 0.01 {
		projected = egressGB / frac
	}
	rooms := []adminRoom{}
	for _, s := range a.d.Rooms.Snapshot() {
		ar := adminRoom{Code: s.Code, Name: s.Name, Streams: s.Streams, Members: []adminMember{}}
		for _, m := range s.Members {
			ip := ""
			if m.IP.IsValid() {
				ip = m.IP.String()
			}
			ar.Members = append(ar.Members, adminMember{ID: m.ID.String(), Nickname: m.Nickname, IP: ip, IsOwner: m.IsOwner, Streaming: m.Streaming})
		}
		rooms = append(rooms, ar)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"usage": adminUsage{
			PeriodStart: u.PeriodStart.Format(time.DateOnly), EgressGB: round1(egressGB), FreeGB: a.d.FreeGB,
			LockGB: st.LockGB, WarnPercent: st.WarnPercent, Locked: u.Locked, Override: u.Override, ProjectedGB: round1(projected),
		},
		"settings": st,
		"rooms":    rooms,
	})
}

func (a *adminAPI) putSettings(w http.ResponseWriter, r *http.Request) {
	var s usage.Settings
	if json.NewDecoder(r.Body).Decode(&s) != nil ||
		s.LockGB < 1 || s.LockGB > 1000 || s.WarnPercent < 1 || s.WarnPercent > 99 ||
		(s.QualityCap != "720p" && s.QualityCap != "360p") || s.DefaultMaxMembers < 2 || s.DefaultMaxMembers > 50 {
		writeErr(w, http.StatusBadRequest, "invalid_request")
		return
	}
	if err := a.d.SaveSettings(r.Context(), s); err != nil {
		writeErr(w, http.StatusInternalServerError, "internal")
		return
	}
	a.d.Live.Set(s)
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 15*time.Second)
	defer cancel()
	a.d.Rooms.ApplyQualityCap(ctx)
	if a.d.Budget.Reevaluate(ctx) {
		a.d.Rooms.LockAll()
	}
	writeJSON(w, http.StatusOK, s)
}

func (a *adminAPI) lock(locked bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		err := a.d.Budget.SetLock(r.Context(), locked)
		if errors.Is(err, usage.ErrOverFreeTier) {
			writeErr(w, http.StatusConflict, "over_free_tier")
			return
		}
		if err != nil {
			writeErr(w, http.StatusInternalServerError, "internal")
			return
		}
		if locked {
			a.d.Rooms.LockAll()
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

func (a *adminAPI) deleteRoom(w http.ResponseWriter, r *http.Request) {
	err := a.d.Rooms.DeleteRoom(r.Context(), chi.URLParam(r, "code"))
	if errors.Is(err, room.ErrRoomNotFound) {
		writeErr(w, http.StatusNotFound, "lobby_not_found")
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type adminBan struct {
	ID        string    `json:"id"`
	DeviceID  string    `json:"deviceId,omitempty"`
	IP        string    `json:"ip,omitempty"`
	BlockIP   bool      `json:"blockIp"`
	Reason    string    `json:"reason"`
	Nickname  string    `json:"nickname,omitempty"`
	CreatedAt time.Time `json:"createdAt"`
}

func (a *adminAPI) listBans(w http.ResponseWriter, r *http.Request) {
	bans, err := a.d.Bans.ListGlobalBans(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal")
		return
	}
	out := make([]adminBan, 0, len(bans))
	for _, b := range bans {
		ab := adminBan{ID: b.ID.String(), BlockIP: b.BlockIP, Reason: b.Reason, Nickname: b.Nickname, CreatedAt: b.CreatedAt}
		if b.DeviceID != nil {
			ab.DeviceID = b.DeviceID.String()
		}
		if b.IP != nil {
			ab.IP = b.IP.String()
		}
		out = append(out, ab)
	}
	writeJSON(w, http.StatusOK, out)
}

func (a *adminAPI) addBan(w http.ResponseWriter, r *http.Request) {
	var req struct {
		DeviceID string `json:"deviceId"`
		IP       string `json:"ip"`
		BlockIP  bool   `json:"blockIp"`
		Reason   string `json:"reason"`
	}
	if json.NewDecoder(r.Body).Decode(&req) != nil || len(req.Reason) > 200 {
		writeErr(w, http.StatusBadRequest, "invalid_request")
		return
	}
	var dev *uuid.UUID
	var ip *netip.Addr
	if req.DeviceID != "" {
		id, err := uuid.Parse(req.DeviceID)
		if err != nil {
			writeErr(w, http.StatusBadRequest, "invalid_request")
			return
		}
		dev = &id
	}
	if req.IP != "" {
		addr, err := netip.ParseAddr(req.IP)
		if err != nil {
			writeErr(w, http.StatusBadRequest, "invalid_request")
			return
		}
		ip = &addr
	}
	if dev == nil && ip == nil {
		writeErr(w, http.StatusBadRequest, "invalid_request")
		return
	}
	if err := a.d.Bans.AddGlobalBan(r.Context(), dev, ip, req.BlockIP && ip != nil, req.Reason); err != nil {
		writeErr(w, http.StatusInternalServerError, "internal")
		return
	}
	if dev != nil {
		a.d.Rooms.EjectDevice(*dev)
	}
	if ip != nil && req.BlockIP {
		a.d.Rooms.EjectIP(*ip)
	}
	w.WriteHeader(http.StatusCreated)
}

func (a *adminAPI) deleteBan(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid_request")
		return
	}
	err = a.d.Bans.DeleteGlobalBan(r.Context(), id)
	if errors.Is(err, lobby.ErrNotFound) {
		writeErr(w, http.StatusNotFound, "not_found")
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
