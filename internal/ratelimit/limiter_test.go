package ratelimit_test

import (
	"testing"
	"time"

	"github.com/exiguus/detube/internal/ratelimit"
)

const disabledAllowAttempts = 100

func TestNonPositiveRPSDisablesLimiting(t *testing.T) {
	t.Parallel()
	for _, rps := range []float64{0, -1} {
		manager := ratelimit.NewManager(rps, 1)
		for range disabledAllowAttempts {
			if !manager.Allow("192.0.2.1:1234") {
				t.Fatalf("Allow with rps=%v denied a request when limiting should be disabled", rps)
			}
		}
		stop := make(chan struct{})
		done := make(chan struct{})
		go func() {
			manager.Cleanup(time.Hour, stop)
			close(done)
		}()
		select {
		case <-done:
		case <-time.After(stopTimeout):
			close(stop)
			<-done
			t.Fatalf("Cleanup with rps=%v did not return when limiting was disabled", rps)
		}
	}
}

func TestAllow(t *testing.T) {
	mgr := ratelimit.NewManager(10.0, 1)
	remote := "127.0.0.1:12345"
	if !mgr.Allow(remote) {
		t.Fatalf("first request should be allowed")
	}
	if mgr.Allow(remote) {
		t.Fatalf("second immediate request should be denied")
	}
	// rps=10 refills one token per 100ms; the sleep leaves a margin.
	time.Sleep(120 * time.Millisecond)
	if !mgr.Allow(remote) {
		t.Fatalf("request after short sleep should be allowed")
	}
}
