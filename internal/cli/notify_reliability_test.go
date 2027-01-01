package cli_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/exiguus/detube/internal/cli"
	"github.com/exiguus/detube/internal/model"
	"github.com/exiguus/detube/internal/notify"
	"github.com/exiguus/detube/internal/storage"
)

// telegramAPIHost is the public Bot API host; tests reroute it to a local
// fake so no real Telegram request ever happens.
const telegramAPIHost = "api.telegram.org"

// fakeTelegramAPI is a local stand-in for the Telegram Bot API, recording
// requests and answering with a fixed status code and response body.
type fakeTelegramAPI struct {
	server *httptest.Server
	mu     sync.Mutex
	paths  []string
	bodies []string
}

func newFakeTelegramAPI(t *testing.T, status int, response string) *fakeTelegramAPI {
	t.Helper()
	api := &fakeTelegramAPI{server: nil, mu: sync.Mutex{}, paths: nil, bodies: nil}
	api.server = httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodPost {
			t.Errorf("method = %s, want POST", request.Method)
		}
		data, err := io.ReadAll(request.Body)
		if err != nil {
			t.Errorf("read request body: %v", err)
		}
		api.mu.Lock()
		api.paths = append(api.paths, request.URL.Path)
		api.bodies = append(api.bodies, string(data))
		api.mu.Unlock()
		writer.Header().Set("Content-Type", "application/json")
		writer.WriteHeader(status)
		_, _ = writer.Write([]byte(response))
	}))
	t.Cleanup(api.server.Close)
	return api
}

func (api *fakeTelegramAPI) requests() ([]string, []string) {
	api.mu.Lock()
	defer api.mu.Unlock()
	return slices.Clone(api.paths), slices.Clone(api.bodies)
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (fn roundTripFunc) RoundTrip(request *http.Request) (*http.Response, error) {
	return fn(request)
}

// routeTelegramTo redirects requests for the public Telegram API host to a
// local server and fails all others, so tests cannot perform real network
// calls; the process-wide default transport is restored on cleanup.
func routeTelegramTo(t *testing.T, targetURL string) {
	t.Helper()
	target, err := url.Parse(targetURL)
	if err != nil {
		t.Fatalf("parse fake telegram URL: %v", err)
	}
	original := http.DefaultTransport
	//nolint:reassign // Test-only rerouting of the Telegram API host to a local fake server, restored on cleanup.
	http.DefaultTransport = roundTripFunc(func(request *http.Request) (*http.Response, error) {
		if request.URL.Host != telegramAPIHost {
			return nil, fmt.Errorf("unexpected request to %q in test", request.URL.Host)
		}
		clone := request.Clone(request.Context())
		clone.URL.Scheme = target.Scheme
		clone.URL.Host = target.Host
		clone.Host = target.Host
		return original.RoundTrip(clone)
	})
	t.Cleanup(func() {
		//nolint:reassign // Restore the process-wide default transport after the test.
		http.DefaultTransport = original
	})
}

// deadEndpoint returns a local URL whose listener is already closed, so
// dialing it fails with a connection error.
func deadEndpoint(t *testing.T) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	address := listener.Addr().String()
	if cerr := listener.Close(); cerr != nil {
		t.Fatalf("close listener: %v", cerr)
	}
	return "http://" + address
}

// setTelegramCredentials configures placeholder bot credentials; no real
// secret is used.
func setTelegramCredentials(t *testing.T) {
	t.Helper()
	t.Setenv("TELEGRAM_TOKEN", "test-token")
	t.Setenv("TELEGRAM_CHAT_ID", "test-chat")
}

func saveNotifyVideo(t *testing.T, dataDir, videoID, downloadedAt string) {
	t.Helper()
	video := &model.Video{
		Type:          model.TypeVideo,
		ID:            videoID,
		Title:         "Title " + videoID,
		Section:       model.SectionChannel,
		ChannelID:     "UCfake",
		Channel:       "Fake Channel",
		UploadDate:    "2026-12-31",
		Duration:      61,
		WebpageURL:    "https://www.youtube.com/watch?v=" + videoID,
		MediaFile:     "media/channels/UCfake/" + videoID + ".mp4",
		ThumbnailFile: "media/channels/UCfake/" + videoID + ".png",
		DownloadedAt:  downloadedAt,
	}
	if err := storage.New(dataDir).SaveVideo(video, "A description."); err != nil {
		t.Fatalf("save video %s: %v", videoID, err)
	}
}

