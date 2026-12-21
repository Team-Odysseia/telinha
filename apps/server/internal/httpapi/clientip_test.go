package httpapi

import (
	"net/http/httptest"
	"net/netip"
	"testing"
)

func TestClientIP(t *testing.T) {
	cases := []struct {
		name, header, headerVal, want string
	}{
		{"sem header usa RemoteAddr", "", "", "203.0.113.5"},
		{"XFF usa a última entrada", "X-Forwarded-For", "1.1.1.1, 2.2.2.2", "2.2.2.2"},
		{"header simples", "CF-Connecting-IP", "198.51.100.7", "198.51.100.7"},
		{"valor inválido cai no RemoteAddr", "CF-Connecting-IP", "lixo", "203.0.113.5"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := httptest.NewRequest("GET", "/", nil)
			r.RemoteAddr = "203.0.113.5:4567"
			if c.header != "" {
				r.Header.Set(c.header, c.headerVal)
			}
			if got := ClientIP(r, c.header); got != netip.MustParseAddr(c.want) {
				t.Fatalf("ClientIP = %s, want %s", got, c.want)
			}
		})
	}
}
