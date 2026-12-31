package notify_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/exiguus/detube/internal/config"
	"github.com/exiguus/detube/internal/model"
	"github.com/exiguus/detube/internal/notify"
)

// telegramServer starts a fake Telegram Bot API server that records the last
// request body and responds with the given status code and JSON body.
func telegramServer(t *testing.T, status int, response string) (*httptest.Server, *string) {
	t.Helper()
	lastBody := new(string)
	server := httptest.NewServer(http.HandlerFunc(func(resp http.ResponseWriter, req *http.Request) {
		if req.Method != http.MethodPost {
			t.Errorf("method = %s, want POST", req.Method)
		}
		if req.URL.Path != "/bottest-token/sendMessage" {
			t.Errorf("path = %q, want /bottest-token/sendMessage", req.URL.Path)
		}
		data, err := io.ReadAll(req.Body)
		if err != nil {
			t.Errorf("read request body: %v", err)
		}
		*lastBody = string(data)
		resp.Header().Set("Content-Type", "application/json")
		resp.WriteHeader(status)
		_, _ = resp.Write([]byte(response))
	}))
	t.Cleanup(server.Close)
	return server, lastBody
}

// testConfig returns a configured notify config with fake credentials.
func testConfig() config.NotifyConfig {
	return config.NotifyConfig{Token: "test-token", ChatID: "test-chat", NewestN: 3}
}

// decodeRequest parses the recorded request body into a map.
func decodeRequest(t *testing.T, body string) map[string]any {
	t.Helper()
	var request map[string]any
	if err := json.Unmarshal([]byte(body), &request); err != nil {
		t.Fatalf("parse request body: %v", err)
	}
	return request
}

func TestSendOK(t *testing.T) {
	t.Parallel()
	server, lastBody := telegramServer(t, http.StatusOK, `{"ok":true,"result":{}}`)
	sender := notify.NewSenderWithAPI(testConfig(), nil, server.URL)
	if !sender.Configured() {
		t.Fatal("sender should be configured")
	}
	if err := sender.Send(context.Background(), "hello <b>world</b>"); err != nil {
		t.Fatalf("send: %v", err)
	}
	request := decodeRequest(t, *lastBody)
	if request["chat_id"] != "test-chat" {
		t.Errorf("chat_id = %v", request["chat_id"])
	}
	if request["text"] != "hello <b>world</b>" {
		t.Errorf("text = %v", request["text"])
	}
	if request["parse_mode"] != "HTML" {
		t.Errorf("parse_mode = %v", request["parse_mode"])
	}
	if request["disable_web_page_preview"] != true {
		t.Errorf("disable_web_page_preview = %v", request["disable_web_page_preview"])
	}
}

func TestSendAPIError(t *testing.T) {
	t.Parallel()
	server, _ := telegramServer(t, http.StatusUnauthorized, `{"ok":false,"description":"Unauthorized"}`)
	sender := notify.NewSenderWithAPI(testConfig(), nil, server.URL)
	err := sender.Send(context.Background(), "hi")
	if err == nil || !strings.Contains(err.Error(), "Unauthorized") {
		t.Errorf("error = %v, want mention of Unauthorized", err)
	}
}

func TestSendNotConfigured(t *testing.T) {
	t.Parallel()
	empty := config.NotifyConfig{Token: "", ChatID: "", NewestN: 3}
	sender := notify.NewSenderWithAPI(empty, nil, "http://localhost")
	if sender.Configured() {
		t.Error("sender should not be configured")
	}
	if err := sender.Send(context.Background(), "hi"); err == nil {
		t.Error("expected error for unconfigured sender")
	}
}

func TestSendTruncatesLongMessages(t *testing.T) {
	t.Parallel()
	server, lastBody := telegramServer(t, http.StatusOK, `{"ok":true}`)
	sender := notify.NewSenderWithAPI(testConfig(), nil, server.URL)
	if err := sender.Send(context.Background(), strings.Repeat("a", 5000)); err != nil {
		t.Fatalf("send: %v", err)
	}
	request := decodeRequest(t, *lastBody)
	text, ok := request["text"].(string)
	if !ok {
		t.Fatalf("text missing in request: %v", request)
	}
	if len([]rune(text)) > 4001 {
		t.Errorf("text not truncated: %d runes", len([]rune(text)))
	}
	if !strings.HasSuffix(text, "…") {
		t.Errorf("truncated text should end with an ellipsis")
	}
}

