package ratelimit_test

import (
	"testing"
	"time"

	"github.com/exiguus/detube/internal/ratelimit"
)

const (
	fastRPS = 100.0
	// slowRPS refills one token per 1000s, so an exhausted limiter stays
	// exhausted during the whole test.
	slowRPS   = 0.001
	idleBurst = 2
	busyBurst = 1

	cleanupInterval = 10 * time.Millisecond
	// neverTickInterval is so long that the ticker never fires during a test.
	neverTickInterval = time.Hour
	// refillWait lets the fast limiter refill to a full burst (10ms per
	// token, 10x margin).
	refillWait    = 100 * time.Millisecond
	cleanupWindow = 100 * time.Millisecond
	stopTimeout   = 5 * time.Second

	// testRemote is a documentation IP (RFC 5737) with a port.
	testRemote = "192.0.2.1:1234"
)

func TestCleanupExpiry(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name          string
		rps           float64
		burst         int
		wantRemaining int
		wantAllowed   bool
	}{
		{
			name:          "idle limiter with a full burst is removed",
			rps:           fastRPS,
			burst:         idleBurst,
			wantRemaining: 0,
			wantAllowed:   true,
		},
		{
			name:          "exhausted limiter without tokens is kept",
			rps:           slowRPS,
			burst:         busyBurst,
			wantRemaining: 1,
			wantAllowed:   false,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			manager := ratelimit.NewManager(test.rps, test.burst)
			if !manager.Allow(testRemote) {
				t.Fatal("first request should be allowed")
			}
			if count := manager.LimiterCountForTest(); count != 1 {
				t.Fatalf("expected one tracked limiter, got %d", count)
			}
			time.Sleep(refillWait)

			stop := make(chan struct{})
			done := make(chan struct{})
			go func() {
				manager.Cleanup(cleanupInterval, stop)
				close(done)
			}()
			time.Sleep(cleanupWindow)
			close(stop)
			select {
			case <-done:
			case <-time.After(stopTimeout):
				t.Fatal("Cleanup did not return after stop was closed")
			}

			if count := manager.LimiterCountForTest(); count != test.wantRemaining {
				t.Errorf("expected %d remaining limiters, got %d", test.wantRemaining, count)
			}
			if allowed := manager.Allow(testRemote); allowed != test.wantAllowed {
				t.Errorf("expected Allow after cleanup to be %v, got %v", test.wantAllowed, allowed)
			}
		})
	}
}

func TestCleanupReturnsWhenStopClosed(t *testing.T) {
	t.Parallel()
	manager := ratelimit.NewManager(fastRPS, idleBurst)
	stop := make(chan struct{})
	close(stop)

	done := make(chan struct{})
	go func() {
		manager.Cleanup(neverTickInterval, stop)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(stopTimeout):
		t.Fatal("Cleanup did not return for an already closed stop channel")
	}
}
