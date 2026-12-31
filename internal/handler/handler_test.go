package handler_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/exiguus/detube/internal/api"
	"github.com/exiguus/detube/internal/handler"
)

// newTestServer builds a mux with all handlers registered against the given
// site and media directories.
func newTestServer(t *testing.T, siteDir, mediaDir string) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	handler.Register(mux, nil, nil, nil)
	handler.RegisterStatic(mux, siteDir)
	handler.RegisterMedia(mux, mediaDir)
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	return server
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

func TestHealthAndStatus(t *testing.T) {
	t.Parallel()
	server := newTestServer(t, t.TempDir(), t.TempDir())

	code, _, body := get(t, server.URL+"/healthz")
	if code != http.StatusOK {
		t.Errorf("healthz status = %d", code)
	}
	if !strings.Contains(string(body), `"ok"`) {
		t.Errorf("healthz body = %s", body)
	}

	code, _, body = get(t, server.URL+"/api/v1/status")
	if code != http.StatusOK {
		t.Errorf("status code = %d", code)
	}
	var status api.StatusResponse
	if err := json.Unmarshal(body, &status); err != nil {
		t.Fatalf("decode status: %v", err)
	}
	if status.Status != "ok" || status.Service != "detube" || status.Version == "" {
		t.Errorf("status = %+v", status)
	}

	req, err := http.NewRequest(http.MethodPost, server.URL+"/api/v1/status", nil)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	resp, derr := http.DefaultClient.Do(req)
	if derr != nil {
		t.Fatalf("post status: %v", derr)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Errorf("post status = %d, want 405", resp.StatusCode)
	}
}

func TestStaticPlaceholder(t *testing.T) {
	t.Parallel()
	server := newTestServer(t, t.TempDir(), t.TempDir())
	code, _, body := get(t, server.URL+"/")
	if code != http.StatusOK {
		t.Errorf("status = %d", code)
	}
	if !strings.Contains(string(body), "No static website has been generated yet") {
		t.Errorf("placeholder missing: %s", body)
	}
}

func TestStaticServesSite(t *testing.T) {
	t.Parallel()
	siteDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(siteDir, "index.html"), []byte("<h1>archive</h1>"), 0o644); err != nil {
		t.Fatalf("write index: %v", err)
	}
	server := newTestServer(t, siteDir, t.TempDir())
	_, _, body := get(t, server.URL+"/")
	if !strings.Contains(string(body), "<h1>archive</h1>") {
		t.Errorf("index not served: %s", body)
	}
}

func TestMediaServing(t *testing.T) {
	t.Parallel()
	mediaDir := t.TempDir()
	content := []byte("0123456789abcdef")
	if err := os.WriteFile(filepath.Join(mediaDir, "x.mp4"), content, 0o644); err != nil {
		t.Fatalf("write media: %v", err)
	}
	if err := os.WriteFile(filepath.Join(mediaDir, "x.webp"), []byte("RIFF"), 0o644); err != nil {
		t.Fatalf("write thumb: %v", err)
	}
	server := newTestServer(t, t.TempDir(), mediaDir)

	// Full request with explicit content type.
	code, header, body := get(t, server.URL+"/media/x.mp4")
	if code != http.StatusOK {
		t.Errorf("media status = %d", code)
	}
	if got := header.Get("Content-Type"); got != "video/mp4" {
		t.Errorf("content type = %q, want video/mp4", got)
	}
	if string(body) != string(content) {
		t.Errorf("body = %q", body)
	}

	// Range request for video seeking.
	req, err := http.NewRequest(http.MethodGet, server.URL+"/media/x.mp4", nil)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	req.Header.Set("Range", "bytes=0-3")
	resp, derr := http.DefaultClient.Do(req)
	if derr != nil {
		t.Fatalf("range request: %v", derr)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusPartialContent {
		t.Errorf("range status = %d, want 206", resp.StatusCode)
	}
	rangeBody, rerr := io.ReadAll(resp.Body)
	if rerr != nil {
		t.Fatalf("read range body: %v", rerr)
	}
	if string(rangeBody) != "0123" {
		t.Errorf("range body = %q, want 0123", rangeBody)
	}

	// Thumbnail content type.
	_, thumbHeader, _ := get(t, server.URL+"/media/x.webp")
	if got := thumbHeader.Get("Content-Type"); got != "image/webp" {
		t.Errorf("thumb content type = %q, want image/webp", got)
	}

	// Missing file.
	code, _, _ = get(t, server.URL+"/media/missing.mp4")
	if code != http.StatusNotFound {
		t.Errorf("missing status = %d, want 404", code)
	}
}
