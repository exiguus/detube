package handler_test

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/exiguus/detube/internal/api"
	"github.com/exiguus/detube/internal/handler"
	"github.com/exiguus/detube/internal/ratelimit"
)

const (
	// slowTestRPS refills one token per 1000s, so an exhausted limiter stays
	// exhausted during a test.
	slowTestRPS = 0.001
	singleBurst = 1
)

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

	code, _, body = get(t, server.URL+"/health")
	if code != http.StatusOK {
		t.Errorf("health status = %d", code)
	}
	if !strings.Contains(string(body), `"ok"`) {
		t.Errorf("health body = %s", body)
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

	_, thumbHeader, _ := get(t, server.URL+"/media/x.webp")
	if got := thumbHeader.Get("Content-Type"); got != "image/webp" {
		t.Errorf("thumb content type = %q, want image/webp", got)
	}

	code, _, _ = get(t, server.URL+"/media/missing.mp4")
	if code != http.StatusNotFound {
		t.Errorf("missing status = %d, want 404", code)
	}
}

func serveStatus(mux *http.ServeMux, remoteAddr, xff string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, "/api/v1/status", nil)
	req.RemoteAddr = remoteAddr
	if xff != "" {
		req.Header.Set("X-Forwarded-For", xff)
	}
	recorder := httptest.NewRecorder()
	mux.ServeHTTP(recorder, req)
	return recorder
}

func TestStatusMethods(t *testing.T) {
	t.Parallel()
	mux := http.NewServeMux()
	handler.Register(mux, nil, nil, nil)
	for _, method := range []string{http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete} {
		req := httptest.NewRequest(method, "/api/v1/status", nil)
		recorder := httptest.NewRecorder()
		mux.ServeHTTP(recorder, req)
		if recorder.Code != http.StatusMethodNotAllowed {
			t.Errorf("%s status = %d, want 405", method, recorder.Code)
		}
		if !strings.Contains(recorder.Body.String(), "method not allowed") {
			t.Errorf("%s body = %s, want method not allowed error", method, recorder.Body.String())
		}
	}
	req := httptest.NewRequest(http.MethodGet, "/api/v1/status", nil)
	recorder := httptest.NewRecorder()
	mux.ServeHTTP(recorder, req)
	if recorder.Code != http.StatusOK {
		t.Errorf("GET status = %d, want 200", recorder.Code)
	}
}

func TestStatusRateLimit(t *testing.T) {
	t.Parallel()
	limiter := ratelimit.NewManager(slowTestRPS, singleBurst)
	mux := http.NewServeMux()
	handler.Register(mux, limiter, nil, nil)

	if rec := serveStatus(mux, "192.0.2.1:1111", ""); rec.Code != http.StatusOK {
		t.Errorf("first request status = %d, want 200", rec.Code)
	}
	limited := serveStatus(mux, "192.0.2.1:2222", "")
	if limited.Code != http.StatusTooManyRequests {
		t.Errorf("limited request status = %d, want 429", limited.Code)
	}
	if got := limited.Header().Get("Retry-After"); got != "1" {
		t.Errorf("Retry-After = %q, want 1", got)
	}
	if !strings.Contains(limited.Body.String(), "rate limit exceeded") {
		t.Errorf("limited body = %s, want rate limit error", limited.Body.String())
	}
	if rec := serveStatus(mux, "192.0.2.2:1111", ""); rec.Code != http.StatusOK {
		t.Errorf("other client status = %d, want 200", rec.Code)
	}
}

func TestStatusRateLimitProxyHeaders(t *testing.T) {
	t.Parallel()
	_, trustedNet, err := net.ParseCIDR("10.0.0.0/8")
	if err != nil {
		t.Fatalf("parse cidr: %v", err)
	}
	trusted := []*net.IPNet{trustedNet}

	spoofMux := http.NewServeMux()
	handler.Register(spoofMux, ratelimit.NewManager(slowTestRPS, singleBurst), trusted, nil)
	if rec := serveStatus(spoofMux, "192.0.2.1:1111", "198.51.100.1"); rec.Code != http.StatusOK {
		t.Errorf("first spoofed request status = %d, want 200", rec.Code)
	}
	if rec := serveStatus(spoofMux, "192.0.2.1:2222", "198.51.100.2"); rec.Code != http.StatusTooManyRequests {
		t.Errorf("second spoofed request status = %d, want 429", rec.Code)
	}

	proxyMux := http.NewServeMux()
	handler.Register(proxyMux, ratelimit.NewManager(slowTestRPS, singleBurst), trusted, nil)
	if rec := serveStatus(proxyMux, "10.0.0.1:1111", "203.0.113.5"); rec.Code != http.StatusOK {
		t.Errorf("first client status = %d, want 200", rec.Code)
	}
	if rec := serveStatus(proxyMux, "10.0.0.1:1111", "203.0.113.6"); rec.Code != http.StatusOK {
		t.Errorf("second client status = %d, want 200", rec.Code)
	}
	if rec := serveStatus(proxyMux, "10.0.0.1:1111", "203.0.113.5"); rec.Code != http.StatusTooManyRequests {
		t.Errorf("repeat client status = %d, want 429", rec.Code)
	}
}

