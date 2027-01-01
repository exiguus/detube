package cli_test

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/exiguus/detube/internal/cli"
	"github.com/exiguus/detube/internal/config"
	"github.com/exiguus/detube/internal/storage"
)

func TestImportCommandResolvesPlaylistWithFakeYtdlp(t *testing.T) {
	dataDir := setupEnv(t, "# existing\n")
	bin := os.Getenv("DETUBE_YTDLP")
	script := `#!/bin/sh
echo "$@" > ytdlp-args.txt
cat <<'JSON'
{"playlist_count":1,"channel_id":"UCfake","entries":[{"channel_id":"UCfake"}]}
JSON
`
	if err := writeSynced(bin, script); err != nil {
		t.Fatalf("write fake yt-dlp: %v", err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		writeImportFeedResponse(writer, "PLone")
	}))
	defer server.Close()
	t.Setenv("MINIFLUX_URL", server.URL)
	t.Setenv("MINIFLUX_API_KEY", "test-key")

	code, output, _ := captureOutput(t, func() int { return cli.Main([]string{"import"}) })
	if code != 0 {
		t.Fatalf("import exit code = %d, output:\n%s", code, output)
	}
	content, err := os.ReadFile(filepath.Join(dataDir, "urls.txt"))
	if err != nil {
		t.Fatalf("read URLs: %v", err)
	}
	if !strings.Contains(string(content), "https://www.youtube.com/channel/UCfake\n") ||
		strings.Contains(string(content), "playlist?list=PLone") {
		t.Errorf("URL file = %s", content)
	}
	for _, path := range []string{
		filepath.Join(dataDir, "archive.txt"),
		filepath.Join(dataDir, "media"),
	} {
		if _, statErr := os.Stat(path); !os.IsNotExist(statErr) {
			t.Errorf("import created %s", path)
		}
	}
	if _, statErr := os.Stat(filepath.Join(dataDir, "yt-dlp.conf")); statErr != nil {
		t.Errorf("default config missing: %v", statErr)
	}
	args, err := os.ReadFile(filepath.Join(dataDir, "ytdlp-args.txt"))
	if err != nil {
		t.Fatalf("read yt-dlp args: %v", err)
	}
	for _, want := range []string{"--simulate", "--no-download-archive", "--flat-playlist", "--dump-single-json"} {
		if !strings.Contains(string(args), want) {
			t.Errorf("args missing %q: %s", want, args)
		}
	}
	for _, want := range []string{"resolved=1", "unresolved=0", "added=1"} {
		if !strings.Contains(output, want) {
			t.Errorf("output missing %q:\n%s", want, output)
		}
	}
}

func TestImportCommandResolutionFailureKeepsPlaylist(t *testing.T) {
	dataDir := setupEnv(t, "")
	bin := os.Getenv("DETUBE_YTDLP")
	if err := writeSynced(bin, "#!/bin/sh\necho 'metadata failed' >&2\nexit 1\n"); err != nil {
		t.Fatalf("write fake yt-dlp: %v", err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		writeImportFeedResponse(writer, "PLfail")
	}))
	defer server.Close()
	t.Setenv("MINIFLUX_URL", server.URL)
	t.Setenv("MINIFLUX_API_KEY", "test-key")

	code, output, _ := captureOutput(t, func() int { return cli.Main([]string{"import"}) })
	if code != 0 {
		t.Fatalf("import exit code = %d, output:\n%s", code, output)
	}
	content, err := os.ReadFile(filepath.Join(dataDir, "urls.txt"))
	if err != nil {
		t.Fatalf("read URLs: %v", err)
	}
	if string(content) != "https://www.youtube.com/playlist?list=PLfail\n" {
		t.Errorf("URL file = %q", content)
	}
	for _, want := range []string{"playlist owner resolution failed", "unresolved=1", "resolved=0"} {
		if !strings.Contains(output, want) {
			t.Errorf("output missing %q:\n%s", want, output)
		}
	}
	if _, statErr := os.Stat(filepath.Join(dataDir, "archive.txt")); !os.IsNotExist(statErr) {
		t.Errorf("failed resolution created archive.txt: %v", statErr)
	}
}