// video builds a test video with all model fields set.
func video(videoID, downloadedAt, uploadDate string) *model.Video {
	return &model.Video{
		Type:          model.TypeVideo,
		ID:            videoID,
		Title:         "Title " + videoID,
		Section:       model.SectionChannel,
		ChannelID:     "UCfake",
		Channel:       "Fake Channel",
		UploadDate:    uploadDate,
		Duration:      3661,
		WebpageURL:    "https://www.youtube.com/watch?v=" + videoID,
		MediaFile:     "media/channels/UCfake/" + videoID + ".mp4",
		ThumbnailFile: "media/channels/UCfake/" + videoID + ".png",
		DownloadedAt:  downloadedAt,
	}
}

// ids returns the IDs of the given videos for error messages.
func ids(videos []*model.Video) []string {
	out := make([]string, 0, len(videos))
	for _, v := range videos {
		out = append(out, v.ID)
	}
	return out
}

func TestSentSet(t *testing.T) {
	t.Parallel()
	if set := notify.SentSet(nil); len(set) != 0 {
		t.Errorf("nil state should yield an empty set: %v", set)
	}
	state := &model.NotifyState{
		Type:              model.TypeNotifyState,
		SentIDs:           []string{"a", "b"},
		LastDigestAt:      "",
		LastSizeWarningAt: "",
	}
	set := notify.SentSet(state)
	if !set["a"] || !set["b"] || set["c"] {
		t.Errorf("set = %v", set)
	}
}

func TestNewestUnsent(t *testing.T) {
	t.Parallel()
	videos := []*model.Video{
		video("a", "2026-12-30T10:00:00Z", "2026-12-29"),
		video("b", "2026-12-31T10:00:00Z", "2026-12-30"),
		video("c", "2026-12-31T12:00:00Z", "2026-12-31"),
	}
	// Already-sent videos are excluded; newest first by download date.
	fresh := notify.NewestUnsent(videos, map[string]bool{"c": true}, 3)
	if len(fresh) != 2 || fresh[0].ID != "b" || fresh[1].ID != "a" {
		t.Errorf("fresh = %v, want [b a]", ids(fresh))
	}
	// The limit cuts the list after sorting.
	limited := notify.NewestUnsent(videos, map[string]bool{}, 2)
	if len(limited) != 2 || limited[0].ID != "c" || limited[1].ID != "b" {
		t.Errorf("limited = %v, want [c b]", ids(limited))
	}
	if none := notify.NewestUnsent(videos, map[string]bool{}, 0); len(none) != 0 {
		t.Errorf("n=0 should yield nothing, got %v", ids(none))
	}
}

func TestBuildDigest(t *testing.T) {
	t.Parallel()
	one := video("abc123", "2026-12-31T12:00:00Z", "2026-12-31")
	one.Title = "A <b>bold</b> title & more"
	message := notify.BuildDigest([]*model.Video{one}, "http://localhost:8082/")
	for _, want := range []string{
		"detube: 1 new video",
		"  http://localhost:8082/videos/abc123.html\n",
		"A &lt;b&gt;bold&lt;/b&gt; title &amp; more",
		"Fake Channel",
		"(1:01:01)",
	} {
		if !strings.Contains(message, want) {
			t.Errorf("digest missing %q:\n%s", want, message)
		}
	}
	if strings.Contains(message, "<a href") {
		t.Errorf("digest should use a bare URL line, not a hyperlink:\n%s", message)
	}
	two := notify.BuildDigest([]*model.Video{
		video("x", "2026-12-31T12:00:00Z", "2026-12-31"),
		video("y", "2026-12-31T13:00:00Z", "2026-12-31"),
	}, "http://localhost:8082")
	if !strings.Contains(two, "detube: 2 new videos") {
		t.Errorf("plural missing:\n%s", two)
	}
}

