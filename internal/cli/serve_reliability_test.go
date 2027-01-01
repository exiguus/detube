package cli_test

import (
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/exiguus/detube/internal/cli"
)

const (
	probeInterval       = 25 * time.Millisecond
	probeTimeout        = 10 * time.Second
	probeRequestTimeout = 2 * time.Second
	signalInterval      = 25 * time.Millisecond
	signalTimeout       = 10 * time.Second
)

// freePort returns a free TCP port, closing the probe listener so the server
// under test can bind it.
func freePort(t *testing.T) int {
	t.Helper()
	listener, err := net.Listen("tcp", ":0")
	if err != nil {
		t.Fatalf("reserve free port: %v", err)
	}
	defer func() { _ = listener.Close() }()
	_, raw, serr := net.SplitHostPort(listener.Addr().String())
	if serr != nil {
		t.Fatalf("split listener address: %v", serr)
	}
	port, aerr := strconv.Atoi(raw)
	if aerr != nil {
		t.Fatalf("parse listener port: %v", aerr)
	}
	return port
}

func waitForHealth(url string) bool {
	client := &http.Client{
		Transport: &http.Transport{DisableKeepAlives: true},
		Timeout:   probeRequestTimeout,
	}
	deadline := time.Now().Add(probeTimeout)
	for time.Now().Before(deadline) {
		resp, err := client.Get(url)
		if err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return true
			}
		}
		time.Sleep(probeInterval)
	}
	return false
}

// armSignalGuard catches the termination signals for the rest of the test so
// the process survives them before the server under test registers its handler.
func armSignalGuard(t *testing.T) {
	t.Helper()
	guard := make(chan os.Signal, 1)
	signal.Notify(guard, os.Interrupt, syscall.SIGTERM)
	t.Cleanup(func() { signal.Stop(guard) })
}

func sendSIGTERM() {
	_ = syscall.Kill(syscall.Getpid(), syscall.SIGTERM)
}

// runServe starts the serve command in a goroutine and returns its exit code
// channel; the signal guard must be armed first.
func runServe(t *testing.T) <-chan int {
	t.Helper()
	exitCh := make(chan int, 1)
	done := make(chan struct{})
	go func() {
		exitCh <- cli.Main([]string{"serve"})
		close(done)
	}()
	t.Cleanup(func() {
		select {
		case <-done:
			return
		default:
		}
		sendSIGTERM()
		select {
		case <-done:
		case <-time.After(signalTimeout):
		}
	})
	return exitCh
}

// terminateAndWait delivers SIGTERM until the serve command reports its exit
// code; deliveries repeat because early signals are absorbed by the signal
// guard only.
func terminateAndWait(t *testing.T, exitCh <-chan int) int {
	t.Helper()
	deadline := time.Now().Add(signalTimeout)
	for {
		sendSIGTERM()
		select {
		case code := <-exitCh:
			return code
		case <-time.After(signalInterval):
		}
		if time.Now().After(deadline) {
			t.Fatal("serve did not shut down after SIGTERM")
		}
	}
}

func TestServeGracefulShutdown(t *testing.T) {
	dataDir := setupEnv(t, "")
	port := freePort(t)
	t.Setenv("PORT", strconv.Itoa(port))

	armSignalGuard(t)
	exitCh := runServe(t)

	base := "http://127.0.0.1:" + strconv.Itoa(port)
	if !waitForHealth(base + "/healthz") {
		t.Fatalf("serve did not come up on %s", base)
	}
	resp, err := http.Get(base + "/")
	if err != nil {
		t.Fatalf("get /: %v", err)
	}
	body, rerr := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if rerr != nil {
		t.Fatalf("read body: %v", rerr)
	}
	if resp.StatusCode != http.StatusOK {
		t.Errorf("get / = %d, want %d", resp.StatusCode, http.StatusOK)
	}
	if !strings.Contains(string(body), "No static website") {
		t.Errorf("placeholder page missing: %s", body)
	}

	if code := terminateAndWait(t, exitCh); code != 0 {
		t.Errorf("serve exit code = %d, want 0 after graceful shutdown", code)
	}

	status, serr := os.ReadFile(filepath.Join(dataDir, "status.md"))
	if serr != nil {
		t.Fatalf("read status: %v", serr)
	}
	for _, want := range []string{"ok: true", "command: serve"} {
		if !strings.Contains(string(status), want) {
			t.Errorf("status should contain %q: %s", want, status)
		}
	}

	if listener, lerr := net.Listen("tcp", ":"+strconv.Itoa(port)); lerr != nil {
		t.Errorf("port %d still bound after shutdown: %v", port, lerr)
	} else {
		_ = listener.Close()
	}
}