func TestImportCommandLookupBudgetAndCache(t *testing.T) {
	dataDir := setupEnv(t, "")
	bin := os.Getenv("DETUBE_YTDLP")
	script := `#!/bin/sh
echo "$@" >> ytdlp-args.txt
cat <<'JSON'
{"playlist_count":1,"entries":[{"channel_id":"UCfake"}]}
JSON
`
	if err := writeSynced(bin, script); err != nil {
		t.Fatalf("write fake yt-dlp: %v", err)
	}
	playlistIDs := make([]string, 12)
	for index := range playlistIDs {
		playlistIDs[index] = fmt.Sprintf("PL%02d", index+1)
	}
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		writeImportFeedResponse(writer, playlistIDs...)
	}))
	defer server.Close()
	t.Setenv("MINIFLUX_URL", server.URL)
	t.Setenv("MINIFLUX_API_KEY", "test-key")

	run := func() string {
		t.Helper()
		code, output, _ := captureOutput(t, func() int { return cli.Main([]string{"import"}) })
		if code != 0 {
			t.Fatalf("import exit code = %d, output:\n%s", code, output)
		}
		return output
	}
	argsPath := filepath.Join(dataDir, "ytdlp-args.txt")
	assertLookups := func(want int) {
		t.Helper()
		args, err := os.ReadFile(argsPath)
		if err != nil {
			t.Fatalf("read yt-dlp args: %v", err)
		}
		if got := strings.Count(string(args), "\n"); got != want {
			t.Errorf("yt-dlp lookups = %d, want %d", got, want)
		}
	}

	firstOutput := run()
	assertLookups(10)
	assertImportOutput(t, firstOutput, "added=1", "deferred=2", "resolved=1", "unresolved=0")
	urlPath := filepath.Join(dataDir, "urls.txt")
	firstContent, err := os.ReadFile(urlPath)
	if err != nil {
		t.Fatalf("read URLs: %v", err)
	}
	if want := "https://www.youtube.com/channel/UCfake\n"; string(firstContent) != want {
		t.Errorf("URL file = %q, want %q", firstContent, want)
	}
	cacheInfo, err := os.Stat(filepath.Join(dataDir, ".cache", "miniflux-playlists.json"))
	if err != nil {
		t.Fatalf("stat resolution cache: %v", err)
	}
	if cacheInfo.Mode().Perm() != 0o600 {
		t.Errorf("cache mode = %o, want 600", cacheInfo.Mode().Perm())
	}

	secondOutput := run()
	assertLookups(12)
	assertImportOutput(t, secondOutput, "added=0", "deferred=0", "resolved=0", "unresolved=0")
	thirdOutput := run()
	assertLookups(12)
	if !strings.Contains(thirdOutput, "added=0") {
		t.Errorf("third output missing added=0:\n%s", thirdOutput)
	}
	finalContent, err := os.ReadFile(urlPath)
	if err != nil {
		t.Fatalf("read final URLs: %v", err)
	}
	if string(finalContent) != string(firstContent) {
		t.Errorf("repeat imports changed URL file:\n%s\nwant:\n%s", finalContent, firstContent)
	}
}

func TestImportCommandChannelOnlyDoesNotRequireYtdlp(t *testing.T) {
	dataDir := setupEnv(t, "")
	t.Setenv("DETUBE_YTDLP", filepath.Join(dataDir, "missing-yt-dlp"))
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		writeImportChannelFeedResponse(writer, "UCdirect")
	}))
	defer server.Close()
	t.Setenv("MINIFLUX_URL", server.URL)
	t.Setenv("MINIFLUX_API_KEY", "test-key")

	code, output, _ := captureOutput(t, func() int { return cli.Main([]string{"import"}) })
	if code != 0 {
		t.Fatalf("import exit code = %d, output:\n%s", code, output)
	}
	content, err := os.ReadFile(filepath.Join(dataDir, "urls.txt"))
	if err != nil {
		t.Fatalf("read URLs: %v", err)
	}
	if want := "https://www.youtube.com/channel/UCdirect\n"; string(content) != want {
		t.Errorf("URL file = %q, want %q", content, want)
	}
	for _, path := range []string{
		filepath.Join(dataDir, "yt-dlp.conf"),
		filepath.Join(dataDir, ".cache", "miniflux-playlists.json"),
	} {
		if _, statErr := os.Stat(path); !os.IsNotExist(statErr) {
			t.Errorf("channel-only import created %s", path)
		}
	}
}

