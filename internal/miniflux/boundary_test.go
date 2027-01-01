package miniflux_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/exiguus/detube/internal/miniflux"
)

const (
	maxFeedsResponseBytes = 4 * 1024 * 1024
	oversizedFeedsBytes   = maxFeedsResponseBytes + 1
	// farOversizedFeedsBytes is twice the cap; the client must stop reading
	// at the cap instead of consuming the whole body.
	farOversizedFeedsBytes = 2 * maxFeedsResponseBytes
	truncatedContentLength = "1024"
	boundaryAPIKey         = "boundary-test-key"
)

func TestClientFeedsResponseCapBoundary(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		size    int
		wantErr bool
	}{
		{name: "exactly at cap accepted", size: maxFeedsResponseBytes, wantErr: false},
		{name: "one byte over cap rejected", size: oversizedFeedsBytes, wantErr: true},
		{name: "far over cap rejected", size: farOversizedFeedsBytes, wantErr: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			runFeedsCapCase(t, test.size, test.wantErr)
		})
	}
}

func TestClientFeedsMalformedResponses(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name      string
		body      string
		wantErr   bool
		wantFeeds int
	}{
		{name: "empty body", body: "", wantErr: true, wantFeeds: 0},
		{name: "plain text", body: "this is not json", wantErr: true, wantFeeds: 0},
		{name: "truncated array", body: `[{"feed_url":"https://example.com/"`, wantErr: true, wantFeeds: 0},
		{name: "object instead of array", body: `{"feed_url":"https://example.com/"}`, wantErr: true, wantFeeds: 0},
		{name: "wrong field types", body: `[{"feed_url":42,"site_url":true}]`, wantErr: true, wantFeeds: 0},
		{name: "html error page", body: "<html><body>502 Bad Gateway</body></html>", wantErr: true, wantFeeds: 0},
		{name: "null accepted as empty", body: "null", wantErr: false, wantFeeds: 0},
		{name: "empty array accepted", body: "[]", wantErr: false, wantFeeds: 0},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			runMalformedFeedsCase(t, test.body, test.wantErr, test.wantFeeds)
		})
	}
}

func TestClientFeedsTruncatedBody(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		writer.Header().Set("Content-Type", "application/json")
		writer.Header().Set("Content-Length", truncatedContentLength)
		if _, err := writer.Write([]byte(`[{"feed_url":"https://example.com/"}]`)); err != nil {
			t.Errorf("write partial body: %v", err)
		}
	}))
	defer server.Close()
	client := miniflux.NewClient(server.URL, boundaryAPIKey)
	feeds, err := client.Feeds(context.Background())
	if err == nil {
		t.Fatal("truncated body accepted")
	}
	if !strings.Contains(err.Error(), "read miniflux feeds response") {
		t.Errorf("error = %v, want read failure", err)
	}
	if feeds != nil {
		t.Errorf("feeds = %d entries, want nil on read failure", len(feeds))
	}
}

func TestClientFeedsInvalidBaseURL(t *testing.T) {
	t.Parallel()
	client := miniflux.NewClient("http://example.com\x7f", boundaryAPIKey)
	feeds, err := client.Feeds(context.Background())
	if err == nil {
		t.Fatal("invalid base URL accepted")
	}
	if !strings.Contains(err.Error(), "build miniflux feeds request") {
		t.Errorf("error = %v, want request build failure", err)
	}
	if strings.Contains(err.Error(), "example.com") {
		t.Errorf("base URL appeared in error: %v", err)
	}
	if feeds != nil {
		t.Errorf("feeds = %d entries, want nil", len(feeds))
	}
}

func TestImportNilClient(t *testing.T) {
	t.Parallel()
	urlFile := filepath.Join(t.TempDir(), "urls.txt")
	result, err := miniflux.Import(context.Background(), nil, urlFile, miniflux.MaxImportURLs)
	if err == nil {
		t.Fatal("nil client accepted")
	}
	if !strings.Contains(err.Error(), "client is nil") {
		t.Errorf("error = %v, want nil client message", err)
	}
	want := miniflux.ImportResult{Added: 0, Deferred: 0, Skipped: 0, Resolved: 0, Unresolved: 0}
	if result != want {
		t.Errorf("result = %+v, want zero result", result)
	}
	if _, statErr := os.Stat(urlFile); !errors.Is(statErr, os.ErrNotExist) {
		t.Errorf("URL file created for a nil client: %v", statErr)
	}
}

func TestImportFeedsErrorPropagates(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		http.Error(writer, "broken instance", http.StatusInternalServerError)
	}))
	defer server.Close()
	urlFile := filepath.Join(t.TempDir(), "urls.txt")
	client := miniflux.NewClient(server.URL, boundaryAPIKey)
	result, err := miniflux.Import(context.Background(), client, urlFile, miniflux.MaxImportURLs)
	if err == nil {
		t.Fatal("import with failing feeds request accepted")
	}
	if !strings.Contains(err.Error(), "fetch miniflux feeds") {
		t.Errorf("error = %v, want feeds failure", err)
	}
	if strings.Contains(err.Error(), boundaryAPIKey) {
		t.Error("API token appeared in the import error")
	}
	want := miniflux.ImportResult{Added: 0, Deferred: 0, Skipped: 0, Resolved: 0, Unresolved: 0}
	if result != want {
		t.Errorf("result = %+v, want zero result", result)
	}
	if _, statErr := os.Stat(urlFile); !errors.Is(statErr, os.ErrNotExist) {
		t.Errorf("URL file created despite the feeds failure: %v", statErr)
	}
}

