package httpapi

import (
	"net"
	"net/http"
	"net/netip"
	"strings"
)

// ClientIP resolve o IP do cliente. header vazio usa RemoteAddr; X-Forwarded-For
// usa a última entrada (a adicionada pelo proxy confiável); outros headers usam o
// valor inteiro. Valores inválidos caem para RemoteAddr.
func ClientIP(r *http.Request, header string) netip.Addr {
	if header != "" {
		v := r.Header.Get(header)
		if strings.EqualFold(header, "X-Forwarded-For") {
			parts := strings.Split(v, ",")
			v = parts[len(parts)-1]
		}
		if ip, err := netip.ParseAddr(strings.TrimSpace(v)); err == nil {
			return ip.Unmap()
		}
	}
	return remoteIP(r)
}

func remoteIP(r *http.Request) netip.Addr {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	ip, err := netip.ParseAddr(host)
	if err != nil {
		return netip.Addr{}
	}
	return ip.Unmap()
}
