package miniflux_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/exiguus/detube/internal/miniflux"
)

func TestClientFeedsUsesTokenHeader(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodGet || request.URL.Path != "/v1/feeds" {
			t.Errorf("request = %s %s, want GET /v1/feeds", request.Method, request.URL.Path)
		}
		if request.Header.Get("X-Auth-Token") != "test-key" {
			t.Error("Miniflux API token header missing or incorrect")
		}
		if request.Header.Get("Accept") != "application/json" {
			t.Error("JSON Accept header missing")
		}
		writer.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(writer).Encode([]miniflux.Feed{
			testFeed("https://www.youtube.com/@fake", "https://example.com/feed"),
		}); err != nil {
			t.Errorf("encode response: %v", err)
		}
	}))
	defer server.Close()
	client := miniflux.NewClient(server.URL+"/", "test-key")
	feeds, err := client.Feeds(context.Background())
	if err != nil {
		t.Fatalf("fetch feeds: %v", err)
	}
	if len(feeds) != 1 || feeds[0].SiteURL != "https://www.youtube.com/@fake" {
		t.Fatalf("feeds = %+v", feeds)
	}
}

func TestClientFeedsRejectsHTTPErrorWithoutLeakingToken(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		http.Error(writer, "unauthorized", http.StatusUnauthorized)
	}))
	defer server.Close()
	client := miniflux.NewClient(server.URL, "secret-test-key")
	_, err := client.Feeds(context.Background())
	if err == nil {
		t.Fatal("HTTP error accepted")
	}
	if strings.Contains(err.Error(), "secret-test-key") {
		t.Error("API token appeared in the error")
	}
}

func TestClientFeedsStripsRequestURLFromErrors(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {}))
	baseURL := server.URL
	server.Close()
	client := miniflux.NewClient(baseURL, "test-key")
	_, err := client.Feeds(context.Background())
	if err == nil {
		t.Fatal("connection error accepted")
	}
	address := strings.TrimPrefix(baseURL, "http://")
	for _, forbidden := range []string{baseURL, address} {
		if strings.Contains(err.Error(), forbidden) {
			t.Errorf("request address %q appeared in error: %v", forbidden, err)
		}
	}
}

func TestClientFeedsRetainsCauseWithoutNetworkDetails(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {}))
	defer server.Close()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	client := miniflux.NewClient(server.URL, "test-key")
	_, err := client.Feeds(ctx)
	if err == nil {
		t.Fatal("canceled request accepted")
	}
	if !errors.Is(err, context.Canceled) {
		t.Errorf("original cause was not preserved: %v", err)
	}
	if strings.Contains(err.Error(), server.URL) {
		t.Errorf("request URL appeared in error: %v", err)
	}
}

func TestClientFeedsDoesNotFollowRedirects(t *testing.T) {
	t.Parallel()
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		requests++
		if request.URL.Path == "/v1/feeds" {
			writer.Header().Set("Location", "/redirected")
			writer.WriteHeader(http.StatusFound)
			return
		}
		writer.WriteHeader(http.StatusOK)
	}))
	defer server.Close()
	client := miniflux.NewClient(server.URL, "test-key")
	if _, err := client.Feeds(context.Background()); err == nil {
		t.Fatal("redirect response accepted")
	}
	if requests != 1 {
		t.Errorf("requests = %d, want 1 (redirect must not be followed)", requests)
	}
}

