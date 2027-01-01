package archiver_test

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/exiguus/detube/internal/archiver"
	"github.com/exiguus/detube/internal/model"
	"github.com/exiguus/detube/internal/storage"
)

func TestHealArchiveStatFailurePreservesArchive(t *testing.T) {
	t.Parallel()
	cfg, store, dataDir := setup(t, "")
	video := &model.Video{
		Type: model.TypeVideo, ID: "vid1", Title: "Video", Section: model.SectionOther,
		ChannelID: "", Channel: "", UploadDate: "", Duration: 0, WebpageURL: "",
		MediaFile: "blocker/vid1.mp4", ThumbnailFile: "", DownloadedAt: "2026-12-31T12:00:00Z",
	}
	if err := os.WriteFile(filepath.Join(dataDir, "blocker"), []byte("regular file"), 0o644); err != nil {
		t.Fatalf("write blocker: %v", err)
	}
	original := []byte("youtube vid1\nyoutube vid2\n")
	if err := os.WriteFile(store.ArchivePath(), original, 0o644); err != nil {
		t.Fatalf("write archive: %v", err)
	}
	runner := archiver.NewWithClock(cfg, store, nil, fixedNow)
	if err := runner.HealArchive([]*model.Video{video}); err == nil {
		t.Fatal("expected non-NotExist stat error to abort self-heal")
	}
	content, err := os.ReadFile(store.ArchivePath())
	if err != nil {
		t.Fatalf("read archive: %v", err)
	}
	if !bytes.Equal(content, original) {
		t.Fatalf("archive changed after stat failure: %q", content)
	}
}

func TestEnsureConfStatFailure(t *testing.T) {
	t.Parallel()
	cfg, _, dataDir := setup(t, "")
	blocker := filepath.Join(dataDir, "blocker")
	if err := os.WriteFile(blocker, []byte("regular file"), 0o644); err != nil {
		t.Fatalf("write blocker: %v", err)
	}
	runner := archiver.NewWithClock(cfg, storage.New(blocker), nil, fixedNow)
	if _, err := runner.Run(context.Background()); err == nil ||
		!strings.Contains(err.Error(), "stat yt-dlp config") {
		t.Fatalf("expected config stat error, got %v", err)
	}
}

func TestEnsureConfRejectsDirectory(t *testing.T) {
	t.Parallel()
	cfg, store, _ := setup(t, "")
	if err := os.Mkdir(store.ConfPath(), 0o755); err != nil {
		t.Fatalf("create config directory: %v", err)
	}
	runner := archiver.NewWithClock(cfg, store, nil, fixedNow)
	if _, err := runner.Run(context.Background()); err == nil ||
		!strings.Contains(err.Error(), "is a directory") {
		t.Fatalf("expected directory config error, got %v", err)
	}
}

func TestDeferredChannelsDoNotConsumeDelay(t *testing.T) {
	t.Parallel()
	urls := "https://www.youtube.com/@fake\n" +
		"https://www.youtube.com/@fake2\n" +
		"https://www.youtube.com/watch?v=vid3\n"
	cfg, store, _ := setup(t, urls)
	cfg.MaxChannelsPerRun = 1
	cfg.ChannelDelaySeconds = 7
	runner := archiver.NewWithClock(cfg, store, nil, fixedNow)
	var delays []time.Duration
	runner.SetSleep(func(_ context.Context, delay time.Duration) error {
		delays = append(delays, delay)
		return nil
	})
	if _, err := runner.Run(context.Background()); err != nil {
		t.Fatalf("archive run: %v", err)
	}
	if len(delays) != 1 || delays[0] != 7*time.Second {
		t.Fatalf("delays = %v, want one pause between the two processed entries", delays)
	}
}

func TestSleepContextCancellation(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := archiver.SleepContext(ctx, time.Hour); !errors.Is(err, context.Canceled) {
		t.Fatalf("sleep error = %v, want context cancellation", err)
	}
}

