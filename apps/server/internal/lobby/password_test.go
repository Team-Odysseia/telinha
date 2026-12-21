package lobby

import (
	"strings"
	"testing"
)

func TestPasswordRoundTrip(t *testing.T) {
	h, err := HashPassword("segredo")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(h, "$argon2id$v=19$m=65536,t=1,p=4$") {
		t.Fatalf("hash inesperado: %s", h)
	}
	if !VerifyPassword(h, "segredo") {
		t.Fatal("senha certa não confere")
	}
	if VerifyPassword(h, "errado") {
		t.Fatal("senha errada conferiu")
	}
	if VerifyPassword("lixo", "segredo") {
		t.Fatal("hash malformado conferiu")
	}
}