func digestText(t *testing.T, body string) (string, string) {
	t.Helper()
	var request map[string]any
	if err := json.Unmarshal([]byte(body), &request); err != nil {
		t.Fatalf("parse request body: %v", err)
	}
	chatID, ok := request["chat_id"].(string)
	if !ok {
		t.Fatalf("chat_id missing in request: %v", request)
	}
	text, ok := request["text"].(string)
	if !ok {
		t.Fatalf("text missing in request: %v", request)
	}
	return chatID, text
}

func readStatus(t *testing.T, dataDir string) string {
	t.Helper()
	content, err := os.ReadFile(filepath.Join(dataDir, "status.md"))
	if err != nil {
		t.Fatalf("read status: %v", err)
	}
	return string(content)
}

func TestNotifyCommandSuccess(t *testing.T) {
	dataDir := setupEnv(t, "")
	setTelegramCredentials(t)
	api := newFakeTelegramAPI(t, http.StatusOK, `{"ok":true,"result":{}}`)
	routeTelegramTo(t, api.server.URL)
	saveNotifyVideo(t, dataDir, "vid1", "2026-12-31T10:00:00Z")
	saveNotifyVideo(t, dataDir, "vid2", "2026-12-31T12:00:00Z")

	if code := cli.Main([]string{"notify"}); code != 0 {
		t.Fatalf("notify exit code = %d, want 0", code)
	}
	paths, bodies := api.requests()
	if len(bodies) != 1 {
		t.Fatalf("telegram requests = %d, want 1", len(bodies))
	}
	if paths[0] != "/bottest-token/sendMessage" {
		t.Errorf("request path = %q, want /bottest-token/sendMessage", paths[0])
	}
	chatID, text := digestText(t, bodies[0])
	if chatID != "test-chat" {
		t.Errorf("chat_id = %q, want test-chat", chatID)
	}
	for _, want := range []string{
		"<b>detube: 2 new videos</b>",
		"http://localhost:8080/videos/vid1.html",
		"http://localhost:8080/videos/vid2.html",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("digest missing %q:\n%s", want, text)
		}
	}
	state, _, err := storage.New(dataDir).LoadNotifyState()
	if err != nil || state == nil {
		t.Fatalf("load notify state = %+v, %v; want a state", state, err)
	}
	if len(state.SentIDs) != 2 ||
		!slices.Contains(state.SentIDs, "vid1") ||
		!slices.Contains(state.SentIDs, "vid2") {
		t.Errorf("sent ids = %v, want vid1 and vid2", state.SentIDs)
	}
	digestAt, perr := time.Parse(time.RFC3339, state.LastDigestAt)
	if perr != nil {
		t.Fatalf("last digest at = %q, want an RFC3339 timestamp", state.LastDigestAt)
	}
	if since := time.Since(digestAt); since < 0 || since > time.Minute {
		t.Errorf("last digest at = %v, want within the last minute", digestAt)
	}
	if !strings.Contains(readStatus(t, dataDir), "ok: true") {
		t.Error("status should record the successful notify")
	}
	if code := cli.Main([]string{"notify"}); code != 0 {
		t.Errorf("second notify exit code = %d, want 0", code)
	}
	if _, secondBodies := api.requests(); len(secondBodies) != 1 {
		t.Errorf("telegram requests after second run = %d, want still 1", len(secondBodies))
	}
}