func TestImportAppendFailure(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		writer.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(writer).Encode([]miniflux.Feed{
			{FeedURL: "", SiteURL: "https://www.youtube.com/@boundary"},
		}); err != nil {
			t.Errorf("encode response: %v", err)
		}
	}))
	defer server.Close()
	urlFile := t.TempDir()
	client := miniflux.NewClient(server.URL, boundaryAPIKey)
	result, err := miniflux.Import(context.Background(), client, urlFile, miniflux.MaxImportURLs)
	if err == nil {
		t.Fatal("import onto a directory accepted")
	}
	if !strings.Contains(err.Error(), "append imported urls") {
		t.Errorf("error = %v, want append failure", err)
	}
	if result.Added != 0 {
		t.Errorf("added = %d, want 0 on append failure", result.Added)
	}
}

func TestImportEmptyFeedsNoop(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		writer.Header().Set("Content-Type", "application/json")
		if _, err := writer.Write([]byte("[]")); err != nil {
			t.Errorf("write body: %v", err)
		}
	}))
	defer server.Close()
	urlFile := filepath.Join(t.TempDir(), "urls.txt")
	client := miniflux.NewClient(server.URL, boundaryAPIKey)
	result, err := miniflux.Import(context.Background(), client, urlFile, miniflux.MaxImportURLs)
	if err != nil {
		t.Fatalf("import with empty feeds: %v", err)
	}
	want := miniflux.ImportResult{Added: 0, Deferred: 0, Skipped: 0, Resolved: 0, Unresolved: 0}
	if result != want {
		t.Errorf("result = %+v, want zero result", result)
	}
	if _, statErr := os.Stat(urlFile); !errors.Is(statErr, os.ErrNotExist) {
		t.Errorf("URL file created by a no-op import: %v", statErr)
	}
}

func TestImportRejectsNegativeLimit(t *testing.T) {
	t.Parallel()
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
	}))
	defer server.Close()
	client := miniflux.NewClient(server.URL, boundaryAPIKey)
	urlFile := filepath.Join(t.TempDir(), "urls.txt")
	if _, err := miniflux.Import(context.Background(), client, urlFile, -1); err == nil {
		t.Fatal("negative import limit accepted")
	}
	if got := requests.Load(); got != 0 {
		t.Errorf("requests = %d, want 0", got)
	}
}

func runFeedsCapCase(t *testing.T, size int, wantErr bool) {
	t.Helper()
	body := paddedFeedsBody(t, size)
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		writer.Header().Set("Content-Type", "application/json")
		// The client stops reading at the cap, so writing an oversized body
		// may fail with a broken pipe; that is expected here.
		_, _ = writer.Write(body)
	}))
	defer server.Close()
	client := miniflux.NewClient(server.URL, boundaryAPIKey)
	feeds, err := client.Feeds(context.Background())
	if wantErr {
		assertFeedsCapError(t, size, feeds, err)
		return
	}
	if err != nil {
		t.Fatalf("body of exactly %d bytes rejected: %v", size, err)
	}
	if len(feeds) != 1 {
		t.Fatalf("feeds = %d entries, want 1", len(feeds))
	}
	if !strings.HasPrefix(feeds[0].FeedURL, "https://example.com/") {
		t.Error("padded feed URL lost its prefix")
	}
}

func assertFeedsCapError(t *testing.T, size int, feeds []miniflux.Feed, err error) {
	t.Helper()
	if err == nil {
		t.Fatalf("body of %d bytes accepted, want cap error", size)
	}
	if !strings.Contains(err.Error(), "exceeds") {
		t.Errorf("error = %v, want response cap message", err)
	}
	if strings.Contains(err.Error(), boundaryAPIKey) {
		t.Error("API token appeared in the cap error")
	}
	if feeds != nil {
		t.Errorf("feeds = %d entries, want nil on cap error", len(feeds))
	}
}

func runMalformedFeedsCase(t *testing.T, body string, wantErr bool, wantFeeds int) {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		writer.Header().Set("Content-Type", "application/json")
		if _, err := writer.Write([]byte(body)); err != nil {
			t.Errorf("write body: %v", err)
		}
	}))
	defer server.Close()
	client := miniflux.NewClient(server.URL, boundaryAPIKey)
	feeds, err := client.Feeds(context.Background())
	if wantErr {
		assertFeedsDecodeError(t, body, err)
		return
	}
	if err != nil {
		t.Fatalf("body %q rejected: %v", body, err)
	}
	if len(feeds) != wantFeeds {
		t.Errorf("feeds = %d entries, want %d", len(feeds), wantFeeds)
	}
}

func assertFeedsDecodeError(t *testing.T, body string, err error) {
	t.Helper()
	if err == nil {
		t.Fatalf("malformed body %q accepted", body)
	}
	if !strings.Contains(err.Error(), "decode miniflux feeds response") {
		t.Errorf("error = %v, want decode failure", err)
	}
}

// paddedFeedsBody returns a JSON feeds array of exactly size bytes, with the
// padding inside feed_url.
func paddedFeedsBody(t *testing.T, size int) []byte {
	t.Helper()
	prefix := `[{"feed_url":"https://example.com/`
	suffix := `"}]`
	padding := size - len(prefix) - len(suffix)
	if padding < 0 {
		t.Fatalf("size %d too small for a padded feeds body", size)
	}
	return []byte(prefix + strings.Repeat("a", padding) + suffix)
}
