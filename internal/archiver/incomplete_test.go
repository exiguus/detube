package archiver_test

import (
	"bytes"
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/exiguus/detube/internal/archiver"
	"github.com/exiguus/detube/internal/model"
)

func TestScanDirSkipsIncompleteDownloadUntilMediaIsComplete(t *testing.T) {
	t.Parallel()
	cfg, store, dataDir := setup(t, "")
	dir := filepath.Join(dataDir, "media", "other")
	writeScanFixture(t, dir, "vid1", "UCother")
	if removeErr := os.Remove(filepath.Join(dir, "vid1.mp4")); removeErr != nil {
		t.Fatalf("remove complete fixture: %v", removeErr)
	}
	for _, name := range []string{"vid1.f137.mp4", "vid1.f140.m4a", "vid1.mp4.part"} {
		if writeErr := os.WriteFile(filepath.Join(dir, name), []byte("partial"), 0o644); writeErr != nil {
			t.Fatalf("write incomplete artifact: %v", writeErr)
		}
	}
	var logs bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{
		AddSource: false, Level: slog.LevelInfo, ReplaceAttr: nil,
	}))
	runner := archiver.NewWithClock(cfg, store, logger, fixedNow)
	if scanErr := runner.ScanDir(context.Background(), dir, model.SectionOther); scanErr != nil {
		t.Fatalf("scan incomplete download: %v", scanErr)
	}
	video, _, loadErr := store.LoadVideo("vid1")
	if loadErr != nil {
		t.Fatalf("load incomplete video: %v", loadErr)
	}
	if video != nil {
		t.Fatalf("incomplete download created metadata: %+v", video)
	}
	if !strings.Contains(logs.String(), "skipping video metadata without complete media file") {
		t.Fatalf("incomplete download was not logged: %s", logs.String())
	}

	if completeWriteErr := os.WriteFile(
		filepath.Join(dir, "vid1.mp4"), []byte("complete"), 0o644,
	); completeWriteErr != nil {
		t.Fatalf("write complete media: %v", completeWriteErr)
	}
	if completeScanErr := runner.ScanDir(context.Background(), dir, model.SectionOther); completeScanErr != nil {
		t.Fatalf("scan complete download: %v", completeScanErr)
	}
	video, _, loadErr = store.LoadVideo("vid1")
	if loadErr != nil {
		t.Fatalf("load complete video: %v", loadErr)
	}
	if video == nil || video.MediaFile != "media/other/vid1.mp4" {
		t.Fatalf("complete video metadata = %+v", video)
	}

	if removeCompleteErr := os.Remove(filepath.Join(dir, "vid1.mp4")); removeCompleteErr != nil {
		t.Fatalf("remove complete media: %v", removeCompleteErr)
	}
	if rescanErr := runner.ScanDir(context.Background(), dir, model.SectionOther); rescanErr != nil {
		t.Fatalf("rescan missing media: %v", rescanErr)
	}
	video, _, loadErr = store.LoadVideo("vid1")
	if loadErr != nil {
		t.Fatalf("reload existing video: %v", loadErr)
	}
	if video == nil || video.MediaFile != "media/other/vid1.mp4" {
		t.Fatalf("existing media path was cleared: %+v", video)
	}
}
