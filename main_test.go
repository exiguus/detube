package detube_test

import (
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/exiguus/detube"
	"github.com/exiguus/detube/internal/config"
)

const (
	probeInterval       = 25 * time.Millisecond
	probeTimeout        = 10 * time.Second
	probeRequestTimeout = 2 * time.Second
	signalInterval      = 25 * time.Millisecond
	signalTimeout       = 10 * time.Second
)

func testConfig(dataDir string) config.Config {
	return config.Config{
		DataDir: dataDir,
		Web: config.WebConfig{
			Port:           "8080",
			RateLimitRPS:   0,
			RateLimitBurst: 0,
			BaseURL:        "http://localhost:8080",
			TrustedProxies: nil,
		},
		Archive: config.ArchiveConfig{
			URLFile:             filepath.Join(dataDir, "urls.txt"),
			MaxVideos:           10,
			YtdlpBin:            "yt-dlp",
			MinDurationSeconds:  600,
			MaxKeepPerChannel:   0,
			MaxChannelsPerRun:   0,
			ChannelDelaySeconds: 0,
			MaxTotalSizeGB:      100,
		},
		Notify: config.NotifyConfig{
			Token:   "",
			ChatID:  "",
			NewestN: 3,
		},
		Miniflux: config.MinifluxConfig{
			URL:    "",
			APIKey: "",
		},
	}
}

func get(t *testing.T, url string) (int, http.Header, []byte) {
	t.Helper()
	resp, err := http.Get(url)
	if err != nil {
		t.Fatalf("get %s: %v", url, err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, rerr := io.ReadAll(resp.Body)
	if rerr != nil {
		t.Fatalf("read body of %s: %v", url, rerr)
	}
	return resp.StatusCode, resp.Header, body
}

// discardLogger drops all output so test server logs do not pollute the test log.
func discardLogger() *slog.Logger {
	return slog.New(slog.DiscardHandler)
}

func listenerPort(t *testing.T, listener net.Listener) int {
	t.Helper()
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

// freePort returns a free TCP port, closing the probe listener so the server
// under test can bind it.
func freePort(t *testing.T) int {
	t.Helper()
	listener, err := net.Listen("tcp", ":0")
	if err != nil {
		t.Fatalf("reserve free port: %v", err)
	}
	defer func() { _ = listener.Close() }()
	return listenerPort(t, listener)
}

// occupyPort keeps a bound TCP port open until the test ends so the server
// under test cannot bind it.
func occupyPort(t *testing.T) int {
	t.Helper()
	listener, err := net.Listen("tcp", ":0")
	if err != nil {
		t.Fatalf("occupy port: %v", err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	return listenerPort(t, listener)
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

// runServer starts detube.Run in a goroutine and returns its error channel;
// the signal guard must be armed first.
func runServer(t *testing.T, cfg config.Config) <-chan error {
	t.Helper()
	errCh := make(chan error, 1)
	done := make(chan struct{})
	go func() {
		errCh <- detube.Run(cfg, discardLogger())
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
	return errCh
}

// terminateAndWait delivers SIGTERM until the server reports on errCh;
// deliveries repeat because early signals are absorbed by the signal guard only.
func terminateAndWait(t *testing.T, errCh <-chan error) error {
	t.Helper()
	deadline := time.Now().Add(signalTimeout)
	for {
		sendSIGTERM()
		select {
		case err := <-errCh:
			return err
		case <-time.After(signalInterval):
		}
		if time.Now().After(deadline) {
			t.Fatal("server did not shut down after SIGTERM")
		}
	}
}

func TestNewMuxRoutes(t *testing.T) {
	dataDir := t.TempDir()
	cfg := testConfig(dataDir)
	server := httptest.NewServer(detube.NewMux(cfg, nil, nil))
	defer server.Close()

	code, _, _ := get(t, server.URL+"/healthz")
	if code != http.StatusOK {
		t.Errorf("healthz = %d", code)
	}

	code, _, body := get(t, server.URL+"/")
	if code != http.StatusOK {
		t.Errorf("get / = %d", code)
	}
	if !strings.Contains(string(body), "No static website") {
		t.Errorf("placeholder missing: %s", body)
	}

	mediaDir := filepath.Join(dataDir, "media")
	if err := os.MkdirAll(mediaDir, 0o755); err != nil {
		t.Fatalf("mkdir media: %v", err)
	}
	if err := os.WriteFile(filepath.Join(mediaDir, "x.mp4"), []byte("video"), 0o644); err != nil {
		t.Fatalf("write media: %v", err)
	}
	code, header, _ := get(t, server.URL+"/media/x.mp4")
	if code != http.StatusOK {
		t.Errorf("get media = %d", code)
	}
	if got := header.Get("Content-Type"); got != "video/mp4" {
		t.Errorf("media content type = %q", got)
	}
}

func TestRunListenFailure(t *testing.T) {
	cfg := testConfig(t.TempDir())
	cfg.Web.Port = strconv.Itoa(occupyPort(t))

	err := detube.Run(cfg, discardLogger())
	if err == nil {
		t.Fatal("Run succeeded on an occupied port")
	}
	if !strings.Contains(err.Error(), "listen and serve") {
		t.Errorf("Run error = %q, want a listen failure", err.Error())
	}
}

func TestRunServesAndShutsDownGracefully(t *testing.T) {
	cfg := testConfig(t.TempDir())
	port := freePort(t)
	cfg.Web.Port = strconv.Itoa(port)

	armSignalGuard(t)
	errCh := runServer(t, cfg)

	base := "http://127.0.0.1:" + strconv.Itoa(port)
	if !waitForHealth(base + "/healthz") {
		t.Fatalf("server did not come up on %s", base)
	}
	code, _, body := get(t, base+"/")
	if code != http.StatusOK {
		t.Errorf("get / = %d, want %d", code, http.StatusOK)
	}
	if !strings.Contains(string(body), "No static website") {
		t.Errorf("placeholder page missing: %s", body)
	}

	if err := terminateAndWait(t, errCh); err != nil {
		t.Fatalf("Run returned an error on graceful shutdown: %v", err)
	}

	if listener, lerr := net.Listen("tcp", ":"+strconv.Itoa(port)); lerr != nil {
		t.Errorf("port %d still bound after shutdown: %v", port, lerr)
	} else {
		_ = listener.Close()
	}
}
