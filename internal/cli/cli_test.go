package cli_test

import (
	"bytes"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/exiguus/detube/internal/cli"
)

// fakeScript is a minimal fake yt-dlp: listing mode emits one channel,
// download mode creates one video with metadata.
const fakeScript = `#!/bin/sh
archive=""
output=""
dump=0
for last; do :; done
while [ $# -gt 0 ]; do
  case "$1" in
    --download-archive) archive="$2"; shift 2;;
    --output) output="$2"; shift 2;;
    --dump-single-json) dump=1; shift;;
    --config-locations|--playlist-end|--match-filter) shift 2;;
    *) shift;;
  esac
done
if [ "$dump" = "1" ]; then
  echo '{"id": "UCfake", "channel": "Fake Channel", "channel_id": "UCfake", "channel_url": "https://www.youtube.com/channel/UCfake", "uploader": "Fake Channel", "webpage_url": "https://www.youtube.com/@fake/videos", "_type": "playlist", "entries": [{"id": "vid1", "title": "Video 1", "url": "https://www.youtube.com/watch?v=vid1", "duration": 61}]}'
  exit 0
fi
case "$output" in
  *channel_id*) dir="media/channels/UCfake";;
  *) dir="media/other";;
esac
mkdir -p "$dir"
echo "fake" > "$dir/vid1.mp4"
echo '{"id": "vid1", "title": "Video 1", "channel": "Fake Channel", "channel_id": "UCfake", "upload_date": "20261220", "duration": 61, "webpage_url": "https://www.youtube.com/watch?v=vid1", "ext": "mp4", "description": "desc", "_type": "video"}' > "$dir/vid1.info.json"
echo "youtube vid1" >> "$archive"
exit 0
`

// writeSynced writes content to path (mode 0o755), syncing and closing the
// file before returning: some filesystems otherwise return ETXTBSY ("text
// file busy") when a just-written script is exec'ed immediately.
func writeSynced(path, content string) error {
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	if _, werr := file.WriteString(content); werr != nil {
		_ = file.Close()
		return werr
	}
	if serr := file.Sync(); serr != nil {
		_ = file.Close()
		return serr
	}
	return file.Close()
}

