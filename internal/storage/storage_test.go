package storage_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/exiguus/detube/internal/model"
	"github.com/exiguus/detube/internal/storage"
)

func TestChannelRoundTrip(t *testing.T) {
	t.Parallel()
	store := storage.New(t.TempDir())
	channel := &model.Channel{
		Type:           model.TypeChannel,
		ID:             "UCfake",
		Name:           "Fake Channel",
		Description:    "About the fake channel.",
		URL:            "https://www.youtube.com/@fake",
		WebpageURL:     "https://www.youtube.com/channel/UCfake",
		VideosTabURL:   "https://www.youtube.com/@fake/videos",
		AvatarURL:      "https://img.example/avatar.png",
		AvatarFile:     "media/channels/UCfake/avatar.png",
		VideoCount:     2,
		FirstSeen:      "2026-12-31T12:00:00Z",
		LastArchivedAt: "2026-12-31T12:00:00Z",
	}
	if err := store.SaveChannel(channel, "# Fake Channel\n"); err != nil {
		t.Fatalf("save channel: %v", err)
	}
	loaded, body, err := store.LoadChannel("UCfake")
	if err != nil {
		t.Fatalf("load channel: %v", err)
	}
	if loaded == nil {
		t.Fatal("channel not found")
	}
	if *loaded != *channel {
		t.Errorf("loaded = %+v, want %+v", loaded, channel)
	}
	if strings.TrimSpace(body) != "# Fake Channel" {
		t.Errorf("body = %q", body)
	}
	channels, err := store.ListChannels()
	if err != nil {
		t.Fatalf("list channels: %v", err)
	}
	if len(channels) != 1 {
		t.Errorf("channels = %d, want 1", len(channels))
	}
}

func TestVideoRoundTrip(t *testing.T) {
	t.Parallel()
	store := storage.New(t.TempDir())
	video := &model.Video{
		Type:          model.TypeVideo,
		ID:            "vid1",
		Title:         "Video 1",
		Section:       model.SectionChannel,
		ChannelID:     "UCfake",
		Channel:       "Fake Channel",
		UploadDate:    "2026-12-20",
		Duration:      61,
		WebpageURL:    "https://www.youtube.com/watch?v=vid1",
		MediaFile:     "media/channels/UCfake/vid1.mp4",
		ThumbnailFile: "media/channels/UCfake/vid1.png",
		DownloadedAt:  "2026-12-31T12:00:00Z",
	}
	if err := store.SaveVideo(video, "A description."); err != nil {
		t.Fatalf("save video: %v", err)
	}
	loaded, body, err := store.LoadVideo("vid1")
	if err != nil {
		t.Fatalf("load video: %v", err)
	}
	if loaded == nil || *loaded != *video {
		t.Errorf("loaded = %+v", loaded)
	}
	if strings.TrimSpace(body) != "A description." {
		t.Errorf("body = %q", body)
	}
	docs, err := store.ListVideoDocs()
	if err != nil {
		t.Fatalf("list video docs: %v", err)
	}
	if len(docs) != 1 || docs[0].Video.ID != "vid1" {
		t.Errorf("docs = %+v", docs)
	}
	videos, err := store.ListVideos()
	if err != nil {
		t.Fatalf("list videos: %v", err)
	}
	if len(videos) != 1 {
		t.Errorf("videos = %d, want 1", len(videos))
	}
}

func TestLoadMissing(t *testing.T) {
	t.Parallel()
	store := storage.New(t.TempDir())
	channel, _, err := store.LoadChannel("nope")
	if err != nil || channel != nil {
		t.Errorf("load missing channel = %v, %v", channel, err)
	}
	video, _, err := store.LoadVideo("nope")
	if err != nil || video != nil {
		t.Errorf("load missing video = %v, %v", video, err)
	}
	status, _, err := store.LoadRunStatus()
	if err != nil || status != nil {
		t.Errorf("load missing status = %v, %v", status, err)
	}
}

