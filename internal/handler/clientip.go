package handler

import (
	"net"
	"net/http"
	"strings"
)

func ipInNets(ip net.IP, nets []*net.IPNet) bool {
	if ip == nil {
		return false
	}
	for _, network := range nets {
		if network.Contains(ip) {
			return true
		}
	}
	return false
}

func remoteHost(req *http.Request) string {
	host, _, err := net.SplitHostPort(req.RemoteAddr)
	if err != nil {
		return req.RemoteAddr
	}
	return host
}

// ClientIP returns the client IP used for rate limiting. Forwarding headers
// count only when the direct peer is a trusted proxy; otherwise they are
// spoofing attempts and the peer address is returned (fail closed). The
// X-Forwarded-For chain is walked right-to-left, skipping trusted proxies,
// and the nearest untrusted address wins; unparseable entries or all-trusted
// chains fail closed to the peer address. Without trusted proxies the peer
// address is always returned.
func ClientIP(req *http.Request, trusted []*net.IPNet) string {
	remote := remoteHost(req)
	if len(trusted) == 0 {
		return remote
	}
	if peer := net.ParseIP(remote); !ipInNets(peer, trusted) {
		return remote
	}
	if xff := req.Header.Get("X-Forwarded-For"); xff != "" {
		return xffClient(xff, trusted, remote)
	}
	if realIP := strings.TrimSpace(req.Header.Get("X-Real-IP")); realIP != "" {
		if ip := net.ParseIP(realIP); ip != nil && !ipInNets(ip, trusted) {
			return realIP
		}
	}
	return remote
}

// xffClient returns the nearest untrusted address in the chain, or fallback.
func xffClient(xff string, trusted []*net.IPNet, fallback string) string {
	parts := strings.Split(xff, ",")
	for idx := len(parts) - 1; idx >= 0; idx-- {
		entry := strings.TrimSpace(parts[idx])
		ip := net.ParseIP(entry)
		if ip == nil {
			return fallback
		}
		if !ipInNets(ip, trusted) {
			return entry
		}
	}
	return fallback
}
