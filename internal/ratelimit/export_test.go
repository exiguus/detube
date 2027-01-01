package ratelimit

// This file exposes internals to the external test package only.

// LimiterCountForTest exposes the number of tracked limiters; the count is
// not observable through Allow alone because a full-burst limiter behaves
// like a freshly created one.
func (m *Manager) LimiterCountForTest() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.limiters)
}
