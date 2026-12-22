package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"

	"github.com/Team-Odysseia/telinha/apps/server/internal/apps"
	"github.com/Team-Odysseia/telinha/apps/server/internal/config"
)

type fakeRedeemer struct{ codes map[string]uuid.UUID }

func (f *fakeRedeemer) Redeem(code string) (uuid.UUID, error) {
	id, ok := f.codes[code]
	if !ok {
		return uuid.Nil, apps.ErrBadCode
	}
	delete(f.codes, code)
	return id, nil
}

type fakeCreds struct{ created []uuid.UUID }

func (f *fakeCreds) Create(_ context.Context, d uuid.UUID) (string, error) {
	f.created = append(f.created, d)
	return "token-" + d.String(), nil
}

func TestPairEndpoint(t *testing.T) {
	dev := uuid.New()
	creds := &fakeCreds{}
	srv := httptest.NewServer(NewRouter(Deps{Config: config.Config{LobbyCreateLimit: 5}, Apps: &AppDeps{
		Pairing: &fakeRedeemer{codes: map[string]uuid.UUID{"ABCD-EFGH": dev}}, Creds: creds,
	}}))
	defer srv.Close()
	post := func(code string) (int, map[string]any) {
		b, _ := json.Marshal(map[string]string{"code": code})
		res, err := http.Post(srv.URL+"/api/app/pair", "application/json", bytes.NewReader(b))
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var out map[string]any
		_ = json.NewDecoder(res.Body).Decode(&out)
		return res.StatusCode, out
	}
	if st, out := post("ABCD-EFGH"); st != 201 || out["token"] != "token-"+dev.String() {
		t.Fatalf("parear = %d %v", st, out)
	}
	if st, out := post("ABCD-EFGH"); st != 400 || out["error"] != "invalid_code" {
		t.Fatalf("2º uso = %d %v", st, out)
	}
	for i := 0; i < 5; i++ {
		post("ZZZZ-ZZZZ")
	}
	if st, _ := post("ZZZZ-ZZZZ"); st != 429 {
		t.Fatalf("limite = %d", st)
	}
}
