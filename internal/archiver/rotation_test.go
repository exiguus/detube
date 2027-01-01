package archiver_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/exiguus/detube/internal/archiver"
)

func TestArchiveChannelCapRotatesAcrossRuns(t *testing.T) {
	t.Parallel()
	urls := "https://www.youtube.com/@fake\n" +
		"https://www.youtube.com/@fake2\n" +
		"https://www.youtube.com/@fake3\n"
	cfg, store, _ := setup(t, urls)
	cfg.MaxChannelsPerRun = 1
	runner := archiver.NewWithClock(cfg, store, nil, fixedNow)
	wantURLs := []string{
		"https://www.youtube.com/@fake",
		"https://www.youtube.com/@fake2",
		"https://www.youtube.com/@fake3",
		"https://www.youtube.com/@fake",
	}
	for run, wantURL := range wantURLs {
		report, err := runner.Run(context.Background())
		if err != nil {
			t.Fatalf("run %d: %v", run+1, err)
		}
		if report.Channels != 1 || report.ChannelsDeferred != 2 {
			t.Fatalf("run %d channels/deferred = %d/%d, want 1/2",
				run+1, report.Channels, report.ChannelsDeferred)
		}
		channel, _, err := store.LoadChannel("UCfake")
		if err != nil {
			t.Fatalf("run %d load channel: %v", run+1, err)
		}
		if channel == nil || channel.URL != wantURL {
			t.Fatalf("run %d channel URL = %+v, want %q", run+1, channel, wantURL)
		}
	}
}

func TestArchiveChannelCapRotatesDuplicateURLs(t *testing.T) {
	t.Parallel()
	first := "https://www.youtube.com/@fake"
	second := "https://www.youtube.com/@fake2"
	cfg, store, dataDir := setup(t, first+"\n"+first+"\n"+second+"\n")
	cfg.MaxChannelsPerRun = 1
	runner := archiver.NewWithClock(cfg, store, nil, fixedNow)
	wantCursors := []string{
		first + "\n0\n",
		first + "\n1\n",
		second + "\n0\n",
		first + "\n0\n",
	}
	for run, wantCursor := range wantCursors {
		report, err := runner.Run(context.Background())
		if err != nil {
			t.Fatalf("run %d: %v", run+1, err)
		}
		if report.Channels != 1 || report.ChannelsDeferred != 2 {
			t.Fatalf("run %d channels/deferred = %d/%d, want 1/2",
				run+1, report.Channels, report.ChannelsDeferred)
		}
		cursor, err := os.ReadFile(filepath.Join(dataDir, "channel-cursor"))
		if err != nil {
			t.Fatalf("run %d read cursor: %v", run+1, err)
		}
		if string(cursor) != wantCursor {
			t.Fatalf("run %d cursor = %q, want %q", run+1, cursor, wantCursor)
		}
	}
}

func TestArchiveChannelCursorAcceptsLegacyURL(t *testing.T) {
	t.Parallel()
	first := "https://www.youtube.com/@fake"
	second := "https://www.youtube.com/@fake2"
	cfg, store, dataDir := setup(t, first+"\n"+second+"\n")
	cfg.MaxChannelsPerRun = 1
	cursorPath := filepath.Join(dataDir, "channel-cursor")
	if err := os.WriteFile(cursorPath, []byte(first+"\n"), 0o644); err != nil {
		t.Fatalf("write legacy cursor: %v", err)
	}
	runner := archiver.NewWithClock(cfg, store, nil, fixedNow)
	if _, err := runner.Run(context.Background()); err != nil {
		t.Fatalf("run with legacy cursor: %v", err)
	}
	channel, _, err := store.LoadChannel("UCfake")
	if err != nil {
		t.Fatalf("load channel: %v", err)
	}
	if channel == nil || channel.URL != second {
		t.Fatalf("channel URL = %+v, want %q", channel, second)
	}
	cursor, err := os.ReadFile(cursorPath)
	if err != nil {
		t.Fatalf("read upgraded cursor: %v", err)
	}
	if string(cursor) != second+"\n0\n" {
		t.Fatalf("upgraded cursor = %q, want %q", cursor, second+"\n0\n")
	}
}

func TestArchiveChannelCursorRejectsInvalidOccurrence(t *testing.T) {
	t.Parallel()
	first := "https://www.youtube.com/@fake"
	second := "https://www.youtube.com/@fake2"
	cfg, store, dataDir := setup(t, first+"\n"+second+"\n")
	cfg.MaxChannelsPerRun = 1
	cursorPath := filepath.Join(dataDir, "channel-cursor")
	if err := os.WriteFile(cursorPath, []byte(second+"\n-1\n"), 0o644); err != nil {
		t.Fatalf("write invalid cursor: %v", err)
	}
	runner := archiver.NewWithClock(cfg, store, nil, fixedNow)
	if _, err := runner.Run(context.Background()); err != nil {
		t.Fatalf("run with invalid cursor: %v", err)
	}
	channel, _, err := store.LoadChannel("UCfake")
	if err != nil {
		t.Fatalf("load channel: %v", err)
	}
	if channel == nil || channel.URL != first {
		t.Fatalf("channel URL = %+v, want first channel %q", channel, first)
	}
}

func TestArchiveChannelCursorFollowsURLReorder(t *testing.T) {
	t.Parallel()
	cfg, store, _ := setup(t, "https://www.youtube.com/@fake\nhttps://www.youtube.com/@fake2\n")
	cfg.MaxChannelsPerRun = 1
	runner := archiver.NewWithClock(cfg, store, nil, fixedNow)
	if _, err := runner.Run(context.Background()); err != nil {
		t.Fatalf("first run: %v", err)
	}
	reordered := "https://www.youtube.com/@fake2\nhttps://www.youtube.com/@fake\n"
	if err := os.WriteFile(cfg.URLFile, []byte(reordered), 0o644); err != nil {
		t.Fatalf("reorder URL file: %v", err)
	}
	if _, err := runner.Run(context.Background()); err != nil {
		t.Fatalf("second run: %v", err)
	}
	channel, _, err := store.LoadChannel("UCfake")
	if err != nil {
		t.Fatalf("load channel: %v", err)
	}
	if channel == nil || channel.URL != "https://www.youtube.com/@fake2" {
		t.Fatalf("channel URL after reorder = %+v, want @fake2", channel)
	}
}

func TestArchiveChannelCursorUnchangedIsNotRewritten(t *testing.T) {
	t.Parallel()
	cfg, store, dataDir := setup(t, "https://www.youtube.com/@fake\n")
	cfg.MaxChannelsPerRun = 1
	runner := archiver.NewWithClock(cfg, store, nil, fixedNow)
	if _, err := runner.Run(context.Background()); err != nil {
		t.Fatalf("first run: %v", err)
	}
	cursorPath := filepath.Join(dataDir, "channel-cursor")
	oldTime := time.Unix(123456789, 0)
	if err := os.Chtimes(cursorPath, oldTime, oldTime); err != nil {
		t.Fatalf("set cursor time: %v", err)
	}
	if _, err := runner.Run(context.Background()); err != nil {
		t.Fatalf("second run: %v", err)
	}
	info, err := os.Stat(cursorPath)
	if err != nil {
		t.Fatalf("stat cursor: %v", err)
	}
	if !info.ModTime().Equal(oldTime) {
		t.Fatalf("unchanged cursor was rewritten: modtime = %s, want %s", info.ModTime(), oldTime)
	}
}