// occupyPort keeps a bound TCP port open until the test ends so the server
// under test cannot bind it.
func occupyPort(t *testing.T) string {
	t.Helper()
	listener, err := net.Listen("tcp", ":0")
	if err != nil {
		t.Fatalf("occupy port: %v", err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	_, port, serr := net.SplitHostPort(listener.Addr().String())
	if serr != nil {
		t.Fatalf("split listener address: %v", serr)
	}
	return port
}

// setupEnv points the CLI at a temp data directory with the given URLs file
// content and a fake yt-dlp binary; optional features that could slow tests,
// send real messages or load the developer's real .env are disabled.
func setupEnv(t *testing.T, urlsContent string) string {
	t.Helper()
	dataDir := t.TempDir()
	binDir := t.TempDir()
	bin := filepath.Join(binDir, "yt-dlp")
	if err := writeSynced(bin, fakeScript); err != nil {
		t.Fatalf("write fake binary: %v", err)
	}
	t.Setenv("DETUBE_DATA_DIR", dataDir)
	t.Setenv("DETUBE_YTDLP", bin)
	// Never load the real .env (it holds live Telegram credentials).
	t.Setenv("ENV_FILE", filepath.Join(dataDir, "no-such.env"))
	t.Setenv("WEB_BASE_URL", "http://localhost:8080")
	t.Setenv("DETUBE_CHANNEL_DELAY_SECONDS", "0")
	t.Setenv("DETUBE_MAX_KEEP_PER_CHANNEL", "0")
	t.Setenv("DETUBE_MAX_CHANNELS_PER_RUN", "0")
	t.Setenv("DETUBE_MAX_TOTAL_SIZE_GB", "0")
	t.Setenv("DETUBE_MIN_DURATION_SECONDS", "600")
	t.Setenv("TELEGRAM_TOKEN", "")
	t.Setenv("TELEGRAM_CHAT_ID", "")
	t.Setenv("DETUBE_TELEGRAM_NEWEST", "")
	t.Setenv("MINIFLUX_URL", "")
	t.Setenv("MINIFLUX_API_KEY", "")
	// No trusted proxies from the developer's real environment (serve
	// validation parses them).
	t.Setenv("TRUSTED_PROXIES", "")
	if urlsContent != "" {
		if err := os.WriteFile(filepath.Join(dataDir, "urls.txt"), []byte(urlsContent), 0o644); err != nil {
			t.Fatalf("write urls: %v", err)
		}
	}
	return dataDir
}

func TestHelp(t *testing.T) {
	setupEnv(t, "")
	if code := cli.Main([]string{"help"}); code != 0 {
		t.Errorf("help exit code = %d, want 0", code)
	}
}

func TestUnknownCommand(t *testing.T) {
	setupEnv(t, "")
	if code := cli.Main([]string{"bogus"}); code != 2 {
		t.Errorf("unknown command exit code = %d, want 2", code)
	}
}

func TestArchiveAndSitegen(t *testing.T) {
	dataDir := setupEnv(t, "https://www.youtube.com/@fake\n")
	if code := cli.Main([]string{"archive"}); code != 0 {
		t.Fatalf("archive exit code = %d, want 0", code)
	}
	statusPath := filepath.Join(dataDir, "archive-status.md")
	archiveBefore, err := os.ReadFile(statusPath)
	if err != nil {
		t.Fatalf("read archive status: %v", err)
	}
	if !strings.Contains(string(archiveBefore), "videos_new: 1") {
		t.Errorf("archive report missing new-video count: %s", archiveBefore)
	}
	if code := cli.Main([]string{"sitegen"}); code != 0 {
		t.Fatalf("sitegen exit code = %d, want 0", code)
	}
	archiveAfter, rerr := os.ReadFile(statusPath)
	if rerr != nil {
		t.Fatalf("read archive status after sitegen: %v", rerr)
	}
	if !bytes.Equal(archiveBefore, archiveAfter) {
		t.Error("sitegen changed the last archive report")
	}
	if _, statErr := os.Stat(filepath.Join(dataDir, "site", "index.html")); statErr != nil {
		t.Errorf("site index missing: %v", statErr)
	}
	status, serr := os.ReadFile(filepath.Join(dataDir, "status.md"))
	if serr != nil {
		t.Fatalf("read status: %v", serr)
	}
	if !strings.Contains(string(status), "ok: true") {
		t.Errorf("status not ok: %s", status)
	}
	statsPage, perr := os.ReadFile(filepath.Join(dataDir, "site", "stats", "index.html"))
	if perr != nil {
		t.Fatalf("read stats page: %v", perr)
	}
	if !strings.Contains(string(statsPage), "New videos</th><td>1</td>") {
		t.Errorf("stats page does not show the archive report: %s", statsPage)
	}
}

func TestRunPipeline(t *testing.T) {
	dataDir := setupEnv(t, "https://www.youtube.com/@fake\n")
	if code := cli.Main([]string{"run"}); code != 0 {
		t.Fatalf("run exit code = %d, want 0", code)
	}
	if _, err := os.Stat(filepath.Join(dataDir, "site", "channels", "UCfake.html")); err != nil {
		t.Errorf("channel page missing: %v", err)
	}
	statsPage, err := os.ReadFile(filepath.Join(dataDir, "site", "stats", "index.html"))
	if err != nil {
		t.Fatalf("read stats page: %v", err)
	}
	if !strings.Contains(string(statsPage), "New videos</th><td>1</td>") {
		t.Error("pipeline stats do not include the just-finished archive run")
	}
}

func TestArchiveMissingURLFile(t *testing.T) {
	dataDir := setupEnv(t, "")
	if code := cli.Main([]string{"archive"}); code != 1 {
		t.Errorf("archive exit code = %d, want 1", code)
	}
	status, err := os.ReadFile(filepath.Join(dataDir, "status.md"))
	if err != nil {
		t.Fatalf("read status: %v", err)
	}
	if !strings.Contains(string(status), "ok: false") {
		t.Errorf("status should record the failure: %s", status)
	}
	archiveStatus, err := os.ReadFile(filepath.Join(dataDir, "archive-status.md"))
	if err != nil {
		t.Fatalf("read archive status: %v", err)
	}
	if !strings.Contains(string(archiveStatus), "ok: false") {
		t.Errorf("archive status should record the validation failure: %s", archiveStatus)
	}
}

func TestNotifyRequiresCredentials(t *testing.T) {
	dataDir := setupEnv(t, "")
	if code := cli.Main([]string{"notify"}); code != 1 {
		t.Errorf("notify exit code = %d, want 1 without telegram credentials", code)
	}
	status, err := os.ReadFile(filepath.Join(dataDir, "status.md"))
	if err != nil {
		t.Fatalf("read status: %v", err)
	}
	if !strings.Contains(string(status), "TELEGRAM_TOKEN") {
		t.Errorf("status should record the missing credentials: %s", status)
	}
}

func TestArchiveSizeCapAboveWithoutTelegram(t *testing.T) {
	// A tiny cap puts the fake archive above the limit; without Telegram
	// credentials the run only logs the warning and still succeeds.
	setupEnv(t, "https://www.youtube.com/@fake\n")
	t.Setenv("DETUBE_MAX_TOTAL_SIZE_GB", "0.000000001")
	if code := cli.Main([]string{"archive"}); code != 0 {
		t.Errorf("archive exit code = %d, want 0 (size warning must not fail the run)", code)
	}
}

func TestImportRequiresCredentials(t *testing.T) {
	dataDir := setupEnv(t, "")
	if code := cli.Main([]string{"import"}); code != 1 {
		t.Errorf("import exit code = %d, want 1 without Miniflux credentials", code)
	}
	status, err := os.ReadFile(filepath.Join(dataDir, "status.md"))
	if err != nil {
		t.Fatalf("read status: %v", err)
	}
	for _, key := range []string{"MINIFLUX_URL", "MINIFLUX_API_KEY"} {
		if !strings.Contains(string(status), key) {
			t.Errorf("status should record missing %s: %s", key, status)
		}
	}
}

func TestImportCommand(t *testing.T) {
	dataDir := setupEnv(t, "# existing\n")
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.URL.Path != "/v1/feeds" {
			t.Errorf("request path = %q, want /v1/feeds", request.URL.Path)
		}
		if request.Header.Get("X-Auth-Token") != "test-key" {
			t.Error("Miniflux API token header missing or incorrect")
		}
		writer.Header().Set("Content-Type", "application/json")
		responseBody := `[{"feed_url":"","site_url":"https://www.youtube.com/@newchannel"}]`
		if _, err := writer.Write([]byte(responseBody)); err != nil {
			t.Errorf("write response: %v", err)
		}
	}))
	defer server.Close()
	t.Setenv("MINIFLUX_URL", server.URL)
	t.Setenv("MINIFLUX_API_KEY", "test-key")
	if code := cli.Main([]string{"import"}); code != 0 {
		t.Fatalf("import exit code = %d, want 0", code)
	}
	content, err := os.ReadFile(filepath.Join(dataDir, "urls.txt"))
	if err != nil {
		t.Fatalf("read imported URLs: %v", err)
	}
	if !strings.HasPrefix(string(content), "# existing\n") ||
		!strings.Contains(string(content), "https://www.youtube.com/@newchannel\n") {
		t.Errorf("imported URL file = %s", content)
	}
	status, err := os.ReadFile(filepath.Join(dataDir, "status.md"))
	if err != nil {
		t.Fatalf("read status: %v", err)
	}
	if !strings.Contains(string(status), "ok: true") {
		t.Errorf("import status not ok: %s", status)
	}
}

