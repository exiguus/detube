package detube_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/exiguus/detube"
	"github.com/exiguus/detube/internal/config"
)

// testConfig builds a minimal config rooted at the given data directory.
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

// get fetches url and returns status code, headers and body.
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

func TestNewMuxRoutes(t *testing.T) {
	dataDir := t.TempDir()
	cfg := testConfig(dataDir)
	server := httptest.NewServer(detube.NewMux(cfg, nil, nil))
	defer server.Close()

	// Health endpoint.
	code, _, _ := get(t, server.URL+"/healthz")
	if code != http.StatusOK {
		t.Errorf("healthz = %d", code)
	}

	// Placeholder page while no site exists.
	code, _, body := get(t, server.URL+"/")
	if code != http.StatusOK {
		t.Errorf("get / = %d", code)
	}
	if !strings.Contains(string(body), "No static website") {
		t.Errorf("placeholder missing: %s", body)
	}

	// Media endpoint serves files from the data directory.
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