func TestCorruptQuarantine(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	store := storage.New(root)
	videosDir := store.VideosDir()
	if err := os.MkdirAll(videosDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	good := &model.Video{
		Type: model.TypeVideo, ID: "good", Title: "Good", Section: model.SectionOther,
		ChannelID: "", Channel: "", UploadDate: "", Duration: 0, WebpageURL: "",
		MediaFile: "", ThumbnailFile: "", DownloadedAt: "",
	}
	if err := store.SaveVideo(good, ""); err != nil {
		t.Fatalf("save good video: %v", err)
	}
	badPath := filepath.Join(videosDir, "bad.md")
	if err := os.WriteFile(badPath, []byte("no frontmatter here\n"), 0o644); err != nil {
		t.Fatalf("write bad file: %v", err)
	}
	videos, err := store.ListVideos()
	if err != nil {
		t.Fatalf("list videos: %v", err)
	}
	if len(videos) != 1 || videos[0].ID != "good" {
		t.Errorf("videos = %+v, want only good", videos)
	}
	corrupt := store.CorruptFiles()
	if len(corrupt) != 1 {
		t.Fatalf("corrupt files = %d, want 1", len(corrupt))
	}
	if _, serr := os.Stat(badPath); !errors.Is(serr, os.ErrNotExist) {
		t.Errorf("corrupt file still at original path: %v", serr)
	}
	quarantined := filepath.Join(root, "corrupt", "videos", "bad.md")
	if _, qerr := os.Stat(quarantined); qerr != nil {
		t.Errorf("corrupt file not quarantined: %v", qerr)
	}
	video, _, err := store.LoadVideo("bad")
	if err != nil || video != nil {
		t.Errorf("load corrupt video = %v, %v", video, err)
	}
}

func TestRunStatusRoundTrip(t *testing.T) {
	t.Parallel()
	store := storage.New(t.TempDir())
	status := &model.RunStatus{
		Type:             model.TypeRunStatus,
		Command:          "archive",
		Started:          "2026-12-31T12:00:00Z",
		Finished:         "2026-12-31T12:01:00Z",
		OK:               false,
		Error:            "boom",
		Channels:         0,
		ChannelsDeferred: 0,
		OtherURLs:        0,
		VideosBefore:     0,
		VideosAfter:      0,
		VideosNew:        0,
		VideosPruned:     0,
		FailedURLs:       0,
		SkippedLines:     0,
	}
	if err := store.SaveRunStatus(status, "# status\n"); err != nil {
		t.Fatalf("save status: %v", err)
	}
	loaded, _, err := store.LoadRunStatus()
	if err != nil {
		t.Fatalf("load status: %v", err)
	}
	if loaded == nil || *loaded != *status {
		t.Errorf("loaded = %+v", loaded)
	}
}

func TestSanitizeName(t *testing.T) {
	t.Parallel()
	tests := []struct {
		in   string
		want string
	}{
		{in: "UCabc-123_x", want: "UCabc-123_x"},
		{in: "user@host", want: "user@host"},
		{in: "a/b", want: "a~2Fb"},
		{in: "a?b", want: "a~3Fb"},
		{in: "a_b", want: "a_b"},
		{in: "", want: "~"},
		{in: "_", want: "_"},
		{in: ".", want: "~2E"},
		{in: "..", want: "~2E~2E"},
		{in: "~", want: "~7E"},
		{in: "~2F", want: "~7E2F"},
		{in: "with space", want: "with~20space"},
		{in: "é", want: "~C3~A9"},
		{in: string([]byte{'a', 0xff, 'b'}), want: "a~FFb"},
	}
	seen := make(map[string]string, len(tests))
	for _, test := range tests {
		got := storage.SanitizeName(test.in)
		if got != test.want {
			t.Errorf("SanitizeName(%q) = %q, want %q", test.in, got, test.want)
		}
		if previous, exists := seen[got]; exists {
			t.Errorf("SanitizeName collision: %q and %q both map to %q", previous, test.in, got)
		}
		seen[got] = test.in
	}
}

func FuzzSplitMarkdown(f *testing.F) {
	f.Add([]byte("---\ntype: video\n---\n\nbody\n"))
	f.Add([]byte("no frontmatter\n"))
	f.Add([]byte("---\n"))
	f.Add([]byte(""))
	f.Fuzz(func(t *testing.T, data []byte) {
		// Must never panic; format errors are fine.
		_, _, _ = storage.SplitMarkdown(data)
	})
}