func TestExtractYouTubeURLs(t *testing.T) {
	t.Parallel()
	feeds := []miniflux.Feed{
		testFeed("https://www.youtube.com/@alice?feature=shared#about", "https://example.com/feed"),
		testFeed("https://example.com/", "https://www.youtube.com/feeds/videos.xml//?channel_id=UC123"),
		testFeed("", "https://www.youtube.com/feeds/videos.xml/?user=bob"),
		testFeed("", "https://www.youtube.com/feeds/videos.xml?playlist_id=PL123"),
		testFeed("https://youtu.be/abc123", ""),
		testFeed("https://www.youtube.com/watch?v=abc&feature=shared", ""),
		testFeed("https://example.com/", "https://example.com/feed"),
		testFeed("", "https://www.youtube.com/feeds/videos.xml?format=json"),
		testFeed("https://www.youtube.com/", ""),
		testFeed("", "https://www.youtube.com/feeds/videos.xml?channel_id=bad%2Fid"),
		testFeed("not a url", "https://www.youtube.com/@fallback"),
	}
	want := []string{
		"https://www.youtube.com/@alice",
		"https://www.youtube.com/channel/UC123",
		"https://www.youtube.com/user/bob",
		"https://www.youtube.com/playlist?list=PL123",
		"https://youtu.be/abc123",
		"https://www.youtube.com/watch?v=abc&feature=shared",
		"https://www.youtube.com/@fallback",
	}
	if got := miniflux.ExtractYouTubeURLs(feeds); !slices.Equal(got, want) {
		t.Errorf("extracted URLs = %q, want %q", got, want)
	}
}

func TestImportCapAndRepeat(t *testing.T) {
	t.Parallel()
	feeds := make([]miniflux.Feed, 0, 14)
	for index := range 12 {
		feeds = append(feeds, testFeed(fmt.Sprintf("https://www.youtube.com/@channel%02d", index), ""))
	}
	feeds = append(feeds,
		testFeed("https://www.youtube.com/@channel00/videos", ""),
		testFeed("https://example.com/", "https://example.com/feed"),
	)
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.Header.Get("X-Auth-Token") != "test-key" {
			t.Error("Miniflux API token header missing or incorrect")
		}
		writer.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(writer).Encode(feeds); err != nil {
			t.Errorf("encode response: %v", err)
		}
	}))
	defer server.Close()
	urlFile := filepath.Join(t.TempDir(), "nested", "urls.txt")
	client := miniflux.NewClient(server.URL, "test-key")
	first, err := miniflux.Import(context.Background(), client, urlFile, miniflux.MaxImportURLs)
	if err != nil {
		t.Fatalf("first import: %v", err)
	}
	if first.Added != 10 || first.Deferred != 2 || first.Skipped != 1 {
		t.Fatalf("first result = %+v, want added=10 deferred=2 skipped=1", first)
	}
	firstContent := readMinifluxFile(t, urlFile)
	if strings.Count(string(firstContent), "https://www.youtube.com/@channel") != 10 {
		t.Errorf("first import content = %s", firstContent)
	}
	second, err := miniflux.Import(context.Background(), client, urlFile, miniflux.MaxImportURLs)
	if err != nil {
		t.Fatalf("second import: %v", err)
	}
	if second.Added != 2 || second.Deferred != 0 || second.Skipped != 1 {
		t.Fatalf("second result = %+v, want added=2 deferred=0 skipped=1", second)
	}
	secondContent := readMinifluxFile(t, urlFile)
	if strings.Count(string(secondContent), "https://www.youtube.com/@channel") != 12 {
		t.Errorf("second import content = %s", secondContent)
	}
	third, err := miniflux.Import(context.Background(), client, urlFile, miniflux.MaxImportURLs)
	if err != nil {
		t.Fatalf("third import: %v", err)
	}
	if third.Added != 0 || third.Deferred != 0 {
		t.Fatalf("third result = %+v, want no additions", third)
	}
	if thirdContent := readMinifluxFile(t, urlFile); !slices.Equal(thirdContent, secondContent) {
		t.Error("a no-op import rewrote the URL file")
	}
}

func TestImportRejectsInvalidLimitBeforeRequest(t *testing.T) {
	t.Parallel()
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {
		requests++
	}))
	defer server.Close()
	client := miniflux.NewClient(server.URL, "test-key")
	if _, err := miniflux.Import(context.Background(), client, filepath.Join(t.TempDir(), "urls.txt"), 0); err == nil {
		t.Fatal("zero import limit accepted")
	}
	if requests != 0 {
		t.Errorf("requests = %d, want 0", requests)
	}
}

func testFeed(siteURL, feedURL string) miniflux.Feed {
	return miniflux.Feed{FeedURL: feedURL, SiteURL: siteURL}
}

func readMinifluxFile(t *testing.T, path string) []byte {
	t.Helper()
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read URL file: %v", err)
	}
	return content
}