func TestBuildSizeWarning(t *testing.T) {
	t.Parallel()
	message := notify.BuildSizeWarning(150*int64(config.BytesPerGiB), 100, 25)
	for _, want := range []string{
		"archive size warning",
		"150 GiB",
		"100 GiB cap",
		"beyond 25 per channel",
	} {
		if !strings.Contains(message, want) {
			t.Errorf("warning missing %q:\n%s", want, message)
		}
	}
	noKeep := notify.BuildSizeWarning(150*int64(config.BytesPerGiB), 100, 0)
	if !strings.Contains(noKeep, "No per-channel keep limit") {
		t.Errorf("warning without keep limit should say so:\n%s", noKeep)
	}
	// Human units instead of scientific notation for small or fractional
	// values (the live e2e once produced a "1e-07 GiB cap").
	tiny := notify.BuildSizeWarning(777564088, 0.0000001, 25)
	for _, want := range []string{"742 MiB", "107 B cap"} {
		if !strings.Contains(tiny, want) {
			t.Errorf("tiny warning missing %q:\n%s", want, tiny)
		}
	}
	fractional := notify.BuildSizeWarning(6979176953, 2.5, 25)
	for _, want := range []string{"6.5 GiB", "2.5 GiB cap"} {
		if !strings.Contains(fractional, want) {
			t.Errorf("fractional warning missing %q:\n%s", want, fractional)
		}
	}
}

func TestSizeWarningDue(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
	if !notify.SizeWarningDue(nil, now) {
		t.Error("nil state should be due")
	}
	state := func(last string) *model.NotifyState {
		return &model.NotifyState{
			Type:              model.TypeNotifyState,
			SentIDs:           nil,
			LastDigestAt:      "",
			LastSizeWarningAt: last,
		}
	}
	if notify.SizeWarningDue(state("2026-12-31T11:00:00Z"), now) {
		t.Error("warning one hour ago should not be due yet")
	}
	if !notify.SizeWarningDue(state("2026-12-30T11:00:00Z"), now) {
		t.Error("warning 25 hours ago should be due")
	}
	if !notify.SizeWarningDue(state("not-a-timestamp"), now) {
		t.Error("unparseable timestamp should be due")
	}
}

func TestRememberSent(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
	state := notify.RememberSent(nil, []string{"a", "b"}, now)
	if state.Type != model.TypeNotifyState {
		t.Errorf("type = %q", state.Type)
	}
	if state.LastDigestAt != "2026-12-31T12:00:00Z" {
		t.Errorf("last digest at = %q", state.LastDigestAt)
	}
	if len(state.SentIDs) != 2 {
		t.Errorf("sent ids = %v", state.SentIDs)
	}

	// The remembered IDs are capped; the oldest are dropped and the
	// original state is not mutated.
	many := make([]string, 500)
	for i := range many {
		many[i] = fmt.Sprintf("id%d", i)
	}
	original := &model.NotifyState{
		Type:              model.TypeNotifyState,
		SentIDs:           many,
		LastDigestAt:      "",
		LastSizeWarningAt: "2026-12-30T12:00:00Z",
	}
	capped := notify.RememberSent(original, []string{"new"}, now)
	if len(capped.SentIDs) != 500 {
		t.Errorf("capped sent ids = %d, want 500", len(capped.SentIDs))
	}
	if capped.SentIDs[499] != "new" {
		t.Errorf("newest id should be kept last: %v", capped.SentIDs[499])
	}
	if capped.LastSizeWarningAt != "2026-12-30T12:00:00Z" {
		t.Errorf("size warning timestamp should be preserved: %q", capped.LastSizeWarningAt)
	}
	if len(original.SentIDs) != 500 || original.SentIDs[0] != "id0" {
		t.Errorf("original state mutated: %v", original.SentIDs[:3])
	}
}

func TestRememberSizeWarning(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
	state := notify.RememberSizeWarning(nil, now)
	if state.LastSizeWarningAt != "2026-12-31T12:00:00Z" {
		t.Errorf("last size warning at = %q", state.LastSizeWarningAt)
	}
	withIDs := notify.RememberSent(nil, []string{"a"}, now)
	updated := notify.RememberSizeWarning(withIDs, now)
	if len(updated.SentIDs) != 1 || updated.SentIDs[0] != "a" {
		t.Errorf("sent ids should be preserved: %v", updated.SentIDs)
	}
}