func TestImportCommandPlaylistWithoutYtdlpKeepsPlaylist(t *testing.T) {
	dataDir := setupEnv(t, "")
	t.Setenv("DETUBE_YTDLP", filepath.Join(dataDir, "missing-yt-dlp"))
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		writeImportFeedResponse(writer, "PLmissing")
	}))
	defer server.Close()
	t.Setenv("MINIFLUX_URL", server.URL)
	t.Setenv("MINIFLUX_API_KEY", "test-key")

	code, output, _ := captureOutput(t, func() int { return cli.Main([]string{"import"}) })
	if code != 0 {
		t.Fatalf("import exit code = %d, output:\n%s", code, output)
	}
	content, err := os.ReadFile(filepath.Join(dataDir, "urls.txt"))
	if err != nil {
		t.Fatalf("read URLs: %v", err)
	}
	if want := "https://www.youtube.com/playlist?list=PLmissing\n"; string(content) != want {
		t.Errorf("URL file = %q, want %q", content, want)
	}
	for _, want := range []string{"playlist resolver setup failed", "unresolved=1", "resolved=0"} {
		if !strings.Contains(output, want) {
			t.Errorf("output missing %q:\n%s", want, output)
		}
	}
}

func TestImportCommandCacheHitDoesNotRequireYtdlp(t *testing.T) {
	dataDir := setupEnv(t, "")
	cacheDir := filepath.Join(dataDir, ".cache")
	if err := os.MkdirAll(cacheDir, 0o755); err != nil {
		t.Fatalf("create cache dir: %v", err)
	}
	cacheData := []byte(`{"https://www.youtube.com/playlist?list=PLcached":"UCcached"}`)
	if err := os.WriteFile(filepath.Join(cacheDir, "miniflux-playlists.json"), cacheData, 0o600); err != nil {
		t.Fatalf("write resolution cache: %v", err)
	}
	t.Setenv("DETUBE_YTDLP", filepath.Join(dataDir, "missing-yt-dlp"))
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		writeImportFeedResponse(writer, "PLcached")
	}))
	defer server.Close()
	t.Setenv("MINIFLUX_URL", server.URL)
	t.Setenv("MINIFLUX_API_KEY", "test-key")

	code, output, _ := captureOutput(t, func() int { return cli.Main([]string{"import"}) })
	if code != 0 {
		t.Fatalf("import exit code = %d, output:\n%s", code, output)
	}
	content, err := os.ReadFile(filepath.Join(dataDir, "urls.txt"))
	if err != nil {
		t.Fatalf("read URLs: %v", err)
	}
	if want := "https://www.youtube.com/channel/UCcached\n"; string(content) != want {
		t.Errorf("URL file = %q, want %q", content, want)
	}
	if _, statErr := os.Stat(filepath.Join(dataDir, "yt-dlp.conf")); !os.IsNotExist(statErr) {
		t.Errorf("cache hit created yt-dlp.conf: %v", statErr)
	}
	for _, want := range []string{"added=1", "resolved=1", "unresolved=0"} {
		if !strings.Contains(output, want) {
			t.Errorf("output missing %q:\n%s", want, output)
		}
	}
}

