package ratelimit

import (
	"net"
	"sync"
	"time"

	"golang.org/x/time/rate"
)

// Manager holds per-client rate limiters.
type Manager struct {
	mu       sync.Mutex
	limiters map[string]*rate.Limiter
	rps      float64
	burst    int
}

// NewManager returns a Manager for the given rps and burst; a non-positive
// rps disables limiting entirely.
func NewManager(rps float64, burst int) *Manager {
	return &Manager{mu: sync.Mutex{}, limiters: make(map[string]*rate.Limiter), rps: rps, burst: burst}
}

func getIP(hostport string) string {
	if host, _, err := net.SplitHostPort(hostport); err == nil {
		return host
	}
	return hostport
}

func (m *Manager) Allow(remote string) bool {
	if m.rps <= 0 {
		return true
	}
	ip := getIP(remote)
	m.mu.Lock()
	limiter, ok := m.limiters[ip]
	if !ok {
		limiter = rate.NewLimiter(rate.Limit(m.rps), m.burst)
		m.limiters[ip] = limiter
	}
	m.mu.Unlock()

	return limiter.Allow()
}

// Cleanup removes limiters that have refilled to a full burst (treated as
// idle), keeping the map small over time.
func (m *Manager) Cleanup(interval time.Duration, stop <-chan struct{}) {
	if m.rps <= 0 {
		return
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			m.mu.Lock()
			for ip, limiter := range m.limiters {
				if limiter.AllowN(time.Now(), m.burst) {
					delete(m.limiters, ip)
				}
			}
			m.mu.Unlock()
		case <-stop:
			return
		}
	}
}
