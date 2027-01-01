package handler_test

import (
	"net"
	"net/http"
	"testing"

	"github.com/exiguus/detube/internal/handler"
)

func trustedNets(t *testing.T, cidrs ...string) []*net.IPNet {
	t.Helper()
	nets := make([]*net.IPNet, 0, len(cidrs))
	for _, cidr := range cidrs {
		_, network, err := net.ParseCIDR(cidr)
		if err != nil {
			t.Fatalf("parse cidr %q: %v", cidr, err)
		}
		nets = append(nets, network)
	}
	return nets
}

func TestClientIP(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name         string
		remoteAddr   string
		xff          string
		realIP       string
		trustedCIDRs []string
		want         string
	}{
		{
			name:         "no trusted proxies returns peer host and ignores headers",
			remoteAddr:   "192.0.2.1:54321",
			xff:          "203.0.113.5",
			realIP:       "203.0.113.6",
			trustedCIDRs: nil,
			want:         "192.0.2.1",
		},
		{
			name:         "remote addr without port is returned as is",
			remoteAddr:   "192.0.2.1",
			xff:          "",
			realIP:       "",
			trustedCIDRs: nil,
			want:         "192.0.2.1",
		},
		{
			name:         "untrusted direct peer cannot spoof X-Forwarded-For",
			remoteAddr:   "192.0.2.1:54321",
			xff:          "203.0.113.5",
			realIP:       "",
			trustedCIDRs: []string{"10.0.0.0/8"},
			want:         "192.0.2.1",
		},
		{
			name:         "untrusted direct peer cannot spoof X-Real-IP",
			remoteAddr:   "192.0.2.1:54321",
			xff:          "",
			realIP:       "203.0.113.5",
			trustedCIDRs: []string{"10.0.0.0/8"},
			want:         "192.0.2.1",
		},
		{
			name:         "trusted peer with simple chain returns the client",
			remoteAddr:   "10.0.0.1:12345",
			xff:          "203.0.113.5, 10.0.0.1",
			realIP:       "",
			trustedCIDRs: []string{"10.0.0.0/8"},
			want:         "203.0.113.5",
		},
		{
			name:         "trusted peer with single untrusted entry returns it",
			remoteAddr:   "10.0.0.1:12345",
			xff:          "203.0.113.5",
			realIP:       "",
			trustedCIDRs: []string{"10.0.0.0/8"},
			want:         "203.0.113.5",
		},
		{
			name:         "spoofed leftmost entry is ignored, nearest untrusted wins",
			remoteAddr:   "10.0.0.1:12345",
			xff:          "198.51.100.7, 203.0.113.5, 10.0.0.2",
			realIP:       "",
			trustedCIDRs: []string{"10.0.0.0/8"},
			want:         "203.0.113.5",
		},
		{
			name:         "all-trusted chain fails closed to the peer",
			remoteAddr:   "10.0.0.1:12345",
			xff:          "10.0.0.2, 10.0.0.3",
			realIP:       "",
			trustedCIDRs: []string{"10.0.0.0/8"},
			want:         "10.0.0.1",
		},
		{
			name:         "invalid chain entry on the walk fails closed to the peer",
			remoteAddr:   "10.0.0.1:12345",
			xff:          "203.0.113.5, not-an-ip, 10.0.0.2",
			realIP:       "",
			trustedCIDRs: []string{"10.0.0.0/8"},
			want:         "10.0.0.1",
		},
		{
			name:         "X-Real-IP fallback is used when X-Forwarded-For is absent",
			remoteAddr:   "10.0.0.1:12345",
			xff:          "",
			realIP:       "203.0.113.5",
			trustedCIDRs: []string{"10.0.0.0/8"},
			want:         "203.0.113.5",
		},
		{
			name:         "X-Forwarded-For takes precedence over X-Real-IP",
			remoteAddr:   "10.0.0.1:12345",
			xff:          "203.0.113.5, 10.0.0.2",
			realIP:       "198.51.100.9",
			trustedCIDRs: []string{"10.0.0.0/8"},
			want:         "203.0.113.5",
		},
		{
			name:         "trusted X-Real-IP address fails closed to the peer",
			remoteAddr:   "10.0.0.1:12345",
			xff:          "",
			realIP:       "10.0.0.9",
			trustedCIDRs: []string{"10.0.0.0/8"},
			want:         "10.0.0.1",
		},
		{
			name:         "invalid X-Real-IP address fails closed to the peer",
			remoteAddr:   "10.0.0.1:12345",
			xff:          "",
			realIP:       "not-an-ip",
			trustedCIDRs: []string{"10.0.0.0/8"},
			want:         "10.0.0.1",
		},
		{
			name:         "trusted peer without forwarding headers returns the peer",
			remoteAddr:   "10.0.0.1:12345",
			xff:          "",
			realIP:       "",
			trustedCIDRs: []string{"10.0.0.0/8"},
			want:         "10.0.0.1",
		},
		{
			name:         "trusted peer without port still honors the chain",
			remoteAddr:   "10.0.0.1",
			xff:          "203.0.113.5",
			realIP:       "",
			trustedCIDRs: []string{"10.0.0.0/8"},
			want:         "203.0.113.5",
		},
		{
			name:         "ipv6 chain through a trusted proxy",
			remoteAddr:   "[fd00::1]:12345",
			xff:          "2001:db8::1, fd00::2",
			realIP:       "",
			trustedCIDRs: []string{"fd00::/8"},
			want:         "2001:db8::1",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			req := &http.Request{Header: make(http.Header), RemoteAddr: test.remoteAddr}
			if test.xff != "" {
				req.Header.Set("X-Forwarded-For", test.xff)
			}
			if test.realIP != "" {
				req.Header.Set("X-Real-IP", test.realIP)
			}
			trusted := trustedNets(t, test.trustedCIDRs...)
			if got := handler.ClientIP(req, trusted); got != test.want {
				t.Errorf("ClientIP() = %q, want %q", got, test.want)
			}
		})
	}
}