func TestContentTypeFor(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		path string
		want string
	}{
		{name: "mp4", path: "/media/channels/abc/video.mp4", want: "video/mp4"},
		{name: "m4v", path: "/media/video.m4v", want: "video/mp4"},
		{name: "mp4 uppercase extension", path: "/media/video.MP4", want: "video/mp4"},
		{name: "webm", path: "/media/video.webm", want: "video/webm"},
		{name: "mkv", path: "/media/video.mkv", want: "video/x-matroska"},
		{name: "mov", path: "/media/video.mov", want: "video/quicktime"},
		{name: "mp3", path: "/media/audio.mp3", want: "audio/mpeg"},
		{name: "m4a", path: "/media/audio.m4a", want: "audio/mp4"},
		{name: "opus", path: "/media/audio.opus", want: "audio/opus"},
		{name: "ogg", path: "/media/audio.ogg", want: "audio/ogg"},
		{name: "oga", path: "/media/audio.oga", want: "audio/ogg"},
		{name: "wav", path: "/media/audio.wav", want: "audio/wav"},
		{name: "flac", path: "/media/audio.flac", want: "audio/flac"},
		{name: "jpg", path: "/media/thumb.jpg", want: "image/jpeg"},
		{name: "jpeg", path: "/media/thumb.jpeg", want: "image/jpeg"},
		{name: "png", path: "/media/thumb.png", want: "image/png"},
		{name: "webp", path: "/media/thumb.webp", want: "image/webp"},
		{name: "gif", path: "/media/thumb.gif", want: "image/gif"},
		{name: "avif", path: "/media/thumb.avif", want: "image/avif"},
		{name: "vtt", path: "/media/subs.vtt", want: "text/vtt"},
		{name: "json", path: "/media/info.json", want: "application/json"},
		{name: "txt", path: "/media/desc.txt", want: "text/plain; charset=utf-8"},
		{name: "srt", path: "/media/subs.srt", want: "text/plain; charset=utf-8"},
		{name: "description", path: "/media/desc.description", want: "text/plain; charset=utf-8"},
		{name: "unknown extension uses detection fallback", path: "/media/file.bin", want: ""},
		{name: "missing extension uses detection fallback", path: "/media/noext", want: ""},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			if got := handler.ContentTypeFor(test.path); got != test.want {
				t.Errorf("ContentTypeFor(%q) = %q, want %q", test.path, got, test.want)
			}
		})
	}
}

func TestRequestLoggingLevels(t *testing.T) {
	t.Parallel()
	var buf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&buf, &slog.HandlerOptions{
		AddSource:   false,
		Level:       slog.LevelDebug,
		ReplaceAttr: nil,
	}))
	mux := http.NewServeMux()
	handler.Register(mux, nil, nil, logger)

	for _, path := range []string{"/healthz", "/health"} {
		buf.Reset()
		req := httptest.NewRequest(http.MethodGet, path, nil)
		recorder := httptest.NewRecorder()
		mux.ServeHTTP(recorder, req)
		if recorder.Code != http.StatusOK {
			t.Errorf("%s status = %d, want 200", path, recorder.Code)
		}
		logs := buf.String()
		if !strings.Contains(logs, `"level":"DEBUG"`) {
			t.Errorf("%s log = %s, want a debug record", path, logs)
		}
		if strings.Contains(logs, `"level":"INFO"`) {
			t.Errorf("%s log = %s, want no info record", path, logs)
		}
		if !strings.Contains(logs, `"path":"`+path+`"`) {
			t.Errorf("%s log = %s, want the request path attribute", path, logs)
		}
	}

	buf.Reset()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/status", nil)
	recorder := httptest.NewRecorder()
	mux.ServeHTTP(recorder, req)
	if recorder.Code != http.StatusOK {
		t.Errorf("status code = %d, want 200", recorder.Code)
	}
	if logs := buf.String(); !strings.Contains(logs, `"level":"INFO"`) {
		t.Errorf("status log = %s, want an info record", logs)
	}
}
