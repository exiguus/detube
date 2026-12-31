package sitegen_test

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/exiguus/detube/internal/model"
	"github.com/exiguus/detube/internal/sitegen"
	"github.com/exiguus/detube/internal/storage"
)

func TestLandingLayoutAndLimit(t *testing.T) {
	t.Parallel()
	root := generateStatsFixture(t)
	page := readGeneratedPage(t, root, "index.html")
	if got := bytes.Count(page, []byte(`class="card"`)); got != 6 {
		t.Errorf("landing cards = %d, want 6", got)
	}
	newest := pageSection(t, page, "<h2>Newest videos</h2>", "<h2>Channels</h2>")
	requirePageOrder(t, newest, "Video vid09", "Video vid06", "Video vid04")
	if bytes.Contains(newest, []byte("Video other1")) {
		t.Error("other-section video appears in the channel-mixed newest list")
	}
	requirePageOrder(t, page,
		"<h2>Newest videos</h2>",
		"<h2>Channels</h2>",
		"<h2>Other videos (1)</h2>",
		"Video other1",
	)
	requirePageContains(t, page, "10 videos · 100 B")
	requirePageContains(t, page, "Last downloaded")
	for _, excluded := range []string{"vid00", "vid01", "vid02", "vid03"} {
		if bytes.Contains(newest, []byte(`href="/videos/`+excluded+`.html"`)) {
			t.Errorf("landing newest list includes %s beyond the limit", excluded)
		}
	}
}

func TestChannelAboutFollowsVideoList(t *testing.T) {
	t.Parallel()
	root := generateAccessibilityFixture(t)
	page := readGeneratedPage(t, root, "channels/UCfake.html")
	requirePageOrder(t, page,
		"<h2>Latest video</h2>",
		"<h2>All videos</h2>",
		`href="/videos/vid2.html"`,
		"<h2>About</h2>",
		"About the fake channel.",
	)
}

func TestVideoNavigation(t *testing.T) {
	t.Parallel()
	root := generateStatsFixture(t)
	middle := readGeneratedPage(t, root, "videos/vid05.html")
	requirePageContains(t, middle, `class="prev" rel="prev" href="/videos/vid06.html"`)
	requirePageContains(t, middle, `class="next" rel="next" href="/videos/vid04.html"`)
	requirePageContains(t, middle, `<span class="video-nav-label">Prev:</span>`)
	requirePageContains(t, middle, `<span class="video-nav-label">Next:</span>`)
	requirePageContains(t, middle, `<span class="video-nav-title">Video vid06</span>`)
	requirePageContains(t, middle, `<span class="video-nav-title">Video vid04</span>`)
	requirePageOrder(t, middle,
		`<nav class="video-nav"`,
		`<h1>Video vid05</h1>`,
		`<figure class="player">`,
		`<table class="meta">`,
	)
	newest := readGeneratedPage(t, root, "videos/vid09.html")
	requirePageContains(t, newest, `<span class="video-nav-title">Video vid08</span>`)
	if bytes.Contains(newest, []byte(`video-nav-label">Prev:`)) {
		t.Error("newest channel video has a previous neighbor")
	}
	oldest := readGeneratedPage(t, root, "videos/vid00.html")
	requirePageContains(t, oldest, `<span class="video-nav-title">Video vid01</span>`)
	if bytes.Contains(oldest, []byte(`video-nav-label">Next:`)) {
		t.Error("oldest channel video has a next neighbor")
	}
	other := readGeneratedPage(t, root, "videos/other1.html")
	if bytes.Contains(other, []byte(`class="video-nav"`)) {
		t.Error("other-section video has channel navigation")
	}
	if _, err := os.Stat(filepath.Join(root, "site", "other")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("old other page still exists: %v", err)
	}
}

func TestVideoNavigationLayout(t *testing.T) {
	t.Parallel()
	root := generateStatsFixture(t)
	style, err := os.ReadFile(filepath.Join(root, "site", "style.css"))
	if err != nil {
		t.Fatalf("read stylesheet: %v", err)
	}
	for _, want := range []string{
		"flex-wrap: nowrap;",
		"max-width: 50%;",
		"text-overflow: ellipsis;",
		"white-space: nowrap;",
	} {
		requirePageContains(t, style, want)
	}
}

func TestStatsPage(t *testing.T) {
	t.Parallel()
	root := generateStatsFixture(t)
	page := readGeneratedPage(t, root, "stats/index.html")
	requirePageOrder(t, page,
		"Current usage and limits",
		"Last archive run",
		"Channels (1)",
	)
	requirePageContains(t, page, "file sizes before this rebuild")
	requirePageContains(t, page, "110 B / 100 GiB")
	requirePageContains(t, page, "11 videos (10 channel videos, 1 other video) · 1 channel")
	if bytes.Contains(page, []byte("1 channels")) {
		t.Error("stats page uses a plural channel label for one channel")
	}
	requirePageContains(t, page, "Duration</th><td>1:01</td>")
	requirePageContains(t, page, "New videos</th><td>1</td>")
	requirePageContains(t, page, "25 videos")
	requirePageContains(t, page, "100 B")
}

