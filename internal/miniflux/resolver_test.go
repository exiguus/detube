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
	"testing"

	"github.com/exiguus/detube/internal/miniflux"
)

func TestImportWithResolverConvertsOnlyVerifiedPlaylists(t *testing.T) {
	t.Parallel()
	feeds := []miniflux.Feed{
		testFeed("", "https://www.youtube.com/feeds/videos.xml?playlist_id=PLone"),
		testFeed("", "https://www.youtube.com/feeds/videos.xml?playlist_id=PLmixed"),
		testFeed("", "https://www.youtube.com/feeds/videos.xml?channel_id=UCdirect"),
	}
	server := newResolverFeedsServer(t, feeds)
	client := miniflux.NewClient(server.URL, "test-key")
	var resolvedURLs []string
	resolver := func(_ context.Context, playlistURL string) (string, bool, error) {
		resolvedURLs = append(resolvedURLs, playlistURL)
		if strings.Contains(playlistURL, "PLone") {
			return "UCone", true, nil
		}
		return "", false, nil
	}
	urlFile := filepath.Join(t.TempDir(), "urls.txt")
	result, err := miniflux.ImportWithResolver(context.Background(), client, urlFile, 10, resolver)
	if err != nil {
		t.Fatalf("import with resolver: %v", err)
	}
	if result.Added != 3 || result.Resolved != 1 || result.Unresolved != 1 || result.Skipped != 0 {
		t.Fatalf("result = %+v", result)
	}
	if len(resolvedURLs) != 2 {
		t.Fatalf("resolver calls = %q", resolvedURLs)
	}
	content := string(readMinifluxFile(t, urlFile))
	for _, want := range []string{
		"https://www.youtube.com/channel/UCone\n",
		"https://www.youtube.com/playlist?list=PLmixed\n",
		"https://www.youtube.com/channel/UCdirect\n",
	} {
		if !strings.Contains(content, want) {
			t.Errorf("content missing %q: %s", want, content)
		}
	}
	if strings.Contains(content, "playlist?list=PLone") {
		t.Errorf("resolved playlist remained in content: %s", content)
	}

	second, err := miniflux.ImportWithResolver(context.Background(), client, urlFile, 10, resolver)
	if err != nil {
		t.Fatalf("repeat import: %v", err)
	}
	if second.Added != 0 || second.Deferred != 0 {
		t.Errorf("repeat result = %+v", second)
	}
	if repeatContent := string(readMinifluxFile(t, urlFile)); repeatContent != content {
		t.Errorf("no-op import rewrote file:\n%s\nwant:\n%s", repeatContent, content)
	}
}

func TestImportWithResolverRejectsInvalidChannelID(t *testing.T) {
	t.Parallel()
	for _, channelID := range []string{"@handle", "PL123", "UCbad/id", "UC"} {
		t.Run(channelID, func(t *testing.T) {
			t.Parallel()
			server := newResolverFeedsServer(t, []miniflux.Feed{
				testFeed("", "https://www.youtube.com/feeds/videos.xml?playlist_id=PLone"),
			})
			client := miniflux.NewClient(server.URL, "test-key")
			resolver := func(_ context.Context, _ string) (string, bool, error) {
				return channelID, true, nil
			}
			urlFile := filepath.Join(t.TempDir(), "urls.txt")
			result, err := miniflux.ImportWithResolver(context.Background(), client, urlFile, 10, resolver)
			if err != nil {
				t.Fatalf("import invalid channel ID: %v", err)
			}
			if result.Added != 1 || result.Resolved != 0 || result.Unresolved != 1 {
				t.Fatalf("result = %+v", result)
			}
			content := string(readMinifluxFile(t, urlFile))
			if content != "https://www.youtube.com/playlist?list=PLone\n" {
				t.Errorf("content = %q", content)
			}
		})
	}
}

func TestImportWithResolverFailureIsBestEffort(t *testing.T) {
	t.Parallel()
	server := newResolverFeedsServer(t, []miniflux.Feed{
		testFeed("", "https://www.youtube.com/feeds/videos.xml?playlist_id=PLone"),
	})
	client := miniflux.NewClient(server.URL, "test-key")
	resolver := func(_ context.Context, _ string) (string, bool, error) {
		return "", false, errors.New("metadata unavailable")
	}
	urlFile := filepath.Join(t.TempDir(), "urls.txt")
	result, err := miniflux.ImportWithResolver(context.Background(), client, urlFile, 10, resolver)
	if err != nil {
		t.Fatalf("best-effort import failed: %v", err)
	}
	if result.Added != 1 || result.Unresolved != 1 {
		t.Fatalf("result = %+v", result)
	}
}

func TestImportWithResolverCancellation(t *testing.T) {
	t.Parallel()
	server := newResolverFeedsServer(t, []miniflux.Feed{
		testFeed("", "https://www.youtube.com/feeds/videos.xml?playlist_id=PLone"),
	})
	client := miniflux.NewClient(server.URL, "test-key")
	ctx, cancel := context.WithCancel(context.Background())
	resolver := func(_ context.Context, _ string) (string, bool, error) {
		cancel()
		return "", false, context.Canceled
	}
	urlFile := filepath.Join(t.TempDir(), "urls.txt")
	_, err := miniflux.ImportWithResolver(ctx, client, urlFile, 10, resolver)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation error = %v", err)
	}
	if _, statErr := os.Stat(urlFile); !errors.Is(statErr, os.ErrNotExist) {
		t.Errorf("canceled import created URL file: %v", statErr)
	}
}

func newResolverFeedsServer(t *testing.T, feeds []miniflux.Feed) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		writer.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(writer).Encode(feeds); err != nil {
			t.Errorf("encode feeds: %v", err)
		}
	}))
	t.Cleanup(server.Close)
	return server
}