func TestImportCommandCorruptCacheIsRebuilt(t *testing.T) {
	dataDir := setupEnv(t, "")
	cachePath := filepath.Join(dataDir, ".cache", "miniflux-playlists.json")
	if err := os.MkdirAll(filepath.Dir(cachePath), 0o755); err != nil {
		t.Fatalf("create cache dir: %v", err)
	}
	if err := os.WriteFile(cachePath, []byte("not-json"), 0o600); err != nil {
		t.Fatalf("write corrupt cache: %v", err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		writeImportChannelFeedResponse(writer, "UCdirect")
	}))
	defer server.Close()
	t.Setenv("MINIFLUX_URL", server.URL)
	t.Setenv("MINIFLUX_API_KEY", "test-key")

	code, output, _ := captureOutput(t, func() int { return cli.Main([]string{"import"}) })
	if code != 0 {
		t.Fatalf("import exit code = %d, output:\n%s", code, output)
	}
	if !strings.Contains(output, "playlist resolution cache decode failed") {
		t.Errorf("output missing corrupt-cache warning:\n%s", output)
	}
	cacheData, err := os.ReadFile(cachePath)
	if err != nil {
		t.Fatalf("read rebuilt cache: %v", err)
	}
	if string(cacheData) != "{}" {
		t.Errorf("rebuilt cache = %q, want empty object", cacheData)
	}
}

func TestImportCommandInvalidCachedChannelIDIsRetried(t *testing.T) {
	dataDir := setupEnv(t, "")
	bin := os.Getenv("DETUBE_YTDLP")
	script := `#!/bin/sh
echo "$@" > ytdlp-args.txt
cat <<'JSON'
{"playlist_count":1,"entries":[{"channel_id":"UCfresh"}]}
JSON
`
	if err := writeSynced(bin, script); err != nil {
		t.Fatalf("write fake yt-dlp: %v", err)
	}
	cachePath := filepath.Join(dataDir, ".cache", "miniflux-playlists.json")
	if err := os.MkdirAll(filepath.Dir(cachePath), 0o755); err != nil {
		t.Fatalf("create cache dir: %v", err)
	}
	cacheData := []byte(`{"https://www.youtube.com/playlist?list=PLcached":"invalid"}`)
	if err := os.WriteFile(cachePath, cacheData, 0o600); err != nil {
		t.Fatalf("write resolution cache: %v", err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		writeImportFeedResponse(writer, "PLcached")
	}))
	defer server.Close()
	t.Setenv("MINIFLUX_URL", server.URL)
	t.Setenv("MINIFLUX_API_KEY", "test-key")

	code, output, _ := captureOutput(t, func() int { return cli.Main([]string{"import"}) })
	if code != 0 {
		t.Fatalf("import exit code = %d, output:\n%s", code, output)
	}
	content, err := os.ReadFile(filepath.Join(dataDir, "urls.txt"))
	if err != nil {
		t.Fatalf("read URLs: %v", err)
	}
	if want := "https://www.youtube.com/channel/UCfresh\n"; string(content) != want {
		t.Errorf("URL file = %q, want %q", content, want)
	}
	args, err := os.ReadFile(filepath.Join(dataDir, "ytdlp-args.txt"))
	if err != nil {
		t.Fatalf("read yt-dlp args: %v", err)
	}
	if got := strings.Count(string(args), "\n"); got != 1 {
		t.Errorf("yt-dlp lookups = %d, want 1", got)
	}
	updatedCache, err := os.ReadFile(cachePath)
	if err != nil {
		t.Fatalf("read updated cache: %v", err)
	}
	if !strings.Contains(string(updatedCache), "UCfresh") || strings.Contains(string(updatedCache), "invalid") {
		t.Errorf("updated cache = %s", updatedCache)
	}
}