func TestStatsDisabledLimits(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	store := storage.New(root)
	generator := sitegen.NewGeneratorWithClock(store, nil, goldenClock, "https://detube.example", sitegen.Limits{
		MaxTotalSizeGB:    0,
		MaxKeepPerChannel: 0,
	})
	if err := generator.Generate(); err != nil {
		t.Fatalf("generate site: %v", err)
	}
	page := readGeneratedPage(t, root, "stats/index.html")
	requirePageContains(t, page, "0 B / off")
	requirePageContains(t, page, "Per-channel keep limit</th><td>off <span")
	if bytes.Contains(page, []byte("off videos")) {
		t.Error("disabled keep limit is rendered as 'off videos'")
	}
}

func generateStatsFixture(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	store := storage.New(root)
	if err := store.SaveChannel(statsFixtureChannel(), "# Fake Channel\n"); err != nil {
		t.Fatalf("save channel: %v", err)
	}
	for index := range 10 {
		id := fmt.Sprintf("vid%02d", index)
		uploadDate := fmt.Sprintf("2026-12-%02d", 10+index)
		video := statsFixtureVideo(id, model.SectionChannel, uploadDate, uploadDate+"T10:00:00Z")
		saveFixtureVideo(t, store, video)
	}
	other := statsFixtureVideo("other1", model.SectionOther, "2026-12-25", "2026-12-31T11:00:00Z")
	saveFixtureVideo(t, store, other)
	if err := store.SaveArchiveStatus(statsFixtureStatus(), "# archive status\n"); err != nil {
		t.Fatalf("save archive status: %v", err)
	}
	generator := sitegen.NewGeneratorWithClock(store, nil, goldenClock, "https://detube.example", sitegen.Limits{
		MaxTotalSizeGB:    100,
		MaxKeepPerChannel: 25,
	})
	if err := generator.Generate(); err != nil {
		t.Fatalf("generate site: %v", err)
	}
	return root
}

func statsFixtureChannel() *model.Channel {
	return &model.Channel{
		Type: model.TypeChannel, ID: "UCfake", Name: "Fake Channel", Description: "Description",
		URL: "", WebpageURL: "", VideosTabURL: "", AvatarURL: "", AvatarFile: "",
		VideoCount: 0, FirstSeen: "", LastArchivedAt: "",
	}
}

func statsFixtureVideo(videoID, section, uploadDate, downloadedAt string) *model.Video {
	mediaFile := "media/other/" + videoID + ".mp4"
	if section == model.SectionChannel {
		mediaFile = "media/channels/UCfake/" + videoID + ".mp4"
	}
	return &model.Video{
		Type: model.TypeVideo, ID: videoID, Title: "Video " + videoID, Section: section,
		ChannelID: "UCfake", Channel: "Fake Channel", UploadDate: uploadDate, Duration: 61,
		WebpageURL: "", MediaFile: mediaFile, ThumbnailFile: "", DownloadedAt: downloadedAt,
	}
}

func statsFixtureStatus() *model.RunStatus {
	return &model.RunStatus{
		Type: model.TypeArchiveStatus, Command: "archive",
		Started: "2026-12-31T12:00:00Z", Finished: "2026-12-31T12:01:01Z", OK: true, Error: "",
		Channels: 1, ChannelsDeferred: 0, OtherURLs: 1, VideosBefore: 10, VideosAfter: 11,
		VideosNew: 1, VideosPruned: 0, FailedURLs: 0, SkippedLines: 0,
	}
}

func saveFixtureVideo(t *testing.T, store *storage.Store, video *model.Video) {
	t.Helper()
	path := filepath.Join(store.Root(), filepath.FromSlash(video.MediaFile))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir media: %v", err)
	}
	if err := os.WriteFile(path, bytes.Repeat([]byte("x"), 10), 0o644); err != nil {
		t.Fatalf("write media: %v", err)
	}
	if err := store.SaveVideo(video, "Description"); err != nil {
		t.Fatalf("save video %s: %v", video.ID, err)
	}
}

func readGeneratedPage(t *testing.T, root, name string) []byte {
	t.Helper()
	page, err := os.ReadFile(filepath.Join(root, "site", filepath.FromSlash(name)))
	if err != nil {
		t.Fatalf("read %s: %v", name, err)
	}
	return page
}

func requirePageContains(t *testing.T, page []byte, want string) {
	t.Helper()
	if !bytes.Contains(page, []byte(want)) {
		t.Errorf("page does not contain %q", want)
	}
}

func requirePageOrder(t *testing.T, page []byte, parts ...string) {
	t.Helper()
	previous := -1
	for _, part := range parts {
		index := bytes.Index(page, []byte(part))
		if index < 0 {
			t.Fatalf("page does not contain %q", part)
		}
		if index <= previous {
			t.Errorf("page part %q is out of order", part)
		}
		previous = index
	}
}
