// Package lobby contém o domínio de salas e sua persistência.
package lobby

import (
	"crypto/rand"
	"errors"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
)

// Políticas de "quem pode transmitir".
const (
	PolicyEveryone  = "everyone"
	PolicyPermitted = "permitted"
)

var (
	// ErrNotFound indica sala inexistente ou já excluída.
	ErrNotFound = errors.New("sala não encontrada")
	// ErrInvalidInput indica nome, nickname ou senha fora das regras.
	ErrInvalidInput = errors.New("entrada inválida")
)

// Lobby é uma sala persistida.
type Lobby struct {
	ID            uuid.UUID
	Code          string
	Name          string
	OwnerDeviceID *uuid.UUID
	PasswordHash  *string
	SharePolicy   string
	MaxMembers    int
	CreatedAt     time.Time
}

const codeAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"

// NewCode gera um código de sala de 8 caracteres sem caracteres ambíguos.
func NewCode() string {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}
	for i := range b {
		// 256 é múltiplo de 32, então o módulo não enviesa.
		b[i] = codeAlphabet[int(b[i])%len(codeAlphabet)]
	}
	return string(b[:])
}

func normalize(s string, maxRunes int) (string, error) {
	s = strings.TrimSpace(s)
	n := utf8.RuneCountInString(s)
	if n == 0 || n > maxRunes || !utf8.ValidString(s) {
		return "", ErrInvalidInput
	}
	for _, r := range s {
		if unicode.IsControl(r) {
			return "", ErrInvalidInput
		}
	}
	return s, nil
}

// NormalizeName valida e normaliza o nome da sala (1 a 40 runas).
func NormalizeName(s string) (string, error) { return normalize(s, 40) }

// NormalizeNickname valida e normaliza o nickname (1 a 24 runas).
func NormalizeNickname(s string) (string, error) { return normalize(s, 24) }

// ValidatePassword valida a senha da sala (1 a 64 runas).
func ValidatePassword(s string) error {
	n := utf8.RuneCountInString(s)
	if n == 0 || n > 64 || !utf8.ValidString(s) {
		return ErrInvalidInput
	}
	return nil
}