func TestNotifyCommandSkipsAlreadySent(t *testing.T) {
	dataDir := setupEnv(t, "")
	setTelegramCredentials(t)
	api := newFakeTelegramAPI(t, http.StatusOK, `{"ok":true,"result":{}}`)
	routeTelegramTo(t, api.server.URL)
	saveNotifyVideo(t, dataDir, "vid1", "2026-12-31T10:00:00Z")
	saveNotifyVideo(t, dataDir, "vid2", "2026-12-31T12:00:00Z")
	store := storage.New(dataDir)
	previous := notify.RememberSent(nil, []string{"vid1"}, time.Date(2026, 12, 31, 18, 0, 0, 0, time.UTC))
	if err := store.SaveNotifyState(previous); err != nil {
		t.Fatalf("save notify state: %v", err)
	}

	if code := cli.Main([]string{"notify"}); code != 0 {
		t.Fatalf("notify exit code = %d, want 0", code)
	}
	_, bodies := api.requests()
	if len(bodies) != 1 {
		t.Fatalf("telegram requests = %d, want 1", len(bodies))
	}
	_, text := digestText(t, bodies[0])
	if !strings.Contains(text, "detube: 1 new video") {
		t.Errorf("digest should list only the unsent video:\n%s", text)
	}
	if !strings.Contains(text, "/videos/vid2.html") || strings.Contains(text, "/videos/vid1.html") {
		t.Errorf("digest should link only vid2:\n%s", text)
	}
	state, _, err := store.LoadNotifyState()
	if err != nil || state == nil {
		t.Fatalf("load notify state = %+v, %v; want a state", state, err)
	}
	if len(state.SentIDs) != 2 ||
		!slices.Contains(state.SentIDs, "vid1") ||
		!slices.Contains(state.SentIDs, "vid2") {
		t.Errorf("sent ids = %v, want vid1 and vid2", state.SentIDs)
	}
}

func TestNotifyCommandNoNewVideos(t *testing.T) {
	dataDir := setupEnv(t, "")
	setTelegramCredentials(t)
	api := newFakeTelegramAPI(t, http.StatusOK, `{"ok":true,"result":{}}`)
	routeTelegramTo(t, api.server.URL)

	if code := cli.Main([]string{"notify"}); code != 0 {
		t.Errorf("notify exit code = %d, want 0 when nothing is new", code)
	}
	if _, bodies := api.requests(); len(bodies) != 0 {
		t.Errorf("telegram requests = %d, want 0", len(bodies))
	}
	if _, err := os.Stat(filepath.Join(dataDir, "notify-state.md")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("notify state should not be written when nothing was sent: %v", err)
	}
	if !strings.Contains(readStatus(t, dataDir), "ok: true") {
		t.Error("status should record the successful no-op notify")
	}
}

func TestNotifyCommandSendFailure(t *testing.T) {
	dataDir := setupEnv(t, "")
	setTelegramCredentials(t)
	api := newFakeTelegramAPI(t, http.StatusUnauthorized, `{"ok":false,"description":"Unauthorized"}`)
	routeTelegramTo(t, api.server.URL)
	saveNotifyVideo(t, dataDir, "vid1", "2026-12-31T10:00:00Z")

	if code := cli.Main([]string{"notify"}); code != 1 {
		t.Errorf("notify exit code = %d, want 1 when telegram fails", code)
	}
	if _, bodies := api.requests(); len(bodies) != 1 {
		t.Errorf("telegram requests = %d, want 1", len(bodies))
	}
	status := readStatus(t, dataDir)
	if !strings.Contains(status, "ok: false") {
		t.Errorf("status should record the failure: %s", status)
	}
	if !strings.Contains(status, "send digest") {
		t.Errorf("status should record the send failure: %s", status)
	}
	if _, err := os.Stat(filepath.Join(dataDir, "notify-state.md")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("notify state written despite the failed send: %v", err)
	}
}

func TestNotifyCommandConnectionFailure(t *testing.T) {
	dataDir := setupEnv(t, "")
	setTelegramCredentials(t)
	routeTelegramTo(t, deadEndpoint(t))
	saveNotifyVideo(t, dataDir, "vid1", "2026-12-31T10:00:00Z")

	if code := cli.Main([]string{"notify"}); code != 1 {
		t.Errorf("notify exit code = %d, want 1 when telegram is unreachable", code)
	}
	if !strings.Contains(readStatus(t, dataDir), "ok: false") {
		t.Error("status should record the connection failure")
	}
	if _, err := os.Stat(filepath.Join(dataDir, "notify-state.md")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("notify state written despite the failed send: %v", err)
	}
}