func TestArchiveCancellationStopsLaterEntries(t *testing.T) {
	t.Parallel()
	cfg, store, _ := setup(t, goodURLs)
	cfg.ChannelDelaySeconds = 1
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	runner := archiver.NewWithClock(cfg, store, nil, fixedNow)
	runner.SetSleep(func(ctx context.Context, _ time.Duration) error {
		cancel()
		return ctx.Err()
	})
	if _, err := runner.Run(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("archive error = %v, want context cancellation", err)
	}
	other, _, err := store.LoadVideo("vid3")
	if err != nil {
		t.Fatalf("load other video: %v", err)
	}
	if other != nil {
		t.Fatal("entry after canceled pause was processed")
	}
}

func TestArchiveRejectsUnsafeChannelIDBeforeDownload(t *testing.T) {
	t.Parallel()
	cfg, store, dataDir := setup(t, "https://www.youtube.com/@unsafechannel\n")
	runner := archiver.NewWithClock(cfg, store, nil, fixedNow)
	report, err := runner.Run(context.Background())
	if err != nil {
		t.Fatalf("archive run: %v", err)
	}
	if report == nil || report.FailedURLs != 1 {
		t.Fatalf("report = %+v, want one failed URL", report)
	}
	channels, listErr := store.ListChannels()
	if listErr != nil {
		t.Fatalf("list channels: %v", listErr)
	}
	if len(channels) != 0 {
		t.Fatalf("unsafe channel metadata was saved: %+v", channels)
	}
	if _, statErr := os.Stat(filepath.Join(dataDir, "unsafe-download-called")); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("yt-dlp download was invoked for unsafe channel ID: %v", statErr)
	}
}

func TestDeleteVideoRemovesLegacyAndCanonicalMediaAndMetadata(t *testing.T) {
	t.Parallel()
	cfg, store, dataDir := setup(t, "")
	video := new(model.Video)
	video.Type = model.TypeVideo
	video.ID = "a?b"
	video.Title = "Legacy colliding ID"
	video.Section = model.SectionChannel
	video.ChannelID = "UC bad"
	video.MediaFile = "media/channels/UC_bad/a?b.mp4"
	legacyMetadata := filepath.Join(store.VideosDir(), "a_b.md")
	if err := store.WriteMarkdown(legacyMetadata, video, ""); err != nil {
		t.Fatalf("write legacy metadata: %v", err)
	}
	dirs := []string{
		filepath.Join(dataDir, "media", "channels", "UC_bad"),
		filepath.Join(dataDir, "media", "channels", storage.SanitizeName(video.ChannelID)),
	}
	mediaNames := []string{"a?b.mp4", "a?b.info.json", "a?b.png"}
	for _, dir := range dirs {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatalf("create media directory %s: %v", dir, err)
		}
		for _, name := range mediaNames {
			if err := os.WriteFile(filepath.Join(dir, name), []byte(name), 0o644); err != nil {
				t.Fatalf("write media %s: %v", name, err)
			}
		}
	}
	runner := archiver.NewWithClock(cfg, store, nil, fixedNow)
	if err := runner.DeleteVideo(video, []string{video.ID}); err != nil {
		t.Fatalf("delete video in both directory generations: %v", err)
	}
	paths := make([]string, 0, 1+len(mediaNames)*len(dirs))
	paths = append(paths, legacyMetadata)
	for _, dir := range dirs {
		for _, name := range mediaNames {
			paths = append(paths, filepath.Join(dir, name))
		}
	}
	for _, path := range paths {
		if _, statErr := os.Stat(path); !errors.Is(statErr, os.ErrNotExist) {
			t.Errorf("path %s remains: %v", path, statErr)
		}
	}
	loaded, _, loadErr := store.LoadVideo(video.ID)
	if loadErr != nil || loaded != nil {
		t.Fatalf("metadata load after deletion = %+v, %v", loaded, loadErr)
	}
}