func TestServeInvalidPort(t *testing.T) {
	for _, port := range []string{"not-a-port", "0", "-1", "65536"} {
		t.Run(port, func(t *testing.T) {
			dataDir := setupEnv(t, "")
			t.Setenv("PORT", port)
			if code := cli.Main([]string{"serve"}); code != 1 {
				t.Errorf("serve exit code = %d, want 1 for PORT=%q", code, port)
			}
			status, err := os.ReadFile(filepath.Join(dataDir, "status.md"))
			if err != nil {
				t.Fatalf("read status: %v", err)
			}
			if !strings.Contains(string(status), "ok: false") ||
				!strings.Contains(string(status), "PORT") {
				t.Errorf("status should record the port validation failure: %s", status)
			}
		})
	}
}

func TestServeListenFailure(t *testing.T) {
	dataDir := setupEnv(t, "")
	t.Setenv("PORT", occupyPort(t))

	if code := cli.Main([]string{"serve"}); code != 1 {
		t.Errorf("serve exit code = %d, want 1 on an occupied port", code)
	}
	status, err := os.ReadFile(filepath.Join(dataDir, "status.md"))
	if err != nil {
		t.Fatalf("read status: %v", err)
	}
	for _, want := range []string{"ok: false", "command: serve", "listen and serve"} {
		if !strings.Contains(string(status), want) {
			t.Errorf("status should contain %q: %s", want, status)
		}
	}
}

func TestServeDefaultCommand(t *testing.T) {
	dataDir := setupEnv(t, "")
	t.Setenv("PORT", occupyPort(t))

	if code := cli.Main(nil); code != 1 {
		t.Errorf("default command exit code = %d, want 1 on an occupied port", code)
	}
	status, err := os.ReadFile(filepath.Join(dataDir, "status.md"))
	if err != nil {
		t.Fatalf("read status: %v", err)
	}
	if !strings.Contains(string(status), "command: serve") {
		t.Errorf("default command should be recorded as serve: %s", status)
	}
}