func TestRunImportCancellationDoesNotWriteDirtyCache(t *testing.T) {
	dataDir := setupEnv(t, "")
	cachePath := filepath.Join(dataDir, ".cache", "miniflux-playlists.json")
	if err := os.MkdirAll(filepath.Dir(cachePath), 0o755); err != nil {
		t.Fatalf("create cache dir: %v", err)
	}
	originalCache := []byte("not-json")
	if err := os.WriteFile(cachePath, originalCache, 0o600); err != nil {
		t.Fatalf("write corrupt cache: %v", err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		writeImportChannelFeedResponse(writer, "UCdirect")
	}))
	defer server.Close()
	t.Setenv("MINIFLUX_URL", server.URL)
	t.Setenv("MINIFLUX_API_KEY", "test-key")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	logger := slog.New(slog.DiscardHandler)

	err := cli.RunImportForTest(ctx, config.Load(), storage.New(dataDir), logger)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation error = %v", err)
	}
	cacheData, err := os.ReadFile(cachePath)
	if err != nil {
		t.Fatalf("read cache: %v", err)
	}
	if string(cacheData) != string(originalCache) {
		t.Errorf("canceled import rewrote cache: %q", cacheData)
	}
	if _, statErr := os.Stat(filepath.Join(dataDir, "urls.txt")); !errors.Is(statErr, os.ErrNotExist) {
		t.Errorf("canceled import created URL file: %v", statErr)
	}
}

func TestImportCommandDeterministicPlaylistSkipsYtdlp(t *testing.T) {
	dataDir := setupEnv(t, "")
	// Point yt-dlp at a missing binary: fast-path must not need it.
	t.Setenv("DETUBE_YTDLP", filepath.Join(dataDir, "missing-yt-dlp"))
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		writeImportFeedResponse(writer, "UULFMbiTMFu2Sm06aiKbxQ3ibg")
	}))
	defer server.Close()
	t.Setenv("MINIFLUX_URL", server.URL)
	t.Setenv("MINIFLUX_API_KEY", "test-key")

	code, output, _ := captureOutput(t, func() int { return cli.Main([]string{"import"}) })
	if code != 0 {
		t.Fatalf("import exit code = %d, output:\n%s", code, output)
	}
	content, err := os.ReadFile(filepath.Join(dataDir, "urls.txt"))
	if err != nil {
		t.Fatalf("read URLs: %v", err)
	}
	want := "https://www.youtube.com/channel/UCMbiTMFu2Sm06aiKbxQ3ibg\n"
	if string(content) != want {
		t.Errorf("URL file = %q, want %q", content, want)
	}
	for _, want := range []string{"resolved=1", "unresolved=0", "added=1"} {
		if !strings.Contains(output, want) {
			t.Errorf("output missing %q:\n%s", want, output)
		}
	}
	// Fast-path must not create yt-dlp.conf or consume lookup budget.
	if _, statErr := os.Stat(filepath.Join(dataDir, "yt-dlp.conf")); !os.IsNotExist(statErr) {
		t.Errorf("fast-path created yt-dlp.conf: %v", statErr)
	}
	cacheData, err := os.ReadFile(filepath.Join(dataDir, ".cache", "miniflux-playlists.json"))
	if err != nil {
		t.Fatalf("read cache: %v", err)
	}
	if !strings.Contains(string(cacheData), "UCMbiTMFu2Sm06aiKbxQ3ibg") {
		t.Errorf("cache missing resolved channel: %s", cacheData)
	}
}

func assertImportOutput(t *testing.T, output string, wants ...string) {
	t.Helper()
	for _, want := range wants {
		if !strings.Contains(output, want) {
			t.Errorf("output missing %q:\n%s", want, output)
		}
	}
}

func writeImportFeedResponse(writer http.ResponseWriter, playlistIDs ...string) {
	writer.Header().Set("Content-Type", "application/json")
	const feedFormat = `{"feed_url":"https://www.youtube.com/feeds/videos.xml?playlist_id=%s",` +
		`"site_url":""}`
	var response strings.Builder
	response.WriteString("[")
	for index, playlistID := range playlistIDs {
		if index > 0 {
			response.WriteString(",")
		}
		_, _ = fmt.Fprintf(&response, feedFormat, playlistID)
	}
	response.WriteString("]")
	_, _ = writer.Write([]byte(response.String()))
}

func writeImportChannelFeedResponse(writer http.ResponseWriter, channelID string) {
	writer.Header().Set("Content-Type", "application/json")
	const feedFormat = `[{"feed_url":"https://www.youtube.com/feeds/videos.xml?channel_id=%s",` +
		`"site_url":""}]`
	_, _ = fmt.Fprintf(writer, feedFormat, channelID)
}
