package lobby

import (
	"errors"
	"strings"
	"testing"
)

func TestNewCodeAlphabet(t *testing.T) {
	const alphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	for i := 0; i < 1000; i++ {
		c := NewCode()
		if len(c) != 8 {
			t.Fatalf("código %q tem %d caracteres", c, len(c))
		}
		for _, r := range c {
			if !strings.ContainsRune(alphabet, r) {
				t.Fatalf("código %q tem caractere fora do alfabeto: %q", c, r)
			}
		}
	}
}

func TestNormalizeNickname(t *testing.T) {
	if got, err := NormalizeNickname("  ana  "); err != nil || got != "ana" {
		t.Fatalf(`"  ana  " → %q, %v`, got, err)
	}
	for _, bad := range []string{"   ", strings.Repeat("a", 25), "a\nb", ""} {
		if _, err := NormalizeNickname(bad); !errors.Is(err, ErrInvalidInput) {
			t.Errorf("%q: err = %v, want ErrInvalidInput", bad, err)
		}
	}
	if _, err := NormalizeNickname(strings.Repeat("😀", 24)); err != nil {
		t.Errorf("24 emojis: %v", err)
	}
}

func TestNormalizeName(t *testing.T) {
	if _, err := NormalizeName(strings.Repeat("a", 40)); err != nil {
		t.Errorf("40 runas: %v", err)
	}
	if _, err := NormalizeName(strings.Repeat("a", 41)); !errors.Is(err, ErrInvalidInput) {
		t.Errorf("41 runas: err = %v", err)
	}
	if _, err := NormalizeName("  "); !errors.Is(err, ErrInvalidInput) {
		t.Errorf("vazio: err = %v", err)
	}
}

func TestValidatePassword(t *testing.T) {
	if err := ValidatePassword(strings.Repeat("x", 64)); err != nil {
		t.Errorf("64 runas: %v", err)
	}
	for _, bad := range []string{"", strings.Repeat("x", 65)} {
		if err := ValidatePassword(bad); !errors.Is(err, ErrInvalidInput) {
			t.Errorf("%d runas: err = %v", len(bad), err)
		}
	}
}
